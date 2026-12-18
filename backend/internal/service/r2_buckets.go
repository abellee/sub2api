package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const R2AccountPrefix = "r2-account:"

// Each account has a separate setting so concurrent edits to different accounts are independent.
type R2AccountRepository interface {
	ListR2Accounts(ctx context.Context) ([]string, error)
	GetValue(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
	Delete(ctx context.Context, key string) error
}

type R2Account struct {
	AccountID string `json:"account_id"`
	Name      string `json:"name"`
}

type r2Credential struct {
	R2Account
	EncryptedToken string `json:"encrypted_token"`
}

type R2BucketService struct {
	repo      R2AccountRepository
	encryptor SecretEncryptor
	fixedKey  bool
	apiURL    string
	client    *http.Client
}

func NewR2BucketService(repo R2AccountRepository, encryptor SecretEncryptor, cfg *config.Config) *R2BucketService {
	return &R2BucketService{repo: repo, encryptor: encryptor, fixedKey: cfg.Totp.EncryptionKeyConfigured,
		apiURL: "https://api.cloudflare.com/client/v4", client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (s *R2BucketService) Accounts(ctx context.Context) ([]R2Account, error) {
	values, err := s.repo.ListR2Accounts(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]R2Account, 0, len(values))
	for _, value := range values {
		var account R2Account
		if err := json.Unmarshal([]byte(value), &account); err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}

var r2AccountID = regexp.MustCompile("^[a-f0-9]{32}$")

func (s *R2BucketService) Save(ctx context.Context, account R2Account, token string) ([]R2Bucket, error) {
	token = strings.TrimSpace(token)
	account.Name = strings.TrimSpace(account.Name)
	if !r2AccountID.MatchString(account.AccountID) || token == "" || strings.ContainsAny(token, "\r\n") {
		return nil, infraerrors.BadRequest("R2_INPUT", "请填写正确的 Account ID 和 API Token")
	}
	if !s.fixedKey {
		return nil, infraerrors.BadRequest("R2_KEY", "请先配置固定的 TOTP_ENCRYPTION_KEY 再保存令牌")
	}
	buckets, err := s.fetch(ctx, account.AccountID, token)
	if err != nil {
		return nil, err
	}
	encrypted, err := s.encryptor.Encrypt(token)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(r2Credential{account, encrypted})
	if err != nil {
		return nil, err
	}
	return buckets, s.repo.Set(ctx, R2AccountPrefix+account.AccountID, string(data))
}

func (s *R2BucketService) Buckets(ctx context.Context, id string) ([]R2Bucket, error) {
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
	token, err := s.encryptor.Decrypt(cred.EncryptedToken)
	if err != nil {
		return nil, infraerrors.InternalServer("R2_DECRYPT", "令牌无法解密，请重新填写")
	}
	return s.fetch(ctx, cred.AccountID, token)
}

func (s *R2BucketService) Remove(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, R2AccountPrefix+id)
}
