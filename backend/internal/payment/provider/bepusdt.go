package provider

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
)

// BEpusdt keeps fiat order amounts separate from the exact on-chain amount.
type BEpusdt struct {
	apiBase   string
	token     string
	notifyURL string
	client    *http.Client
}

type BEpusdtMethod struct {
	Currency     string `json:"currency"`
	Network      string `json:"network"`
	NetworkName  string `json:"token_net_name"`
	ActualAmount string `json:"actual_amount"`
	ExchangeRate string `json:"exchange_rate"`
}

type BEpusdtCheckout struct {
	TradeID      string      `json:"-"`
	OrderID      string      `json:"-"`
	Money        json.Number `json:"-"`
	Fiat         string      `json:"-"`
	Status       int         `json:"status"`
	TradeType    string      `json:"trade_type"`
	ActualAmount string      `json:"actual_amount"`
	Address      string      `json:"address"`
	ExpiresAt    int64       `json:"expires_at"`
	ExchangeRate string      `json:"exchange_rate,omitempty"`
	Network      struct {
		Name    string `json:"name"`
		Crypto  string `json:"crypto"`
		Network string `json:"network"`
	} `json:"network"`
	Methods []BEpusdtMethod `json:"methods"`
}

func NewBEpusdt(_ string, config map[string]string) (*BEpusdt, error) {
	for _, key := range []string{"apiBase", "apiToken", "notifyUrl"} {
		if strings.TrimSpace(config[key]) == "" {
			return nil, fmt.Errorf("BEpusdt config missing required key: %s", key)
		}
	}
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(config["apiBase"]), "/"))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, fmt.Errorf("invalid BEpusdt API base URL")
	}
	return &BEpusdt{apiBase: base.String(), token: config["apiToken"], notifyURL: config["notifyUrl"], client: &http.Client{Timeout: 10 * time.Second}}, nil
}

func (b *BEpusdt) Name() string        { return "BEpusdt" }
func (b *BEpusdt) ProviderKey() string { return payment.TypeBEpusdt }
func (b *BEpusdt) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{payment.TypeBEpusdt}
}

func (b *BEpusdt) CreatePayment(ctx context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	amount, err := strconv.ParseFloat(req.Amount, 64)
	if err != nil || amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil, fmt.Errorf("invalid BEpusdt fiat amount")
	}
	params := map[string]any{"order_id": req.OrderID, "amount": amount, "fiat": "CNY", "currencies": "USDT", "name": req.Subject, "notify_url": b.notifyURL, "redirect_url": req.ReturnURL}
	var result struct {
		TradeID        string `json:"trade_id"`
		OrderID        string `json:"order_id"`
		ExpirationTime int64  `json:"expiration_time"`
	}
	if err := b.post(ctx, "/api/v1/order/create-order", params, true, &result); err != nil {
		return nil, err
	}
	if result.TradeID == "" || result.OrderID != req.OrderID || result.ExpirationTime <= 0 {
		return nil, fmt.Errorf("BEpusdt create returned an invalid order identity or expiry")
	}
	// Omit timeout so BEpusdt's current setting determines each new order's deadline.
	return &payment.CreatePaymentResponse{TradeNo: result.TradeID, ExpiresAt: time.Now().Add(time.Duration(result.ExpirationTime) * time.Second)}, nil
}

func (b *BEpusdt) Checkout(ctx context.Context, tradeID string) (*BEpusdtCheckout, error) {
	var info struct {
		TradeID      string      `json:"trade_id"`
		OrderID      string      `json:"order_id"`
		Money        json.Number `json:"money"`
		Fiat         string      `json:"fiat"`
		Status       int         `json:"status"`
		TradeType    string      `json:"trade_type"`
		ActualAmount string      `json:"actual_amount"`
		Token        string      `json:"token"`
		ExpiredAt    int64       `json:"expired_at"`
		Network      struct {
			Name    string `json:"name"`
			Crypto  string `json:"crypto"`
			Network string `json:"network"`
		} `json:"network"`
	}
	if err := b.post(ctx, "/api/v1/pay/info", map[string]any{"trade_id": tradeID}, false, &info); err != nil {
		return nil, err
	}
	if info.TradeID != tradeID || info.OrderID == "" || info.Fiat != "CNY" {
		return nil, fmt.Errorf("BEpusdt query returned an invalid order identity or currency")
	}
	return &BEpusdtCheckout{TradeID: info.TradeID, OrderID: info.OrderID, Money: info.Money, Fiat: info.Fiat, Status: info.Status, TradeType: info.TradeType, ActualAmount: info.ActualAmount, Address: info.Token, ExpiresAt: info.ExpiredAt, Network: info.Network, Methods: []BEpusdtMethod{}}, nil
}

func (b *BEpusdt) Methods(ctx context.Context, tradeID string) ([]BEpusdtMethod, error) {
	var result struct {
		Methods []BEpusdtMethod `json:"methods"`
	}
	if err := b.post(ctx, "/api/v1/pay/methods", map[string]any{"trade_id": tradeID, "currency": "USDT"}, false, &result); err != nil {
		return nil, err
	}
	methods := make([]BEpusdtMethod, 0, len(result.Methods))
	for _, method := range result.Methods {
		if method.Currency == "USDT" {
			methods = append(methods, method)
		}
	}
	return methods, nil
}

func (b *BEpusdt) SelectNetwork(ctx context.Context, tradeID, network string) error {
	return b.post(ctx, "/api/v1/pay/update-order", map[string]any{"trade_id": tradeID, "currency": "USDT", "network": network}, false, nil)
}

func (b *BEpusdt) QueryOrder(ctx context.Context, tradeID string) (*payment.QueryOrderResponse, error) {
	info, err := b.Checkout(ctx, tradeID)
	if err != nil {
		return nil, err
	}
	amount, err := info.Money.Float64()
	if err != nil {
		return nil, fmt.Errorf("invalid BEpusdt order amount")
	}
	status := payment.ProviderStatusPending
	if info.Status == 2 {
		status = payment.ProviderStatusPaid
	}
	if info.Status == 3 || info.Status == 4 || info.Status == 6 {
		status = payment.ProviderStatusFailed
	}
	return &payment.QueryOrderResponse{TradeNo: info.TradeID, Amount: amount, Status: status}, nil
}

func (b *BEpusdt) VerifyNotification(_ context.Context, raw string, _ map[string]string) (*payment.PaymentNotification, error) {
	var params map[string]any
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return nil, fmt.Errorf("invalid BEpusdt notification JSON")
	}
	allowed := map[string]bool{"trade_id": true, "order_id": true, "amount": true, "actual_amount": true, "token": true, "block_transaction_id": true, "signature": true, "status": true}
	for key, value := range params {
		if !allowed[key] {
			return nil, fmt.Errorf("unexpected BEpusdt notification field: %s", key)
		}
		switch v := value.(type) {
		case string:
			if strings.ContainsAny(v, "&=") {
				return nil, fmt.Errorf("invalid BEpusdt notification value")
			}
		case float64:
		default:
			return nil, fmt.Errorf("invalid BEpusdt notification value")
		}
	}
	sign, _ := params["signature"].(string)
	expected := bepusdtSign(params, b.token)
	if sign == "" || subtle.ConstantTimeCompare([]byte(strings.ToLower(sign)), []byte(expected)) != 1 {
		return nil, fmt.Errorf("invalid BEpusdt notification signature")
	}
	var n struct {
		TradeID string  `json:"trade_id"`
		OrderID string  `json:"order_id"`
		Amount  float64 `json:"amount"`
		Status  int     `json:"status"`
	}
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		return nil, fmt.Errorf("invalid BEpusdt notification fields")
	}
	if n.Status != 2 {
		return nil, nil
	}
	if n.TradeID == "" || n.OrderID == "" || n.Amount <= 0 || math.IsInf(n.Amount, 0) {
		return nil, fmt.Errorf("invalid BEpusdt success notification")
	}
	return &payment.PaymentNotification{TradeNo: n.TradeID, OrderID: n.OrderID, Amount: n.Amount, Status: payment.NotificationStatusSuccess, RawData: raw}, nil
}

func (b *BEpusdt) ConfirmNotification(ctx context.Context, n *payment.PaymentNotification) error {
	info, err := b.Checkout(ctx, n.TradeNo)
	if err != nil {
		return err
	}
	amount, err := info.Money.Float64()
	if err != nil || info.Status != 2 || info.OrderID != n.OrderID || math.Abs(amount-n.Amount) > 0.005 {
		return fmt.Errorf("BEpusdt notification does not match the paid upstream order")
	}
	return nil
}

func (b *BEpusdt) CancelPayment(ctx context.Context, tradeID string) error {
	return b.post(ctx, "/api/v1/order/cancel-transaction", map[string]any{"trade_id": tradeID}, true, nil)
}

func (b *BEpusdt) Refund(context.Context, payment.RefundRequest) (*payment.RefundResponse, error) {
	return nil, fmt.Errorf("BEpusdt does not support automatic refunds")
}

func (b *BEpusdt) post(ctx context.Context, path string, params map[string]any, signed bool, target any) error {
	if signed {
		params["signature"] = bepusdtSign(params, b.token)
	}
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.apiBase+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// Keep the gateway fingerprint stable across create, select, and query.
	req.Header.Set("User-Agent", "Sub2API-BEpusdt/1")
	resp, err := b.client.Do(req)
	if err != nil {
		return fmt.Errorf("BEpusdt request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("BEpusdt returned HTTP %d", resp.StatusCode)
	}
	var envelope struct {
		Code    int             `json:"status_code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&envelope); err != nil {
		return fmt.Errorf("invalid BEpusdt response: %w", err)
	}
	if envelope.Code != 200 {
		return fmt.Errorf("BEpusdt: %s", envelope.Message)
	}
	if target != nil {
		return json.Unmarshal(envelope.Data, target)
	}
	return nil
}

func bepusdtSign(params map[string]any, token string) string {
	keys := make([]string, 0, len(params))
	for key, value := range params {
		if key != "signature" && value != nil && value != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", key, params[key]))
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + token))
	return hex.EncodeToString(sum[:])
}
