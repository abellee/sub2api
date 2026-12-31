package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const R2AccountPrefix = "r2-account:"
const R2DefaultCapacity int64 = 10_000_000_000

// Each account has a separate setting so concurrent edits to different accounts are independent.
type R2AccountRepository interface {
	ListR2Accounts(ctx context.Context) ([]string, error)
	GetValue(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
	GetMultiple(ctx context.Context, keys []string) (map[string]string, error)
	SetMultiple(ctx context.Context, settings map[string]string) error
	Delete(ctx context.Context, key string) error
}

type R2Access struct {
	AppKey string `json:"app_key"`
	Secret string `json:"secret_app_key"`
}

type R2Account struct {
	Capacity   int64  `json:"capacity"`
	Endpoint   string `json:"endpoint"`
	S3API      string `json:"s3_api"`
	Configured bool   `json:"configured"`
	AccountID  string `json:"account_id"`
	Name       string `json:"name"`
}

type r2Credential struct {
	R2Account
	EncryptedAccess string `json:"encrypted_access,omitempty"`
	EncryptedToken  string `json:"encrypted_token"`
}

type R2BucketService struct {
	db        *sql.DB
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	wake      chan struct{}
	cleanWake chan struct{}
	repo      R2AccountRepository
	encryptor SecretEncryptor
	fixedKey  bool
	apiURL    string
	client    *http.Client
}

func NewR2BucketService(repo R2AccountRepository, encryptor SecretEncryptor, cfg *config.Config, db *sql.DB) *R2BucketService {
	return &R2BucketService{db: db, repo: repo, encryptor: encryptor, fixedKey: cfg.Totp.EncryptionKeyConfigured,
		apiURL: "https://api.cloudflare.com/client/v4", wake: make(chan struct{}, 1), cleanWake: make(chan struct{}, 1),
		client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (s *R2BucketService) Accounts(ctx context.Context) ([]R2Account, error) {
	values, err := s.repo.ListR2Accounts(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]R2Account, 0, len(values))
	for _, value := range values {
		// Accounts saved before configurable quotas have no capacity field.
		account := R2Account{Capacity: R2DefaultCapacity}
		if err := json.Unmarshal([]byte(value), &account); err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}

var r2AccountID = regexp.MustCompile("^[a-f0-9]{32}$")

func (s *R2BucketService) Save(ctx context.Context, account R2Account, token string, access R2Access) ([]R2Bucket, error) {
	token = strings.TrimSpace(token)
	account.Name = strings.TrimSpace(account.Name)
	if account.Capacity <= 0 || account.Capacity > 1<<53-1 {
		return nil, infraerrors.BadRequest("R2_CAPACITY", "请填写有效的账号总容量")
	}
	if !r2AccountID.MatchString(account.AccountID) || strings.ContainsAny(token, "\r\n") {
		return nil, infraerrors.BadRequest("R2_INPUT", "请填写正确的 Account ID 和 API Token")
	}
	if !s.fixedKey {
		return nil, infraerrors.BadRequest("R2_KEY", "请先配置固定的 TOTP_ENCRYPTION_KEY 再保存令牌")
	}
	account.Endpoint = strings.TrimRight(strings.TrimSpace(account.Endpoint), "/")
	account.S3API = strings.TrimRight(strings.TrimSpace(account.S3API), "/")
	if account.S3API != "https://"+account.AccountID+".r2.cloudflarestorage.com" {
		return nil, errR2Config
	}
	if account.Endpoint != "" {
		u, err := url.Parse(strings.ReplaceAll(account.Endpoint, "{bucket}", "example"))
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, errR2Config
		}
	}
	var sealed string
	if token == "" || (access.AppKey == "" && access.Secret == "") {
		old, err := s.credential(ctx, account.AccountID)
		if err != nil {
			return nil, errR2Config
		}
		if token == "" {
			token, err = s.encryptor.Decrypt(old.EncryptedToken)
			if err != nil {
				return nil, errR2Config
			}
		}
		sealed = old.EncryptedAccess
	}
	if access.AppKey != "" || access.Secret != "" {
		if strings.TrimSpace(access.AppKey) == "" || strings.TrimSpace(access.Secret) == "" {
			return nil, errR2Config
		}
		raw, _ := json.Marshal(access)
		var err error
		sealed, err = s.encryptor.Encrypt(string(raw))
		if err != nil {
			return nil, err
		}
	}
	if sealed == "" {
		return nil, errR2Config
	}
	account.Configured = true
	snap, err := s.fetch(ctx, account.AccountID, token)
	if err != nil {
		return nil, err
	}
	encrypted, err := s.encryptor.Encrypt(token)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(r2Credential{account, sealed, encrypted})
	if err != nil {
		return nil, err
	}
	if err := s.repo.Set(ctx, R2AccountPrefix+account.AccountID, string(data)); err != nil {
		return nil, err
	}
	return snap.Buckets, s.storeSnapshot(ctx, account.AccountID, snap)
}

var errR2Config = infraerrors.BadRequest("R2_CONFIG", "请检查 R2 访问地址和密钥")

func (s *R2BucketService) credential(ctx context.Context, id string) (*r2Credential, error) {
	value, err := s.repo.GetValue(ctx, R2AccountPrefix+id)
	if errors.Is(err, ErrSettingNotFound) {
		return nil, infraerrors.NotFound("R2_MISSING", "账号已移除")
	}
	if err != nil {
		return nil, err
	}
	var cred r2Credential
	if err := json.Unmarshal([]byte(value), &cred); err != nil {
		return nil, err
	}
	return &cred, nil
}
func (s *R2BucketService) Buckets(ctx context.Context, id string) ([]R2Bucket, error) {
	cred, err := s.credential(ctx, id)
	if err != nil {
		return nil, err
	}
	token, err := s.encryptor.Decrypt(cred.EncryptedToken)
	if err != nil {
		return nil, infraerrors.InternalServer("R2_DECRYPT", "令牌无法解密，请重新填写")
	}
	snap, err := s.fetch(ctx, cred.AccountID, token)
	if err != nil {
		return nil, err
	}
	return snap.Buckets, s.storeSnapshot(ctx, id, snap)
}

func (s *R2BucketService) Remove(ctx context.Context, id string) error {
	var active bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM r2_uploads WHERE account_id=$1 AND (finished_at IS NULL OR delete_at IS NOT NULL OR owner_id LIKE 'media:%' OR owner_id LIKE 'app:%'))`, id).Scan(&active); err != nil {
		return err
	}
	if active {
		return infraerrors.Conflict("R2_BUSY", "该账号还有上传任务或待清理的文件，请稍后再移除")
	}
	if err := s.repo.Delete(ctx, R2AccountPrefix+id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM r2_snapshots WHERE account_id=$1", id)
	return err
}
