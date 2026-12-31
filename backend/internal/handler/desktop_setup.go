package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const (
	setupClient     = "tokenfree-setup"
	setupScope      = "setup:groups"
	setupSessionTTL = 15 * time.Minute
)

type setupUsers interface {
	GetByID(context.Context, int64) (*service.User, error)
}
type setupKeys interface {
	GetAvailableGroups(context.Context, int64) ([]service.Group, error)
	GetByID(context.Context, int64) (*service.APIKey, error)
	Create(context.Context, int64, service.CreateAPIKeyRequest) (*service.APIKey, error)
}
type DesktopSetup struct {
	store *redis.Client
	users setupUsers
	keys  setupKeys
}

func NewDesktopSetup(h *Handlers, store *redis.Client) *DesktopSetup {
	return &DesktopSetup{store, h.User.userService, h.APIKey.apiKeyService}
}

type setupRequest struct {
	Client       string `json:"client_id"`
	ResponseType string `json:"response_type"`
	Scope        string `json:"scope"`
	Redirect     string `json:"redirect_uri"`
	State        string `json:"state"`
	Challenge    string `json:"code_challenge"`
	Method       string `json:"code_challenge_method"`
}
type setupGrant struct {
	UserID  int64
	Version int64
}

func setupDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
func setupNonce(s string) bool {
	b, err := base64.RawURLEncoding.DecodeString(s)
	return err == nil && len(b) == 32 && base64.RawURLEncoding.EncodeToString(b) == s
}
func setupRedirect(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && port > 0 && s == "http://127.0.0.1:"+strconv.FormatUint(port, 10)+"/callback"
}
func setupFailure(c *gin.Context, err error) {
	if errors.Is(err, redis.Nil) {
		response.BadRequest(c, "Authorization expired or already used")
	} else {
		response.Error(c, http.StatusServiceUnavailable, "Desktop authorization is temporarily unavailable")
	}
}

// Only opaque handles leave the server. Bind the one-use code to both PKCE and the exact redirect.
func (h *DesktopSetup) issue(c *gin.Context, prefix string, data any, ttl time.Duration) (string, bool) {
	var b [32]byte
	rand.Read(b[:])
	id := base64.RawURLEncoding.EncodeToString(b[:])
	payload, err := json.Marshal(data)
	if err == nil {
		err = h.store.Set(c.Request.Context(), "desktop:"+prefix+setupDigest(id), payload, ttl).Err()
	}
	if err != nil {
		setupFailure(c, err)
		return "", false
	}
	return id, true
}

func (h *DesktopSetup) Start(c *gin.Context) {
	var req setupRequest
	if c.ShouldBindJSON(&req) != nil || req.Client != setupClient || req.Scope != setupScope || req.ResponseType != "code" ||
		!setupRedirect(req.Redirect) || !setupNonce(req.State) || req.Method != "S256" || !setupNonce(req.Challenge) {
		response.BadRequest(c, "Invalid desktop authorization request")
		return
	}
	id, ok := h.issue(c, "request:", req, 5*time.Minute)
	if ok {
		response.Success(c, gin.H{"request_id": id})
	}
}

func (h *DesktopSetup) Consent(c *gin.Context) {
	var in struct {
		ID       string `json:"request_id"`
		Approved *bool  `json:"approved"`
	}
	if c.ShouldBindJSON(&in) != nil || !setupNonce(in.ID) {
		response.BadRequest(c, "Invalid authorization request")
		return
	}
	ctx := c.Request.Context()
	key := "desktop:request:" + setupDigest(in.ID)
	if in.Approved == nil {
		if err := h.store.Get(ctx, key).Err(); err != nil {
			setupFailure(c, err)
			return
		}
		response.Success(c, gin.H{"request_id": in.ID})
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Login required")
		return
	}
	user, err := h.users.GetByID(ctx, subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	var req setupRequest
	if err = h.store.GetDel(ctx, key).Scan(&req); err != nil {
		setupFailure(c, err)
		return
	}
	middleware.SetAuditAction(c, "user.desktop_setup.authorize")
	params := url.Values{"state": {req.State}}
	if *in.Approved {
		code, ok := h.issue(c, setupCodePrefix(req.Redirect, req.Challenge), setupGrant{user.ID, user.TokenVersion}, time.Minute)
		if !ok {
			return
		}
		params.Set("code", code)
	} else {
		params.Set("error", "access_denied")
	}
	response.Success(c, gin.H{"redirect_url": req.Redirect + "?" + params.Encode()})
}

func (r *setupRequest) UnmarshalBinary(data []byte) error { return json.Unmarshal(data, r) }
func (g *setupGrant) UnmarshalBinary(data []byte) error   { return json.Unmarshal(data, g) }

func setupCodePrefix(redirect, challenge string) string {
	return "code:" + setupDigest(redirect+"|"+challenge) + ":"
}
func (h *DesktopSetup) Token(c *gin.Context) {
	verifier, code := c.PostForm("code_verifier"), c.PostForm("code")
	if c.PostForm("grant_type") != "authorization_code" || c.PostForm("client_id") != setupClient || !setupNonce(verifier) || !setupNonce(code) {
		response.BadRequest(c, "Invalid token request")
		return
	}
	key := "desktop:" + setupCodePrefix(c.PostForm("redirect_uri"), setupDigest(verifier)) + setupDigest(code)
	var grant setupGrant
	if err := h.store.GetDel(c.Request.Context(), key).Scan(&grant); err != nil {
		setupFailure(c, err)
		return
	}
	token, ok := h.issue(c, "access:", grant, setupSessionTTL)
	if ok {
		c.JSON(http.StatusOK, gin.H{"access_token": token, "token_type": "Bearer", "expires_in": int(setupSessionTTL.Seconds()), "scope": setupScope})
	}
}

func (h *DesktopSetup) Authenticate(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || !setupNonce(token) {
		c.Abort()
		response.Unauthorized(c, "Invalid desktop authorization")
		return
	}
	key := "desktop:access:" + setupDigest(token)
	var grant setupGrant
	ctx := c.Request.Context()
	if err := h.store.Get(ctx, key).Scan(&grant); err != nil {
		c.Abort()
		if errors.Is(err, redis.Nil) {
			response.Unauthorized(c, "Desktop authorization expired")
		} else {
			setupFailure(c, err)
		}
		return
	}
	user, err := h.users.GetByID(ctx, grant.UserID)
	if err != nil || !user.IsActive() || user.DeletedAt != nil || user.TokenVersion != grant.Version {
		c.Abort()
		response.Unauthorized(c, "Desktop authorization expired")
		return
	}
	c.Set("desktopSession", key)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: user.ID, Concurrency: user.Concurrency})
	c.Set(string(middleware.ContextKeyUserRole), user.Role)
	c.Set(middleware.ContextKeyAuthEmail, user.Email)
	c.Next()
}
func (h *DesktopSetup) Revoke(c *gin.Context) {
	if err := h.store.Del(c.Request.Context(), c.GetString("desktopSession")).Err(); err != nil {
		setupFailure(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *DesktopSetup) Groups(c *gin.Context) {
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	groups, err := h.keys.GetAvailableGroups(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	data := make([]gin.H, 0, len(groups))
	for _, g := range groups {
		if g.GroupType == "image" || g.GroupType == "video" {
			continue
		}
		data = append(data, gin.H{"id": g.ID, "name": g.Name, "platform": g.Platform, "required_protocol": g.RequiredProtocol, "group_type": g.GroupType})
	}
	response.Success(c, gin.H{"owner": subject.UserID, "groups": data})
}

func (h *DesktopSetup) KeyStatus(c *gin.Context) {
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid key ID")
		return
	}
	k, err := h.keys.GetByID(c.Request.Context(), id)
	if err != nil && !errors.Is(err, service.ErrAPIKeyNotFound) {
		response.ErrorFrom(c, err)
		return
	}
	if k == nil || k.UserID != subject.UserID || strings.HasPrefix(k.Key, service.CreativeKeyPrefix) {
		response.Success(c, gin.H{"active": false})
		return
	}
	response.Success(c, gin.H{"active": k.IsActive() && !k.IsExpired(), "group_id": k.GroupID})
}

func (h *DesktopSetup) CreateKey(c *gin.Context) {
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	var input struct {
		GroupID int64 `json:"group_id"`
	}
	if c.ShouldBindJSON(&input) != nil || input.GroupID <= 0 {
		response.BadRequest(c, "Select a group")
		return
	}
	ctx := c.Request.Context()
	groups, err := h.keys.GetAvailableGroups(ctx, subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	for _, g := range groups {
		if g.ID != input.GroupID || g.GroupType == "image" || g.GroupType == "video" {
			continue
		}
		middleware.SetAuditAction(c, "user.desktop_setup.create_key")
		// Limit retries to this grant and group. Never put an API key into the replay store.
		create := func(ctx context.Context) (any, error) {
			name := []rune(g.Name)
			key, err := h.keys.Create(ctx, subject.UserID, service.CreateAPIKeyRequest{Name: "TokenFree · " + string(name[:min(len(name), 56)]), GroupID: &g.ID})
			if err != nil {
				return nil, err
			}
			return strconv.FormatInt(key.ID, 10), nil
		}
		var id any
		if coordinator := service.DefaultIdempotencyCoordinator(); coordinator != nil {
			res, e := coordinator.Execute(ctx, service.IdempotencyExecuteOptions{
				Scope: "user.desktop_setup.create_key", ActorScope: "user:" + strconv.FormatInt(subject.UserID, 10),
				Method: "POST", Route: c.FullPath(), IdempotencyKey: setupDigest(c.GetString("desktopSession") + ":" + strconv.FormatInt(g.ID, 10)),
				Payload: input, TTL: setupSessionTTL, RequireKey: true,
			}, create)
			if e != nil {
				response.ErrorFrom(c, e)
				return
			}
			id = res.Data
		} else {
			id, err = create(ctx)
			if err != nil {
				response.ErrorFrom(c, err)
				return
			}
		}
		raw, _ := id.(string)
		keyID, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			response.Error(c, 500, "Cannot confirm created key")
			return
		}
		k, err := h.keys.GetByID(ctx, keyID)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		if k.UserID != subject.UserID || k.GroupID == nil || *k.GroupID != g.ID || !k.IsActive() || k.IsExpired() {
			response.BadRequest(c, "Key is no longer available")
			return
		}
		response.Success(c, gin.H{"id": k.ID, "group_id": k.GroupID, "key": k.Key})
		return
	}
	response.Forbidden(c, "Group unavailable")
}
