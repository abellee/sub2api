package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	gateway "github.com/Wei-Shaw/sub2api/internal/payment/provider"
)

func TestEasyPayClient(t *testing.T) {
	for _, channel := range []string{"alipay", "wxpay"} {
		t.Run(channel, func(t *testing.T) {
			s, f := testService(t)
			if channel == "alipay" {
				s.channels[channel], _ = pageChannel(t)
			}
			var client *gateway.EasyPay
			webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				n, err := client.VerifyNotification(r.Context(), string(body), nil)
				if err != nil || n.Status != payment.NotificationStatusSuccess || n.Amount != 1.21 || n.OrderID != "sub2_test" {
					t.Errorf("notification %v %v", n, err)
					return
				}
				if err := client.ConfirmNotification(r.Context(), n); err != nil {
					t.Error(err)
					return
				}
				w.Write([]byte("success"))
			}))
			defer webhook.Close()
			s.notifyURL = webhook.URL
			server := httptest.NewServer(s.routes())
			defer server.Close()
			var err error
			client, err = gateway.NewEasyPay("test", map[string]string{"pid": s.pid, "pkey": s.key, "apiBase": server.URL, "notifyUrl": webhook.URL, "returnUrl": "https://example.com/payment/result?order_id=42&out_trade_no=sub2_test"})
			check(t, err)
			req := payment.CreatePaymentRequest{OrderID: "sub2_test", Amount: "1.21", PaymentType: channel, Subject: "充值", IsMobile: false, ClientIP: "127.0.0.1"}
			rsp, err := client.CreatePayment(t.Context(), req)
			check(t, err)
			if channel == "alipay" {
				u, err := url.Parse(rsp.PayURL)
				check(t, err)
				if u.Query().Get("method") != "alipay.trade.page.pay" || rsp.QRCode != "" || rsp.AlipayQRPageURL == "" {
					t.Fatal("invalid desktop page checkout")
				}
				req.IsMobile = true
				mobile, err := client.CreatePayment(t.Context(), req)
				check(t, err)
				if mobile.AlipayQRPageURL != "" || mobile.PayURL != rsp.PayURL || mobile.TradeNo != rsp.TradeNo {
					t.Fatal("mobile checkout changed the order or returned an embedded page")
				}
			} else if rsp.QRCode != "qr:"+rsp.TradeNo || rsp.AlipayQRPageURL != "" || f.calls.Load() != 1 {
				t.Fatal(rsp)
			}
			check(t, s.settle(t.Context(), channel, &receipt{rsp.TradeNo, "txn", 121}))
			check(t, s.deliver(t.Context()))
			var delivered bool
			check(t, s.db.QueryRow("SELECT delivered IS NOT NULL FROM orders").Scan(&delivered))
			if !delivered {
				t.Fatal("payment not acknowledged")
			}
		})
	}
}
