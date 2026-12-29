package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	ipv6Shared      = "shared"
	ipv6Session     = "session"
	ipv6Key         = "key"
	ipv6SettingsKey = "openai_oauth_ipv6_pool"
)

type oauthIPv6Config struct {
	Strategy        string `json:"strategy"`
	CIDR            string `json:"cidr,omitempty"`
	Interface       string `json:"interface,omitempty"`
	IntervalMinutes int    `json:"interval_minutes,omitempty"`
}

var ipv6DeviceName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,14}$`)

func decodeOAuthIPv6Config(value any) (oauthIPv6Config, error) {
	c := oauthIPv6Config{IntervalMinutes: 60}
	data, err := json.Marshal(value)
	if err != nil || json.Unmarshal(data, &c) != nil {
		return c, errors.New("请填写 IPv6 分配策略和网段")
	}
	if c.CIDR == "" || c.Strategy != ipv6Shared {
		c.IntervalMinutes = 0
	}
	return c, nil
}

func parseOAuthIPv6Config(value any) (oauthIPv6Config, error) {
	c, err := decodeOAuthIPv6Config(value)
	if err != nil {
		return c, err
	}
	if c.Strategy != ipv6Shared && c.Strategy != ipv6Session && c.Strategy != ipv6Key {
		return c, errors.New("请选择 IPv6 分配策略")
	}
	if c.CIDR == "" && c.Interface == "" && c.IntervalMinutes == 0 {
		return c, nil
	}
	if c.Strategy == ipv6Shared {
		if c.IntervalMinutes < 1 || c.IntervalMinutes > 43200 {
			return c, errors.New("轮换间隔应为 1–43200 分钟")
		}
	}
	return normalizeIPv6Network(c)
}

func normalizeIPv6Network(c oauthIPv6Config) (oauthIPv6Config, error) {
	c.Interface = strings.TrimSpace(c.Interface)
	if c.Interface != "" && (!ipv6DeviceName.MatchString(c.Interface) || c.Interface == "lo") {
		return c, errors.New("请填写有效的出口网卡名，或留空自动选择")
	}
	prefix, err := netip.ParsePrefix(strings.TrimSpace(c.CIDR))
	if err != nil || prefix.Bits() < 3 || prefix.Bits() > 126 || !netip.MustParsePrefix("2000::/3").Contains(prefix.Addr()) {
		return c, errors.New("请填写公网 IPv6 网段，例如 2001:db8:1234::/64")
	}
	c.CIDR = prefix.Masked().String()
	return c, nil
}

// Scope refers to the upstream account type. The key strategy uses the caller's key.
type OAuthIPv6PoolSettings struct {
	Scope           string   `json:"scope"`
	ModelBrands     []string `json:"model_brands"`
	CIDR            string   `json:"cidr"`
	Interface       string   `json:"interface"`
	IntervalMinutes int      `json:"interval_minutes"`
	LegacyMultiple  bool     `json:"legacy_multiple,omitempty"`
	InitialSize     int      `json:"initial_size"`
	MinFree         int      `json:"min_free"`
	GrowBy          int      `json:"grow_by"`
	IdleMinutes     int      `json:"idle_minutes"`
	MaxSize         int      `json:"max_size"`
}

func defaultOAuthIPv6PoolSettings() OAuthIPv6PoolSettings {
	return OAuthIPv6PoolSettings{
		Scope: AccountTypeOAuth, ModelBrands: []string{}, IntervalMinutes: 60,
		InitialSize: 100, MinFree: 20, GrowBy: 100, IdleMinutes: 60, MaxSize: 5000,
	}
}

func (v OAuthIPv6PoolSettings) appliesTo(accountType string) bool {
	return v.Scope == "all" || v.Scope == accountType
}

// Empty means all brands, including custom model IDs and future additions.
func (v OAuthIPv6PoolSettings) matchesModel(model string) bool {
	if len(v.ModelBrands) == 0 {
		return true
	}
	brand, ok := DetectModelPlatform(model)
	if !ok {
		brand = "other"
	}
	return slices.Contains(v.ModelBrands, brand)
}

func (v *OAuthIPv6PoolSettings) validate() error {
	brands := make([]string, 0, len(v.ModelBrands))
	for _, brand := range v.ModelBrands {
		switch brand {
		case PlatformOpenAI, PlatformAnthropic, PlatformGemini, PlatformGrok, PlatformKimi,
			PlatformZhipu, PlatformDeepseek, PlatformMiniMax, PlatformTypeSafe, "other":
			if !slices.Contains(brands, brand) {
				brands = append(brands, brand)
			}
		default:
			return infraerrors.BadRequest("IPV6_POOL_BRAND", "请选择有效的模型品牌")
		}
	}
	v.ModelBrands = brands
	switch {
	case v.Scope != "all" && v.Scope != AccountTypeOAuth && v.Scope != AccountTypeAPIKey:
		return infraerrors.BadRequest("IPV6_POOL_SCOPE", "请选择适用的 OpenAI 账号类型")
	case v.IntervalMinutes < 1 || v.IntervalMinutes > 43200:
		return infraerrors.BadRequest("IPV6_POOL_INTERVAL", "共用地址更换间隔应为 1–43200 分钟")
	case v.MaxSize < 2 || v.MaxSize > 65535:
		return infraerrors.BadRequest("IPV6_POOL_MAX", "地址上限应为 2–65535")
	case v.InitialSize < 1 || v.InitialSize > v.MaxSize:
		return infraerrors.BadRequest("IPV6_POOL_INITIAL", "初始数量应为正整数且不能超过地址上限")
	case v.MinFree < 1 || v.MinFree > v.InitialSize:
		return infraerrors.BadRequest("IPV6_POOL_MIN_FREE", "补充阈值应为正整数且不能超过初始数量")
	case v.GrowBy < 1 || v.GrowBy > v.MaxSize:
		return infraerrors.BadRequest("IPV6_POOL_GROW", "每次补充数量应为正整数且不能超过地址上限")
	case v.IdleMinutes < 1 || v.IdleMinutes > 43200:
		return infraerrors.BadRequest("IPV6_POOL_IDLE", "空闲回收时间应为 1–43200 分钟")
	}
	if v.CIDR != "" {
		cfg, err := normalizeIPv6Network(oauthIPv6Config{CIDR: v.CIDR, Interface: v.Interface})
		if err != nil {
			return infraerrors.BadRequest("IPV6_POOL_NETWORK", err.Error())
		}
		v.CIDR, v.Interface = cfg.CIDR, cfg.Interface
	}
	return nil
}

func (s *SettingService) GetOAuthIPv6PoolSettings(ctx context.Context) (OAuthIPv6PoolSettings, error) {
	v := defaultOAuthIPv6PoolSettings()
	if s == nil || s.settingRepo == nil {
		return v, nil
	}
	data, err := s.settingRepo.GetValue(ctx, ipv6SettingsKey)
	if errors.Is(err, ErrSettingNotFound) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal([]byte(data), &v); err != nil {
		return v, err
	}
	err = v.validate()
	return v, err
}

func (s *SettingService) SetOAuthIPv6PoolSettings(ctx context.Context, v *OAuthIPv6PoolSettings) error {
	if strings.TrimSpace(v.CIDR) == "" {
		return infraerrors.BadRequest("IPV6_POOL_NETWORK", "请填写 IPv6 网段")
	}
	v.LegacyMultiple = false
	if err := v.validate(); err != nil {
		return err
	}
	if socket := os.Getenv("SUB2API_IPV6_SOCKET"); socket != "" {
		task, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if _, _, err := ipv6Exchange(task, socket, ipv6RPC{Check: v}); err != nil {
			return infraerrors.BadRequest("IPV6_POOL_NETWORK", "IPv6 管理服务校验失败: "+err.Error())
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.settingRepo.Set(ctx, ipv6SettingsKey, string(data))
}
