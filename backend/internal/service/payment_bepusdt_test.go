//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestBEpusdtCheckoutOwnershipAndNetworkSelection(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	user, err := client.User.Create().SetEmail("bepusdt@example.com").SetPasswordHash("hash").SetUsername("bepusdt").Save(ctx)
	require.NoError(t, err)
	requests, updates := 0, 0
	tradeType := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var data any
		switch r.URL.Path {
		case "/api/v1/pay/info":
			data = map[string]any{"trade_id": "trade1", "order_id": "sub2_bepusdt", "money": "70.00", "fiat": "CNY", "status": 1, "trade_type": tradeType, "actual_amount": "10.01", "token": "TAddress", "network": map[string]string{"crypto": "USDT", "network": "tron", "name": "TRC20"}}
		case "/api/v1/pay/methods":
			data = map[string]any{"methods": []map[string]string{{"currency": "USDT", "network": "tron", "actual_amount": "10", "exchange_rate": "7"}}}
		case "/api/v1/pay/update-order":
			updates++
			tradeType = "usdt.trc20"
			data = map[string]any{}
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"status_code": 200, "data": data}))
	}))
	defer server.Close()
	key := []byte("01234567890123456789012345678901")
	config := NewPaymentConfigService(client, nil, key)
	instance, err := config.CreateProviderInstance(ctx, CreateProviderInstanceRequest{ProviderKey: payment.TypeBEpusdt, Name: "BEpusdt", SupportedTypes: []string{payment.TypeBEpusdt}, Enabled: true, Config: map[string]string{"apiBase": server.URL, "apiToken": "secret", "notifyUrl": "https://site.example/notify"}})
	require.NoError(t, err)
	order, err := client.PaymentOrder.Create().SetUserID(user.ID).SetUserEmail(user.Email).SetUserName(user.Username).SetAmount(70).SetPayAmount(70).SetFeeRate(0).SetRechargeCode("PAY-BEPUSDT").SetOutTradeNo("sub2_bepusdt").SetPaymentType(payment.TypeBEpusdt).SetPaymentTradeNo("trade1").SetOrderType(payment.OrderTypeBalance).SetStatus(OrderStatusPending).SetExpiresAt(time.Now().Add(time.Hour)).SetClientIP("127.0.0.1").SetSrcHost("site.example").SetProviderInstanceID(strconv.FormatInt(instance.ID, 10)).SetProviderKey(payment.TypeBEpusdt).Save(ctx)
	require.NoError(t, err)
	svc := &PaymentService{entClient: client, configService: config, loadBalancer: payment.NewDefaultLoadBalancer(client, key)}
	_, err = svc.GetBEpusdtCheckout(ctx, order.ID, user.ID+1)
	require.Error(t, err)
	require.Zero(t, requests, "ownership must be checked before upstream access")
	_, err = svc.SelectBEpusdtNetwork(ctx, order.ID, user.ID, "not-enabled")
	require.Equal(t, "INVALID_PAYMENT_NETWORK", infraerrors.Reason(err))
	require.Zero(t, updates)
	info, err := svc.SelectBEpusdtNetwork(ctx, order.ID, user.ID, "tron")
	require.NoError(t, err)
	require.Equal(t, "10.01", info.ActualAmount)
	require.Equal(t, "7", info.ExchangeRate, "show the gateway quote without deriving it from the adjusted USDT amount")
	require.Equal(t, 1, updates)
	_, err = svc.SelectBEpusdtNetwork(ctx, order.ID, user.ID, "tron")
	require.Equal(t, "INVALID_STATUS", infraerrors.Reason(err))
	require.Equal(t, 1, updates, "do not replace a displayed payment address")
	masked, err := config.ListProviderInstancesWithConfig(ctx)
	require.NoError(t, err)
	require.NotContains(t, masked[0].Config, "apiToken")
	_, err = svc.validateOrderInput(ctx, CreateOrderRequest{PaymentType: payment.TypeBEpusdt, OrderType: payment.OrderTypeSubscription}, &PaymentConfig{})
	require.Equal(t, "INVALID_ORDER_TYPE", infraerrors.Reason(err))
	_, err = svc.validateOrderInput(ctx, CreateOrderRequest{PaymentType: payment.TypeBEpusdt, OrderType: payment.OrderTypeBalance, Amount: 5.25}, &PaymentConfig{MinAmount: 5, MaxAmount: 100})
	require.NoError(t, err)
	_, err = svc.validateOrderInput(ctx, CreateOrderRequest{PaymentType: payment.TypeBEpusdt, OrderType: payment.OrderTypeBalance, Amount: 4.99}, &PaymentConfig{MinAmount: 5})
	require.Equal(t, "INVALID_AMOUNT", infraerrors.Reason(err))
	_, err = svc.validateOrderInput(ctx, CreateOrderRequest{PaymentType: payment.TypeBEpusdt, OrderType: payment.OrderTypeBalance, Amount: 100.01}, &PaymentConfig{MaxAmount: 100})
	require.Equal(t, "INVALID_AMOUNT", infraerrors.Reason(err))
	_, err = svc.validateOrderInput(ctx, CreateOrderRequest{PaymentType: payment.TypeBEpusdt, OrderType: payment.OrderTypeBalance, Amount: 10}, &PaymentConfig{})
	require.NoError(t, err)
}
