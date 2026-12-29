package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"lotteryd/api/events"
	"net/http"
	"strconv"
	"strings"
	"time"

	"lotteryd/internal/app"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
)

// Server is the lotteryd HTTP API.
type Server struct {
	App       *app.App
	JWTSecret string
	StartedAt time.Time
	Version   string
	// AuthMode: "local"（默认，用共享 jwt.secret 本地校验）或
	// "introspect"（每个请求调主服务 /auth/me 确认身份，无需共享 secret）。
	AuthMode          string
	wsHub             *wsHub
	airdropNotifyWake chan struct{}
}

// New creates the HTTP server.
func New(a *app.App, jwtSecret, version string) *Server {
	sv := &Server{App: a, JWTSecret: jwtSecret, StartedAt: time.Now().UTC(), Version: version}
	sv.wsHub = newWSHub(sv)
	sv.airdropNotifyWake = make(chan struct{}, 1)
	return sv
}

// RunWSHub 启动 WebSocket 推送循环（cmd/lotteryd 里放独立 goroutine）。
func (s *Server) RunWSHub(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.App.RetryEmberPayments(ctx)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-s.airdropNotifyWake:
			}
			if err := s.App.NotifyDueAirdrops(ctx, time.Now()); err != nil {
				slog.Warn("airdrop notification failed", "err", err)
			}
		}
	}()
	s.wsHub.Run(ctx)
}

// WakeWS 让在线连接马上重算资格，并推送新的中奖记录。
func (s *Server) WakeWS() {
	if s != nil && s.wsHub != nil {
		s.wsHub.Wake()
	}
}

// SetAuthMode configures the authentication mode ("local" or "introspect").
func (s *Server) SetAuthMode(mode string) {
	if mode == "introspect" {
		s.AuthMode = "introspect"
	}
}

// ---- Response helpers (Sub2API-style envelope) ----

type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, envelope{Code: 0, Data: data})
}

func fail(w http.ResponseWriter, status int, code int, message string) {
	writeJSON(w, status, envelope{Code: code, Message: message})
}

// ---- Middleware ----

func (s *Server) cors(next http.Handler) http.Handler {
	// 同源部署无需配置；跨域组件（demo 壳 / 独立部署页）通过 -cors-origins 放行。
	allowed := corsOrigins
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (len(allowed) == 0 || containsOrigin(allowed, origin)) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// corsOrigins is set at startup via SetCORSOrigins.
var corsOrigins []string

// SetCORSOrigins configures the allowed CORS origins (empty = same-origin only).
func SetCORSOrigins(origins []string) { corsOrigins = origins }

func containsOrigin(list []string, origin string) bool {
	for _, o := range list {
		if o == "*" || strings.EqualFold(strings.TrimSpace(o), origin) {
			return true
		}
	}
	return false
}

type authedHandler func(w http.ResponseWriter, r *http.Request, claims *Claims)

func (s *Server) requireUser(next authedHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, err := s.bearerClaims(r)
		if err != nil {
			fail(w, http.StatusUnauthorized, 401, err.Error())
			return
		}
		ctx := app.WithUserUsageBearer(r.Context(), claims.UserID, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		observeAuthedEvent(w, r.WithContext(ctx), claims, next, false)
	})
}

func (s *Server) requireAdmin(next authedHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, err := s.bearerClaims(r)
		if err != nil {
			fail(w, http.StatusUnauthorized, 401, err.Error())
			return
		}
		if !app.CanAccessAdmin(claims.Role) || (claims.Role == "developer" && strings.Contains(r.Pattern, " /v1/admin/users/{userID}/")) {
			fail(w, http.StatusForbidden, 403, "admin role required")
			return
		}
		observeAuthedEvent(w, r, claims, next, true)
	})
}

func (s *Server) bearerClaims(r *http.Request) (*Claims, error) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return nil, errors.New("missing bearer token")
	}
	return s.claimsFromToken(r.Context(), strings.TrimPrefix(h, "Bearer "))
}

// claimsFromToken 解析 token 身份（HTTP 与 WebSocket 共用）。
func (s *Server) claimsFromToken(ctx context.Context, token string) (*Claims, error) {
	// introspect 模式：不共享 jwt.secret，直接用用户 token 调主服务 /auth/me 确认身份。
	if s.AuthMode == "introspect" {
		id, err := s.App.Sub2API.Introspect(ctx, token)
		if err != nil {
			return nil, errors.New("identity verification failed")
		}
		return &Claims{UserID: id.UserID, Email: id.Email, Role: id.Role, RegisteredAt: id.RegisteredAt}, nil
	}
	return ParseJWT(token, s.JWTSecret)
}

// ---- Routing ----

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	s.registerEvents(mux)
	s.registerAirdrops(mux)

	// User endpoints.
	mux.Handle("GET /v1/activities", s.requireUser(s.handleListActivities))
	mux.Handle("GET /v1/activities/{id}/ember", s.requireUser(s.handleEmberInvitation))
	mux.Handle("POST /v1/activities/{id}/ember/exit", s.requireUser(s.handleEmberExit))
	mux.Handle("POST /v1/admin/ember/preview", s.requireAdmin(s.handlePreviewEmber))
	mux.Handle("GET /v1/activities/{id}/winners", s.requireUser(s.handleActivityWinners))
	mux.Handle("POST /v1/activities/{id}/participate", s.requireUser(s.handleParticipate))
	mux.Handle("GET /v1/my/winnings", s.requireUser(s.handleMyWinnings))
	mux.Handle("GET /v1/eligibility", s.requireUser(s.handleEligibility))
	// WS 路由注册两个形态：/v1/ws（独立前端壳直连）与 /lotteryd/v1/ws
	//（并入主站后经 vite/nginx 代理转发，部分代理对 upgrade 请求不应用 rewrite）。
	mux.Handle("GET /v1/ws", http.HandlerFunc(s.ServeWS))
	mux.Handle("GET /lotteryd/v1/ws", http.HandlerFunc(s.ServeWS))
	mux.Handle("GET /v1/me/menu", s.requireUser(s.handleMyMenu))
	mux.Handle("GET /v1/me/points", s.requireUser(s.handleMyPoints))
	mux.Handle("GET /v1/me/points/transactions", s.requireUser(s.handleMyPointsTransactions))
	mux.Handle("GET /v1/me/points/check-in", s.requireUser(s.handleMyCheckIn))
	mux.Handle("POST /v1/me/points/check-in", s.requireUser(s.handleClaimCheckIn))
	mux.Handle("GET /v1/admin/points/settings", s.requireAdmin(s.handleGetPointsSettings))
	mux.Handle("PUT /v1/admin/points/settings", s.requireAdmin(s.handleSavePointsSettings))
	mux.Handle("GET /v1/admin/users/{userID}/points", s.requireAdmin(s.handleAdminUserPoints))
	mux.Handle("GET /v1/admin/users/{userID}/points/transactions", s.requireAdmin(s.handleAdminUserPointsTransactions))
	mux.Handle("POST /v1/admin/users/{userID}/points", s.requireAdmin(s.handleAdminRechargePoints))
	mux.Handle("POST /v1/admin/points/assets", s.requireAdmin(s.handleUploadPointsAsset))
	mux.HandleFunc("GET /v1/points/assets/{id}", s.handlePointsAsset)
	mux.Handle("GET /v1/admin/points/items", s.requireAdmin(s.handleManagedItems))
	mux.Handle("GET /v1/admin/points/items/settings", s.requireAdmin(s.handleItemAnimationSettings))
	mux.Handle("PUT /v1/admin/points/items/settings", s.requireAdmin(s.handleItemAnimationSettings))
	mux.Handle("GET /v1/admin/points/items/grants", s.requireAdmin(s.handleItemGrantRecords))
	mux.Handle("GET /v1/me/items/effects", s.requireUser(s.handleMyItemEffects))
	mux.Handle("GET /v1/me/items", s.requireUser(s.handleMyInventory))
	mux.Handle("POST /v1/me/items/discard", s.requireUser(s.handleDiscardInventory))
	mux.Handle("POST /v1/me/items/activate", s.requireUser(s.handleActivateInventory))
	mux.Handle("GET /v1/admin/users/{userID}/items", s.requireAdmin(s.handleAdminInventory))
	mux.Handle("POST /v1/admin/users/{userID}/items", s.requireAdmin(s.handleChangeInventory))
	mux.Handle("POST /v1/admin/points/items", s.requireAdmin(s.handleSaveManagedItem))
	mux.Handle("PUT /v1/admin/points/items/{id}", s.requireAdmin(s.handleSaveManagedItem))
	mux.Handle("POST /v1/admin/points/items/{id}/duplicate", s.requireAdmin(s.handleDuplicateManagedItem))
	mux.Handle("GET /v1/admin/points/products", s.requireAdmin(s.handleAdminShopProducts))
	mux.Handle("POST /v1/admin/points/products", s.requireAdmin(s.handleSaveShopProduct))
	mux.Handle("PUT /v1/admin/points/products/{id}", s.requireAdmin(s.handleSaveShopProduct))
	mux.Handle("PUT /v1/admin/points/products/{id}/status", s.requireAdmin(s.handleShopProductStatus))
	mux.Handle("GET /v1/points/shop", s.requireUser(s.handleShopProducts))
	mux.Handle("POST /v1/points/items/metadata", s.requireUser(s.handleUsageItemMetadata))

	// 任务模块（用户侧）。
	mux.Handle("GET /v1/tasks", s.requireUser(s.handleListTasks))
	mux.Handle("GET /v1/task-prompts", s.requireUser(s.handleTaskPrompts))
	mux.Handle("GET /v1/me/task-rewards", s.requireUser(s.handleMyTaskRewards))

	// Admin endpoints.
	mux.Handle("GET /v1/admin/activities", s.requireAdmin(s.handleAdminListActivities))
	mux.Handle("POST /v1/admin/activities", s.requireAdmin(s.handleAdminCreateActivity))
	mux.Handle("GET /v1/admin/activities/{id}", s.requireAdmin(s.handleAdminGetActivity))
	mux.Handle("PUT /v1/admin/activities/{id}", s.requireAdmin(s.handleAdminUpdateActivity))
	mux.Handle("DELETE /v1/admin/activities/{id}", s.requireAdmin(s.handleAdminArchiveActivity))
	mux.Handle("POST /v1/admin/activities/{id}/delete", s.requireAdmin(s.handleAdminDeleteActivity))
	mux.Handle("GET /v1/admin/activities/{id}/participants", s.requireAdmin(s.handleAdminParticipants))
	mux.Handle("DELETE /v1/admin/activities/{id}/participants/{userID}", s.requireAdmin(s.handleAdminRemoveParticipant))
	mux.Handle("GET /v1/admin/activities/{id}/winners", s.requireAdmin(s.handleAdminWinners))
	mux.Handle("POST /v1/admin/activities/{id}/draw", s.requireAdmin(s.handleAdminDraw))
	mux.Handle("POST /v1/admin/activities/{id}/close", s.requireAdmin(s.handleAdminCloseActivity))
	mux.Handle("POST /v1/admin/activities/{id}/fulfill", s.requireAdmin(s.handleAdminFulfill))
	mux.Handle("GET /v1/admin/settings", s.requireAdmin(s.handleAdminGetSettings))
	mux.Handle("PUT /v1/admin/settings", s.requireAdmin(s.handleAdminSaveSettings))
	mux.Handle("GET /v1/admin/users/search", s.requireAdmin(s.handleAdminUserSearch))
	mux.Handle("GET /v1/admin/daily-configs", s.requireAdmin(s.handleAdminListDailyConfigs))
	mux.Handle("POST /v1/admin/daily-configs", s.requireAdmin(s.handleAdminCreateDailyConfig))
	mux.Handle("PUT /v1/admin/daily-configs/{id}", s.requireAdmin(s.handleAdminUpdateDailyConfig))
	mux.Handle("PUT /v1/admin/daily-configs/{id}/enabled", s.requireAdmin(s.handleAdminSetDailyEnabled))
	mux.Handle("DELETE /v1/admin/daily-configs/{id}", s.requireAdmin(s.handleAdminDeleteDailyConfig))

	// 任务模块（管理侧）。
	mux.Handle("GET /v1/admin/tasks", s.requireAdmin(s.handleAdminListTasks))
	mux.Handle("POST /v1/admin/tasks", s.requireAdmin(s.handleAdminCreateTask))
	mux.Handle("GET /v1/admin/tasks/{id}", s.requireAdmin(s.handleAdminGetTask))
	mux.Handle("PUT /v1/admin/tasks/{id}", s.requireAdmin(s.handleAdminUpdateTask))
	mux.Handle("DELETE /v1/admin/tasks/{id}", s.requireAdmin(s.handleAdminDeleteTask))
	mux.Handle("POST /v1/admin/tasks/{id}/archive", s.requireAdmin(s.handleAdminArchiveTask))
	mux.Handle("GET /v1/admin/tasks/{id}/rewards", s.requireAdmin(s.handleAdminTaskRewards))
	mux.Handle("GET /v1/admin/tasks/{id}/notifications", s.requireAdmin(s.handleAdminTaskNotifications))
	mux.Handle("POST /v1/admin/tasks/{id}/fulfill", s.requireAdmin(s.handleAdminTaskFulfill))
	mux.Handle("GET /v1/admin/tasks/{id}/codes", s.requireAdmin(s.handleAdminTaskCodesGet))
	mux.Handle("PUT /v1/admin/tasks/{id}/codes", s.requireAdmin(s.handleAdminTaskCodesPut))
	mux.Handle("GET /v1/admin/task-options/groups", s.requireAdmin(s.handleAdminTaskGroups))
	mux.Handle("GET /v1/admin/task-options/groups/{id}/models", s.requireAdmin(s.handleAdminTaskGroupModels))
	mux.Handle("GET /v1/admin/task-settings", s.requireAdmin(s.handleAdminGetTaskSettings))
	mux.Handle("PUT /v1/admin/task-settings", s.requireAdmin(s.handleAdminSaveTaskSettings))

	return s.cors(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	settlement := "enabled"
	if s.App.Cfg.DisableSettlement {
		settlement = "draw-only"
	}
	ok(w, map[string]any{
		"status":                "ok",
		"version":               s.Version,
		"started_at":            s.StartedAt,
		"uptime_seconds":        int64(time.Since(s.StartedAt).Seconds()),
		"settlement":            settlement,
		"airdrop_participation": true,
		"airdrop_repeated_open": true,
		"airdrop_entry_cost":    true,
		"cache":                 s.App.Store.Cache().Stats(),
	})
}

func pathID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

// ---- User handlers ----

func (s *Server) handleListActivities(w http.ResponseWriter, r *http.Request, claims *Claims) {
	views, err := s.App.ListUserActivities(r.Context(), claims.UserID, claims.Email, claims.Role, claims.RegisteredAt)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"activities": views})
}

func (s *Server) handleEligibility(w http.ResponseWriter, r *http.Request, claims *Claims) {
	views, err := s.App.EligibilityList(r.Context(), claims.UserID, claims.Email, claims.RegisteredAt)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"activities": views})
}

// handleActivityWinners 用户侧中奖名单（邮箱脱敏）。
// 场次在公开列表里就能看，不再按参与资格隐藏。
func (s *Server) handleActivityWinners(w http.ResponseWriter, r *http.Request, claims *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	canSee, err := s.App.UserCanSeeActivity(r.Context(), id, claims.UserID, claims.Email, claims.Role, claims.RegisteredAt)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if !canSee {
		ok(w, map[string]any{"winners": []lottery.Winner{}})
		return
	}
	a, err := s.App.Store.GetActivity(id)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if a.DrawnAt.IsZero() {
		ok(w, map[string]any{"winners": []lottery.Winner{}})
		return
	}
	winners, err := s.App.AdminWinners(id)
	if err != nil {
		internalError(w, err)
		return
	}
	// 用户侧名单对外展示：邮箱一律脱敏（管理端才看完整邮箱）。
	for i := range winners {
		winners[i].Email = lottery.MaskEmail(winners[i].Email)
	}
	ok(w, map[string]any{"winners": winners})
}

// handleMyMenu 抽奖和任务的显隐、角标一次返回。
func (s *Server) handleMyMenu(w http.ResponseWriter, r *http.Request, claims *Claims) {
	state, err := s.App.MenuState(r.Context(), claims.UserID, claims.Email, claims.Role, claims.RegisteredAt, time.Now())
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, state)
}

func (s *Server) handleMyWinnings(w http.ResponseWriter, r *http.Request, claims *Claims) {
	winners, err := s.App.MyWinnings(claims.UserID)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"winners": winners})
}

// handleParticipate 参与抽奖：身份经 /auth/me 权威复核后登记。
func (s *Server) handleParticipate(w http.ResponseWriter, r *http.Request, claims *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		fail(w, http.StatusUnauthorized, 401, "missing bearer token")
		return
	}
	identity, err := s.App.Sub2API.Introspect(r.Context(), strings.TrimPrefix(h, "Bearer "))
	if err != nil {
		slog.Warn("lotteryd introspect failed", "err", err)
		fail(w, http.StatusUnauthorized, 401, "identity verification failed")
		return
	}
	if r.URL.Query().Get("kind") == "airdrop" {
		verified := &Claims{UserID: identity.UserID, Email: identity.Email, Role: identity.Role, RegisteredAt: identity.RegisteredAt}
		s.handleAirdropParticipation(w, r, verified)
		return
	}
	view, err := s.App.Participate(app.WithUserUsageBearer(r.Context(), identity.UserID, strings.TrimPrefix(h, "Bearer ")), id, identity.UserID, identity, time.Now())
	if err != nil {
		mapStoreError(w, err)
		return
	}
	ok(w, view)
}

func mapStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, 404, "activity not found")
	case errors.Is(err, store.ErrAlreadyJoined):
		fail(w, http.StatusConflict, 409, "already joined")
	case errors.Is(err, store.ErrActivityFull):
		fail(w, http.StatusConflict, 409, "activity is full")
	case errors.Is(err, store.ErrNotJoinable):
		fail(w, http.StatusConflict, 409, "activity is not open for participation")
	case errors.Is(err, store.ErrParticipantRemoved):
		fail(w, http.StatusForbidden, 403, err.Error())
	case errors.Is(err, store.ErrEmberChanged):
		fail(w, http.StatusConflict, 409, err.Error())
	case errors.Is(err, store.ErrInsufficientItem):
		fail(w, http.StatusConflict, 409, "道具不足")
	case errors.Is(err, store.ErrInsufficientPoints):
		fail(w, http.StatusConflict, 409, "积分不足")
	case errors.Is(err, store.ErrNotEligible):
		fail(w, http.StatusForbidden, 403, "conditions not met")
	case errors.Is(err, store.ErrNotVisible):
		fail(w, http.StatusForbidden, 403, "lottery is not available to this user")
	case errors.Is(err, store.ErrRepeatJoin):
		fail(w, http.StatusForbidden, 403, "您已参与过该系列抽奖，不能重复参与")
	case errors.Is(err, store.ErrRepeatWin):
		fail(w, http.StatusForbidden, 403, "您已在该系列抽奖中中奖，不能再参与")
	case errors.Is(err, lottery.ErrRepeatGroupTooLong), errors.Is(err, lottery.ErrUnknownRepeatPolicy), errors.Is(err, lottery.ErrBadVisibility):
		fail(w, http.StatusBadRequest, 400, err.Error())
	case errors.Is(err, store.ErrActivityDrawn):
		fail(w, http.StatusConflict, 409, "activity already drawn")
	case errors.Is(err, app.ErrSettlementDisabled):
		fail(w, http.StatusConflict, 409, err.Error())
	default:
		internalError(w, err)
	}
}

func internalError(w http.ResponseWriter, err error) {
	slog.Error("lotteryd request failed", "err", err)
	if errors.Is(err, app.ErrUsageUnavailable) {
		fail(w, http.StatusServiceUnavailable, 503, "用量数据暂不可用，请稍后重试")
		return
	}
	fail(w, http.StatusInternalServerError, 500, "internal error")
}

// ---- Admin handlers ----

type activityInput struct {
	Blacklist            *[]string              `json:"blacklist"`
	Name                 string                 `json:"name"`
	Description          string                 `json:"description"`
	StartsAt             time.Time              `json:"starts_at"`
	DrawsAt              time.Time              `json:"draws_at"`
	MaxParticipants      int64                  `json:"max_participants"`
	ShowParticipantCount bool                   `json:"show_participant_count"`
	ConditionMatch       string                 `json:"condition_match"`
	AutoBonusPercent     float64                `json:"auto_bonus_percent"`
	DailyConfigID        int64                  `json:"daily_config_id"`
	RepeatPolicy         *string                `json:"repeat_policy"`
	RepeatGroup          *string                `json:"repeat_group"`
	Visibility           *lottery.Visibility    `json:"visibility"`
	Notify               bool                   `json:"notify"`
	NotifyStages         []string               `json:"notify_stages"`
	NotifyChannels       []string               `json:"notify_channels"`
	Conditions           []lottery.ConditionDef `json:"conditions"`
	Prizes               []prizeInput           `json:"prizes"`
}

type prizeInput struct {
	ItemID    int64    `json:"item_id"`
	Name      string   `json:"name"`
	PrizeType string   `json:"prize_type"`
	Value     float64  `json:"value"`
	Weight    float64  `json:"weight"`
	Stock     int64    `json:"stock"`
	Codes     []string `json:"codes"`
}

func (in *activityInput) toActivity() *lottery.Activity {
	a := &lottery.Activity{
		Name:                 in.Name,
		Description:          in.Description,
		StartsAt:             in.StartsAt,
		DrawsAt:              in.DrawsAt,
		MaxParticipants:      in.MaxParticipants,
		ShowParticipantCount: in.ShowParticipantCount,
		ConditionMatch:       in.ConditionMatch,
		AutoBonusPercent:     in.AutoBonusPercent,
		DailyConfigID:        in.DailyConfigID,
		RepeatPolicy:         derefString(in.RepeatPolicy),
		RepeatGroup:          derefString(in.RepeatGroup),
		Conditions:           in.Conditions,
	}
	if in.Blacklist != nil {
		a.Blacklist = *in.Blacklist
	}
	if in.Visibility != nil {
		a.Visibility = *in.Visibility
	}
	for _, p := range in.Prizes {
		a.Prizes = append(a.Prizes, lottery.Prize{
			Name: p.Name, PrizeType: p.PrizeType, Value: p.Value, Weight: p.Weight, Stock: p.Stock, ItemID: p.ItemID,
			Codes: p.Codes,
		})
	}
	if a.ConditionMatch == "" {
		a.ConditionMatch = lottery.MatchAll
	}
	return a
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (s *Server) handleAdminCreateActivity(w http.ResponseWriter, r *http.Request, _ *Claims) {
	var in activityInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid body: "+err.Error())
		return
	}
	if _, err := lottery.ResolveNotifyChannels(in.NotifyChannels); err != nil {
		fail(w, http.StatusBadRequest, 400, err.Error())
		return
	}
	a := in.toActivity()
	if err := s.App.Store.ResolveLotteryPrizes(a.Prizes); err != nil {
		shopError(w, err)
		return
	}
	if err := s.App.ApplyRepeatGroup(a); err != nil {
		mapStoreError(w, err)
		return
	}
	if err := a.Validate(); err != nil {
		fail(w, http.StatusBadRequest, 400, err.Error())
		return
	}
	id, err := s.App.Store.CreateActivity(a)
	if err != nil {
		internalError(w, err)
		return
	}
	s.App.SaveActivityNotify(id, in.NotifyStages, in.Notify, in.NotifyChannels)
	s.wsHub.Wake()
	ok(w, map[string]any{"id": id})
}

func (s *Server) handleAdminUpdateActivity(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	var in activityInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid body: "+err.Error())
		return
	}
	if _, err := lottery.ResolveNotifyChannels(in.NotifyChannels); err != nil {
		fail(w, http.StatusBadRequest, 400, err.Error())
		return
	}
	existing, err := s.App.Store.GetActivity(id)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	a := in.toActivity()
	if err := s.App.Store.ResolveLotteryPrizes(a.Prizes); err != nil {
		shopError(w, err)
		return
	}
	a.ID = id
	if !existing.DrawnAt.IsZero() {
		mapStoreError(w, store.ErrActivityDrawn)
		return
	}
	if in.Blacklist == nil {
		a.Blacklist = existing.Blacklist
	}
	if existing.DailyConfigID > 0 {
		a.DailyConfigID = existing.DailyConfigID
		policy, group := existing.RepeatPolicy, existing.RepeatGroup
		if in.RepeatPolicy != nil || in.RepeatGroup != nil {
			if in.RepeatPolicy != nil {
				policy = *in.RepeatPolicy
			}
			if in.RepeatGroup != nil {
				group = *in.RepeatGroup
			}
			savedPolicy, savedGroup, err := s.App.UpdateDailyConfigRepeat(existing.DailyConfigID, policy, group)
			if errors.Is(err, store.ErrNotFound) {
				a.RepeatPolicy, a.RepeatGroup = policy, group
				if err := s.App.ApplyRepeatGroup(a); err != nil {
					mapStoreError(w, err)
					return
				}
			} else if err != nil {
				mapStoreError(w, err)
				return
			} else {
				a.RepeatPolicy, a.RepeatGroup = savedPolicy, savedGroup
			}
		} else {
			a.RepeatPolicy, a.RepeatGroup = policy, group
		}
	} else {
		if in.RepeatPolicy == nil {
			a.RepeatPolicy = existing.RepeatPolicy
		}
		if in.RepeatGroup == nil {
			a.RepeatGroup = existing.RepeatGroup
		}
		if err := s.App.ApplyRepeatGroup(a); err != nil {
			mapStoreError(w, err)
			return
		}
	}
	if in.Visibility == nil || strings.TrimSpace(in.Visibility.Mode) == "" {
		a.Visibility = existing.Visibility
	} else if existing.DailyConfigID > 0 {
		if err := s.App.UpdateDailyConfigVisibility(existing.DailyConfigID, a.Visibility); err != nil && !errors.Is(err, store.ErrNotFound) {
			mapStoreError(w, err)
			return
		}
	}
	if err := a.Validate(); err != nil {
		fail(w, http.StatusBadRequest, 400, err.Error())
		return
	}
	if err := s.App.Store.UpdateActivity(a); err != nil {
		mapStoreError(w, err)
		return
	}
	s.App.SaveActivityNotify(id, in.NotifyStages, in.Notify, in.NotifyChannels)
	s.wsHub.Wake()
	ok(w, map[string]any{"id": id})
}

func (s *Server) handleAdminArchiveActivity(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	if err := s.App.Store.SetActivityStatus(id, "archived"); err != nil {
		mapStoreError(w, err)
		return
	}
	ok(w, map[string]any{"id": id, "status": "archived"})
}

// handleAdminDeleteActivity 软删除已关闭、已归档或已开奖的场次。
// 只把 status 标为 deleted，参与、奖品和中奖记录都保留。进行中和未开始不可删。
func (s *Server) handleAdminDeleteActivity(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	a, err := s.App.Store.GetActivity(id)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if a.Status == "deleted" {
		fail(w, http.StatusConflict, 409, "场次已删除")
		return
	}
	if a.Status != "closed" && a.Status != "archived" && a.DrawnAt.IsZero() {
		fail(w, http.StatusConflict, 409, "仅已关闭、已归档或已开奖的场次可以删除")
		return
	}
	if err := s.App.Store.SetActivityStatus(id, "deleted"); err != nil {
		mapStoreError(w, err)
		return
	}
	s.wsHub.Wake()
	ok(w, map[string]any{"id": id, "status": "deleted"})
}

func (s *Server) handleAdminListActivities(w http.ResponseWriter, r *http.Request, _ *Claims) {
	views, err := s.App.AdminListActivities(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"activities": views})
}

// handleAdminGetActivity 管理端单活动详情：含条件定义（供编辑）与脱敏中奖名单。
func (s *Server) handleAdminGetActivity(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	a, err := s.App.Store.GetActivity(id)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	winners, err := s.App.AdminWinners(id)
	if err != nil {
		internalError(w, err)
		return
	}
	settings, err := s.App.Store.ActivityNotificationSettings(id)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"activity": a, "winners": winners, "notify": len(settings.Stages) > 0 && len(settings.Channels) > 0, "notify_stages": settings.Stages, "notify_channels": settings.Channels})
}

func (s *Server) handleAdminRemoveParticipant(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	userID, err := strconv.ParseInt(r.PathValue("userID"), 10, 64)
	if err != nil || userID <= 0 {
		fail(w, http.StatusBadRequest, 400, "invalid user id")
		return
	}
	if err := s.App.Store.RemoveParticipant(id, userID); err != nil {
		mapStoreError(w, err)
		return
	}
	s.wsHub.Wake()
	ok(w, map[string]any{"removed": true})
}

func (s *Server) handleAdminParticipants(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	list, err := s.App.AdminParticipants(id)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"participants": list})
}

func (s *Server) handleAdminWinners(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	list, err := s.App.AdminWinners(id)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"winners": list})
}

// handleAdminGetSettings 设置弹窗数据（密钥脱敏展示 + 显隐配置）。
func (s *Server) handleAdminGetSettings(w http.ResponseWriter, r *http.Request, _ *Claims) {
	vis := s.App.GetVisibility()
	ok(w, map[string]any{
		"sub2api_url":          s.App.Sub2API.BaseURL(),
		"admin_api_key_set":    s.App.Sub2API.AdminAPIKey() != "",
		"admin_api_key_masked": lottery.MaskSecret(s.App.Sub2API.AdminAPIKey()),
		"visibility":           vis,
	})
}

// handleAdminSaveSettings 保存管理员 API Key，立即生效。
func (s *Server) handleAdminSaveSettings(w http.ResponseWriter, r *http.Request, _ *Claims) {
	var body struct {
		AdminAPIKey string              `json:"admin_api_key"`
		Visibility  *lottery.Visibility `json:"visibility,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid body: "+err.Error())
		return
	}
	// Key 留空 = 不修改（只更新显隐等配置）
	key := strings.TrimSpace(body.AdminAPIKey)
	if key != "" {
		if err := s.App.SetAdminAPIKey(key); err != nil {
			internalError(w, err)
			return
		}
	}
	// 显隐配置可选一并保存
	if body.Visibility != nil {
		if err := s.App.SetVisibility(*body.Visibility); err != nil {
			fail(w, http.StatusBadRequest, 400, err.Error())
			return
		}
	}
	ok(w, map[string]any{"saved": true, "masked": lottery.MaskSecret(key)})
}

// handleAdminUserSearch 搜索用户（白名单选择用，代理主服务用户接口）。
func (s *Server) handleAdminUserSearch(w http.ResponseWriter, r *http.Request, _ *Claims) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 50 {
			limit = n
		}
	}
	users, err := s.App.Sub2API.SearchUsers(r.Context(), q, limit, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if err != nil {
		// 管理端专用接口：透传上游错误（如 401 INVALID_ADMIN_KEY），便于排查 Key/上游配置问题。
		slog.Error("lotteryd user search failed", "err", err)
		fail(w, http.StatusBadGateway, 502, "上游主服务错误: "+err.Error())
		return
	}
	ok(w, map[string]any{"users": users})
}

// handleAdminListDailyConfigs 列出全部日常定时抽奖配置。
func (s *Server) handleAdminListDailyConfigs(w http.ResponseWriter, r *http.Request, _ *Claims) {
	ok(w, map[string]any{"configs": s.App.GetDailyConfigs()})
}

// handleAdminCreateDailyConfig 新建日常定时抽奖配置。
func (s *Server) handleAdminCreateDailyConfig(w http.ResponseWriter, r *http.Request, _ *Claims) {
	var body struct {
		Config lottery.DailyConfig `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid body: "+err.Error())
		return
	}
	cfg, err := s.App.SaveDailyConfig(body.Config)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	ok(w, map[string]any{"config": cfg})
}

// handleAdminUpdateDailyConfig 更新日常定时抽奖配置（全量）。
// regenerate=true 时保存后归档当前未开奖场次并按新配置立即重建（有人参与则 409）。
func (s *Server) handleAdminUpdateDailyConfig(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid config id")
		return
	}
	var body struct {
		Config     lottery.DailyConfig `json:"config"`
		Regenerate bool                `json:"regenerate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid body: "+err.Error())
		return
	}
	body.Config.ID = id
	cfg, err := s.App.SaveDailyConfig(body.Config)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if body.Regenerate {
		if err := s.App.RegenerateDailyRound(id, time.Now()); err != nil {
			if errors.Is(err, app.ErrRegenerateBlocked) {
				fail(w, http.StatusConflict, 409, err.Error())
				return
			}
			internalError(w, err)
			return
		}
		ok(w, map[string]any{"config": cfg, "regenerated": true})
		return
	}
	ok(w, map[string]any{"config": cfg})
}

// handleAdminSetDailyEnabled 启用/停用单个配置。
func (s *Server) handleAdminSetDailyEnabled(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid config id")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid body: "+err.Error())
		return
	}
	cfg, err := s.App.SetDailyConfigEnabled(id, body.Enabled)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	s.wsHub.Wake()
	ok(w, map[string]any{"config": cfg})
}

// handleAdminDeleteDailyConfig 删除单个配置（已创建的场次不受影响）。
func (s *Server) handleAdminDeleteDailyConfig(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid config id")
		return
	}
	if err := s.App.DeleteDailyConfig(id); err != nil {
		mapStoreError(w, err)
		return
	}
	ok(w, map[string]any{"deleted": true})
}

func (s *Server) handleAdminDraw(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	a, err := s.App.Store.GetActivity(id)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if !a.DrawnAt.IsZero() {
		fail(w, http.StatusConflict, 409, "activity already drawn")
		return
	}
	if a.Status == "closed" {
		fail(w, http.StatusConflict, 409, "activity is closed")
		return
	}
	if err := s.App.DrawActivity(r.Context(), a); err != nil {
		mapStoreError(w, err)
		return
	}
	s.wsHub.Wake()
	winners, err := s.App.AdminWinners(id)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"winners": winners})
}

// handleAdminCloseActivity 手动关闭活动：停止参与、不再自动开奖、不发奖（与开奖/归档区分）。
func (s *Server) handleAdminCloseActivity(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	a, err := s.App.Store.GetActivity(id)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if !a.DrawnAt.IsZero() {
		fail(w, http.StatusConflict, 409, "activity already drawn")
		return
	}
	if a.Status == "closed" {
		fail(w, http.StatusConflict, 409, "活动已关闭，无需重复操作")
		return
	}
	if a.Status == "archived" {
		fail(w, http.StatusConflict, 409, "活动已归档，无法关闭")
		return
	}
	if a.Status != "active" {
		fail(w, http.StatusConflict, 409, "活动当前状态不可关闭")
		return
	}
	if err := s.App.Store.SetActivityStatus(id, "closed"); err != nil {
		mapStoreError(w, err)
		return
	}
	s.wsHub.Wake()
	s.App.MarkDailySkip(id)
	events.Publish("lottery.closed", 0, events.S(id), map[string]string{"activity_id": events.S(id)})
	ok(w, map[string]any{"id": id, "status": "closed"})
}

func (s *Server) handleAdminFulfill(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid activity id")
		return
	}
	if err := s.App.RetryFulfillment(r.Context(), id); err != nil {
		mapStoreError(w, err)
		return
	}
	ok(w, map[string]any{"id": id})
}
