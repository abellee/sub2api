package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func (s *ThreeNetworkOptimizationService) fetchQuota(ctx context.Context, key string) (*ThreeNetworkQuota, error) {
	form := url.Values{"veid": {threeNetworkVEID}, "api_key": {key}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.kiwiURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errors.New("创建流量查询失败")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, errors.New("搬瓦工流量查询连接失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("搬瓦工流量查询失败（HTTP %d）", resp.StatusCode)
	}
	var result struct {
		Error      *int     `json:"error"`
		Total      *float64 `json:"plan_monthly_data"`
		Used       *float64 `json:"data_counter"`
		Multiplier *float64 `json:"monthly_data_multiplier"`
		NextReset  *int64   `json:"data_next_reset"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		return nil, errors.New("搬瓦工返回了无效数据")
	}
	if result.Error == nil {
		return nil, errors.New("搬瓦工返回了无效数据")
	}
	if *result.Error != 0 {
		return nil, fmt.Errorf("搬瓦工流量查询失败（错误码 %d）", *result.Error)
	}
	if result.Total == nil || result.Used == nil || result.Multiplier == nil || result.NextReset == nil || *result.NextReset <= 0 {
		return nil, errors.New("搬瓦工流量数据不完整")
	}
	total, used := *result.Total**result.Multiplier, *result.Used**result.Multiplier
	if *result.Multiplier <= 0 || total <= 0 || used < 0 || math.IsInf(total, 0) || math.IsInf(used, 0) || math.IsNaN(total) || math.IsNaN(used) {
		return nil, errors.New("搬瓦工流量数据无效")
	}
	return &ThreeNetworkQuota{TotalBytes: total, UsedBytes: used, RemainingBytes: math.Max(0, total-used), NextResetAt: time.Unix(*result.NextReset, 0).UTC()}, nil
}

type threeNetworkDNSRecord struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
}

func (s *ThreeNetworkOptimizationService) cloudflareToken() (string, error) {
	token := strings.TrimSpace(s.dnsConfig.CloudflareAPIToken)
	if token == "" && s.dnsConfig.CloudflareAPITokenFile != "" {
		data, err := os.ReadFile(s.dnsConfig.CloudflareAPITokenFile)
		if err != nil {
			return "", errors.New("无法读取 Cloudflare 凭据文件")
		}
		token = strings.TrimSpace(string(data))
	}
	if token == "" {
		return "", errors.New("尚未配置 Cloudflare 凭据，域名未切换")
	}
	return token, nil
}

func (s *ThreeNetworkOptimizationService) cloudflare(ctx context.Context, token, method, path string, body any, result any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfURL+path, reader)
	if err != nil {
		return errors.New("创建域名解析请求失败")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return errors.New("Cloudflare 连接失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Cloudflare 请求失败（HTTP %d）", resp.StatusCode)
	}
	var envelope struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&envelope); err != nil || !envelope.Success {
		return errors.New("Cloudflare 未确认请求成功")
	}
	if err := json.Unmarshal(envelope.Result, result); err != nil {
		return errors.New("Cloudflare 返回了无效数据")
	}
	return nil
}

func (s *ThreeNetworkOptimizationService) reconcileDNS(ctx context.Context, target string, beforeSwitch func() error) (string, bool, error) {
	direct := net.ParseIP(s.dnsConfig.DirectIP)
	if direct.To4() == nil || direct.String() == threeNetworkRelayIP {
		return "unknown", false, errors.New("尚未配置有效的主站直连 IPv4 地址，域名未切换")
	}
	token, err := s.cloudflareToken()
	if err != nil {
		return "unknown", false, err
	}
	var zones []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := s.cloudflare(ctx, token, http.MethodGet, "/zones?name=dontblockme.men&per_page=2", nil, &zones); err != nil {
		return "unknown", false, err
	}
	if len(zones) != 1 || zones[0].ID == "" || zones[0].Name != "dontblockme.men" {
		return "unknown", false, errors.New("未找到唯一的 dontblockme.men 域名区域")
	}
	path := "/zones/" + url.PathEscape(zones[0].ID) + "/dns_records"
	var records []threeNetworkDNSRecord
	if err := s.cloudflare(ctx, token, http.MethodGet, path+"?name="+ThreeNetworkDomain+"&per_page=2", nil, &records); err != nil {
		return "unknown", false, err
	}
	// A parallel AAAA/CNAME or a manually changed target cannot be switched by changing one A record.
	if len(records) != 1 || records[0].ID == "" || records[0].Name != ThreeNetworkDomain || records[0].Type != "A" || records[0].Proxied {
		return "unknown", false, errors.New("三网域名须只有一条 A 记录，且关闭 Cloudflare 代理")
	}
	record := records[0]
	mode := "unknown"
	switch record.Content {
	case threeNetworkRelayIP:
		mode = "optimized"
	case direct.String():
		mode = "direct"
	default:
		return mode, false, errors.New("三网域名指向了其他地址，请检查解析")
	}
	if mode == target {
		return mode, false, nil
	}
	if err := beforeSwitch(); err != nil {
		return mode, false, err
	}
	content := threeNetworkRelayIP
	if target == "direct" {
		content = direct.String()
	}
	var updated threeNetworkDNSRecord
	// Change only content; retain the operator's TTL and other DNS settings.
	if err := s.cloudflare(ctx, token, http.MethodPatch, path+"/"+url.PathEscape(record.ID), map[string]string{"content": content}, &updated); err != nil {
		return "unknown", false, err
	}
	if updated.ID != record.ID || updated.Name != ThreeNetworkDomain || updated.Type != "A" || updated.Proxied || updated.Content != content {
		return "unknown", false, errors.New("Cloudflare 未确认域名切换结果，等待下次核对")
	}
	return target, true, nil
}
