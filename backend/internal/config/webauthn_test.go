package config

import (
	"os"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

func TestValidateWebAuthnConfig(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*Config)
		wantError string
	}{
		{
			name: "valid production origin",
			configure: func(cfg *Config) {
				cfg.WebAuthn = WebAuthnConfig{
					Enabled:       true,
					RPDisplayName: "Sub2API",
					RPID:          "sub2api.example.com",
					RPOrigins:     []string{"https://sub2api.example.com"},
				}
			},
		},
		{
			name: "two production domains and www aliases",
			configure: func(cfg *Config) {
				cfg.WebAuthn = WebAuthnConfig{
					Enabled: true, RPDisplayName: "TokenFree", RPID: "llmfree.work",
					AdditionalRPIDs: []string{"tokenfree.dev"},
					RPOrigins:       []string{"https://llmfree.work", "https://www.llmfree.work", "https://tokenfree.dev", "https://www.tokenfree.dev"},
				}
			},
		},
		{
			name: "additional domain has no allowed origin",
			configure: func(cfg *Config) {
				cfg.WebAuthn = WebAuthnConfig{
					Enabled: true, RPDisplayName: "TokenFree", RPID: "llmfree.work",
					AdditionalRPIDs: []string{"tokenfree.dev"}, RPOrigins: []string{"https://llmfree.work"},
				}
			},
			wantError: "must contain an origin for relying party ID",
		},
		{
			name: "additional domain cannot include scheme",
			configure: func(cfg *Config) {
				cfg.WebAuthn = WebAuthnConfig{
					Enabled: true, RPDisplayName: "TokenFree", RPID: "llmfree.work",
					AdditionalRPIDs: []string{"https://tokenfree.dev"}, RPOrigins: []string{"https://llmfree.work"},
				}
			},
			wantError: "domain without scheme",
		},
		{
			name: "valid localhost development origin",
			configure: func(cfg *Config) {
				cfg.WebAuthn = WebAuthnConfig{
					Enabled:       true,
					RPDisplayName: "Sub2API Dev",
					RPID:          "localhost",
					RPOrigins:     []string{"http://localhost:5173"},
				}
			},
		},
		{
			name: "missing relying party id",
			configure: func(cfg *Config) {
				cfg.WebAuthn = WebAuthnConfig{
					Enabled:       true,
					RPDisplayName: "Sub2API",
					RPOrigins:     []string{"https://sub2api.example.com"},
				}
			},
			wantError: "webauthn.rp_id",
		},
		{
			name: "relying party id contains scheme",
			configure: func(cfg *Config) {
				cfg.WebAuthn = WebAuthnConfig{
					Enabled:       true,
					RPDisplayName: "Sub2API",
					RPID:          "https://sub2api.example.com",
					RPOrigins:     []string{"https://sub2api.example.com"},
				}
			},
			wantError: "domain without scheme",
		},
		{
			name: "non-local insecure origin",
			configure: func(cfg *Config) {
				cfg.WebAuthn = WebAuthnConfig{
					Enabled:       true,
					RPDisplayName: "Sub2API",
					RPID:          "sub2api.example.com",
					RPOrigins:     []string{"http://sub2api.example.com"},
				}
			},
			wantError: "must use HTTPS",
		},
		{
			name: "origin outside relying party id",
			configure: func(cfg *Config) {
				cfg.WebAuthn = WebAuthnConfig{
					Enabled:       true,
					RPDisplayName: "Sub2API",
					RPID:          "example.com",
					RPOrigins:     []string{"https://example.net"},
				}
			},
			wantError: "not within relying party ID",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			viper.Reset()
			t.Setenv("JWT_SECRET", strings.Repeat("x", 32))
			cfg, err := Load()
			require.NoError(t, err)
			tt.configure(cfg)

			err = cfg.Validate()
			if tt.wantError == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantError)
			}
		})
	}
}

func TestTokenFreePasskeyDeploymentProfile(t *testing.T) {
	raw, err := os.ReadFile("../../../deploy/passkey.tokenfree.yaml")
	require.NoError(t, err)
	v := viper.New()
	v.SetConfigType("yaml")
	require.NoError(t, v.ReadConfig(strings.NewReader(string(raw))))
	var cfg Config
	require.NoError(t, v.Unmarshal(&cfg))
	require.True(t, cfg.WebAuthn.Enabled)
	require.NoError(t, cfg.WebAuthn.validate())
	require.Equal(t, map[string][]string{
		"llmfree.work":  {"https://llmfree.work", "https://www.llmfree.work"},
		"tokenfree.dev": {"https://tokenfree.dev", "https://www.tokenfree.dev"},
	}, cfg.WebAuthn.RelyingParties())
}
