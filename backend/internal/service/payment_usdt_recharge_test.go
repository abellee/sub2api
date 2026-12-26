//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestUSDTRechargeAPI(t *testing.T) {
	ctx := context.Background()
	previous := DefaultIdempotencyCoordinator()
	t.Cleanup(func() { SetDefaultIdempotencyCoordinator(previous) })
	SetDefaultIdempotencyCoordinator(NewIdempotencyCoordinator(newInMemoryIdempotencyRepo(), DefaultIdempotencyConfig()))

	client := newPaymentConfigServiceTestClient(t)
	u, err := client.User.Create().SetEmail("api@example.com").SetPasswordHash("hash").SetUsername("api").Save(ctx)
	require.NoError(t, err)
	var orderNo, tradeType string
	var creates, selections int
	network := "bsc"
	deadline := time.Now().Add(10 * time.Minute).Unix()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
			return
		}
		var data any
		switch r.URL.Path {
		case "/api/v1/order/create-order":
			creates++
			orderNo = p["order_id"].(string)
			if p["fiat"] != "CNY" || p["amount"] != 70.0 || p["currencies"] != "USDT" || p["redirect_url"] == "" {
				t.Error("invalid order")
			}
			data = map[string]any{"trade_id": "trade1", "order_id": orderNo, "expiration_time": 600}
		case "/api/v1/pay/info":
			data = map[string]any{"trade_id": "trade1", "order_id": orderNo, "money": "70.00", "fiat": "CNY", "status": 1,
				"trade_type": tradeType, "network": map[string]any{"crypto": "USDT", "network": network},
				"actual_amount": "10.01", "token": "0xTest", "expired_at": deadline}
		case "/api/v1/pay/methods":
			data = map[string]any{"methods": []map[string]string{{"currency": "USDT", "network": "tron"}, {"currency": "USDT", "network": "bsc", "actual_amount": "10"}}}
		case "/api/v1/pay/update-order":
			if p["network"] != "bsc" {
				t.Error("wrong network")
			}
			selections++
			tradeType = "usdt.bep20"
			// A lost response must not cause another order or a second network selection.
			w.WriteHeader(http.StatusBadGateway)
			return
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			return
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"status_code": 200, "data": data}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	key := []byte("01234567890123456789012345678901")
	config := NewPaymentConfigService(client, &paymentConfigSettingRepoStub{values: map[string]string{SettingPaymentEnabled: "true", SettingEnabledPaymentTypes: payment.TypeBEpusdt}}, key)
	_, err = config.CreateProviderInstance(ctx, CreateProviderInstanceRequest{ProviderKey: payment.TypeBEpusdt, Name: "BEpusdt", SupportedTypes: []string{payment.TypeBEpusdt}, Enabled: true, Config: map[string]string{"apiBase": server.URL, "apiToken": "test", "notifyUrl": "https://example.com/notify"}})
	require.NoError(t, err)
	users := &visibilityUserRepo{user: &User{ID: u.ID, Email: u.Email, Username: u.Username, Status: StatusActive}}
	svc := NewPaymentService(client, payment.NewRegistry(), payment.NewDefaultLoadBalancer(client, key), nil, nil, config, users, nil, nil)
	create := func(amount float64, id string) (*USDTRecharge, error) {
		return svc.CreateUSDTRecharge(ctx, u.ID, amount, id, "127.0.0.1", "site.example")
	}
	_, err = create(70, "")
	require.ErrorIs(t, err, ErrIdempotencyKeyRequired)
	_, err = create(70.001, "test")
	require.Equal(t, "INVALID_AMOUNT", infraerrors.Reason(err))
	_, err = create(70, "test")
	require.ErrorContains(t, err, "502")
	result, err := create(70, "test")
	require.NoError(t, err)
	require.Equal(t, "BEP20", result.Network)
	require.Equal(t, "0xTest", result.Address)
	require.Equal(t, "10.01", result.AmountUSDT)
	require.Equal(t, deadline, result.ExpiresAt.Unix())
	require.Equal(t, 1, creates)
	require.Equal(t, 1, selections)
	_, err = create(71, "test")
	require.ErrorIs(t, err, ErrIdempotencyKeyConflict)
	network = "tron"
	_, err = create(70, "test")
	require.Equal(t, "USDT_CHECKOUT_UNAVAILABLE", infraerrors.Reason(err))
	_, err = svc.GetUSDTRecharge(ctx, result.OrderID, u.ID+1)
	require.Equal(t, "FORBIDDEN", infraerrors.Reason(err))
	err = client.PaymentOrder.UpdateOneID(result.OrderID).SetStatus(OrderStatusCompleted).Exec(ctx)
	require.NoError(t, err)
	completed, err := svc.GetUSDTRecharge(ctx, result.OrderID, u.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusCompleted, completed.Status)
	replay, err := create(70, "test")
	require.NoError(t, err)
	require.Equal(t, completed, replay)
	require.Empty(t, replay.Address)
	require.Equal(t, 1, creates)
}
