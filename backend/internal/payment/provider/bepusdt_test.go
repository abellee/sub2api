package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestBEpusdtSignDocumentedVector(t *testing.T) {
	params := map[string]any{"order_id": "20220201030210321", "amount": float64(42), "notify_url": "http://example.com/notify", "redirect_url": "http://example.com/redirect"}
	require.Equal(t, "1cd4b52df5587cfb1968b0c0c6e156cd", bepusdtSign(params, "epusdt_password_xasddawqe"))
}

func TestBEpusdtNativePayment(t *testing.T) {
	ctx := context.Background()
	selected := false
	status := 1
	orderID := "sub2_bepusdt"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Sub2API-BEpusdt/1", r.UserAgent())
		var params map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&params))
		var data any
		switch r.URL.Path {
		case "/api/v1/order/create-order":
			require.Equal(t, "USDT", params["currencies"])
			require.Equal(t, "CNY", params["fiat"])
			require.Equal(t, float64(70), params["amount"])
			require.NotContains(t, params, "timeout", "use BEpusdt's configured timeout")
			require.Equal(t, bepusdtSign(params, "secret"), params["signature"])
			data = map[string]any{"trade_id": "trade1", "order_id": orderID, "expiration_time": 1800}
		case "/api/v1/pay/methods":
			require.Equal(t, "USDT", params["currency"])
			data = map[string]any{"methods": []map[string]any{{"currency": "USDT", "network": "tron", "token_net_name": "TRC20", "actual_amount": "10"}, {"currency": "USDC", "network": "base", "actual_amount": "10"}}}
		case "/api/v1/pay/update-order":
			require.Equal(t, "tron", params["network"])
			require.Equal(t, "USDT", params["currency"])
			selected = true
			data = map[string]any{}
		case "/api/v1/pay/info":
			data = map[string]any{"trade_id": "trade1", "order_id": orderID, "money": "70.00", "fiat": "CNY", "status": status, "trade_type": "", "actual_amount": "", "token": "", "expired_at": time.Now().Add(time.Minute).Unix()}
			if selected {
				data.(map[string]any)["trade_type"] = "usdt.trc20"
				data.(map[string]any)["actual_amount"] = "10.01"
				data.(map[string]any)["token"] = "TReceivingAddress"
			}
		case "/api/v1/order/cancel-transaction":
			require.Equal(t, bepusdtSign(params, "secret"), params["signature"])
			status = 4
			data = map[string]any{}
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"status_code": 200, "data": data}))
	}))
	defer server.Close()
	b, err := NewBEpusdt("1", map[string]string{"apiBase": server.URL, "apiToken": "secret", "notifyUrl": "https://site.example/notify"})
	require.NoError(t, err)
	created, err := b.CreatePayment(ctx, payment.CreatePaymentRequest{OrderID: orderID, Amount: "70.00", ReturnURL: "https://site.example/payment/result", ExpiresAt: time.Now().Add(10 * time.Minute)})
	require.NoError(t, err)
	require.Equal(t, "trade1", created.TradeNo)
	require.WithinDuration(t, time.Now().Add(30*time.Minute), created.ExpiresAt, 2*time.Second)
	require.Empty(t, created.PayURL, "gateway checkout is not exposed to the browser")
	methods, err := b.Methods(ctx, created.TradeNo)
	require.NoError(t, err)
	require.Len(t, methods, 1)
	require.NoError(t, b.SelectNetwork(ctx, created.TradeNo, methods[0].Network))
	checkout, err := b.Checkout(ctx, created.TradeNo)
	require.NoError(t, err)
	require.Equal(t, "10.01", checkout.ActualAmount, "use the allocated amount, not the preliminary quote")
	require.Equal(t, "TReceivingAddress", checkout.Address)
	n := &payment.PaymentNotification{OrderID: orderID, TradeNo: created.TradeNo, Amount: 70, Status: payment.NotificationStatusSuccess}
	require.Error(t, b.ConfirmNotification(ctx, n), "a signed notification does not override an unpaid order")
	status = 2
	require.NoError(t, b.ConfirmNotification(ctx, n))
	n.OrderID = "sub2_other"
	require.Error(t, b.ConfirmNotification(ctx, n))
	n.OrderID = orderID
	n.Amount = 71
	require.Error(t, b.ConfirmNotification(ctx, n))
	queried, err := b.QueryOrder(ctx, created.TradeNo)
	require.NoError(t, err)
	require.Equal(t, float64(70), queried.Amount, "credit based on fiat, never the USDT amount")
	require.Equal(t, payment.ProviderStatusPaid, queried.Status)
	status = 5
	queried, err = b.QueryOrder(ctx, created.TradeNo)
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusPending, queried.Status, "wait for chain confirmation")
	require.NoError(t, b.CancelPayment(ctx, created.TradeNo))
	_, err = b.Refund(ctx, payment.RefundRequest{})
	require.Error(t, err)
}

func TestBEpusdtNotificationValidation(t *testing.T) {
	b := &BEpusdt{token: "secret"}
	params := map[string]any{"order_id": "sub2_bepusdt", "trade_id": "trade1", "amount": float64(70), "actual_amount": "10.01", "token": "TAddress", "block_transaction_id": "hash", "status": float64(2)}
	encode := func() string { raw, err := json.Marshal(params); require.NoError(t, err); return string(raw) }
	params["signature"] = bepusdtSign(params, "secret")
	n, err := b.VerifyNotification(context.Background(), encode(), nil)
	require.NoError(t, err)
	require.Equal(t, float64(70), n.Amount)
	params["amount"] = float64(71)
	_, err = b.VerifyNotification(context.Background(), encode(), nil)
	require.Error(t, err)
	params["status"] = float64(1)
	params["signature"] = bepusdtSign(params, "secret")
	n, err = b.VerifyNotification(context.Background(), encode(), nil)
	require.NoError(t, err)
	require.Nil(t, n)
	params["order_id"] = "sub2_x&status=2"
	params["signature"] = bepusdtSign(params, "secret")
	_, err = b.VerifyNotification(context.Background(), encode(), nil)
	require.Error(t, err)
}

func TestBEpusdtRejectsGatewayFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status_code":400,"message":"no wallet"}`))
	}))
	defer server.Close()
	b, err := NewBEpusdt("1", map[string]string{"apiBase": server.URL, "apiToken": "secret", "notifyUrl": "https://site.example/notify"})
	require.NoError(t, err)
	_, err = b.QueryOrder(context.Background(), "trade1")
	require.ErrorContains(t, err, "no wallet")
}
