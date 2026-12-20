package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/smartwalle/alipay/v3"
)

var china = time.FixedZone("CST", 8*3600)

type aliChannel struct {
	app, seller, mode string
	certSN            string
	client            *alipay.Client
}

func newAlipay(c settings, httpClient *http.Client) (provider, error) {
	app, seller, mode := c.Config.AliApp, c.Config.Seller, c.Config.Mode
	if app == "" || seller == "" {
		return nil, errors.New("alipay_ids")
	}
	if mode != "page" && mode != "precreate" {
		return nil, errors.New("alipay_mode")
	}
	private := c.Secrets["alipay_private_key"]
	client, err := alipay.New(app, private, true, alipay.WithHTTPClient(httpClient), alipay.WithTimeLocation(china))
	if err != nil {
		return nil, errors.New("alipay_private_key")
	}
	a := &aliChannel{app: app, seller: seller, mode: mode, client: client}
	switch c.Config.AuthMode {
	case "certificate":
		if err := a.loadCertificates(c.Secrets); err != nil {
			return nil, err
		}
	case "", "public_key":
		if client.LoadAliPayPublicKey(c.Secrets["alipay_public_key"]) != nil {
			return nil, errors.New("alipay_public_key")
		}
	default:
		return nil, errors.New("alipay_auth_mode")
	}
	if c.Config.AES {
		key := c.Secrets["alipay_aes_key"]
		raw, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(raw) != 16 || client.SetEncryptKey(key) != nil {
			return nil, errors.New("alipay_aes_key")
		}
	}
	return a, nil
}

func (a *aliChannel) trade(o order, publicURL string) alipay.Trade {
	return alipay.Trade{
		OutTradeNo: o.trade, Subject: o.name, SellerId: a.seller, TotalAmount: money(o.fen),
		NotifyURL: publicURL + "/notify/alipay", TimeExpire: time.Unix(o.expires, 0).In(china).Format(time.DateTime),
	}
}

func (a *aliChannel) create(ctx context.Context, o order, publicURL string) (checkout, error) {
	trade := a.trade(o, publicURL)
	if a.mode == "page" {
		trade.ProductCode = "FAST_INSTANT_TRADE_PAY"
		returnID := rand.Text()
		trade.ReturnURL = publicURL + "/return/alipay/" + returnID
		page, err := a.client.TradePagePay(alipay.TradePagePay{Trade: trade})
		if err != nil {
			return checkout{}, errUnavailable
		}
		return checkout{payURL: page.String(), returnID: returnID}, nil
	}
	trade.ProductCode = "FACE_TO_FACE_PAYMENT"
	rsp, err := a.client.TradePreCreate(ctx, alipay.TradePreCreate{Trade: trade})
	if err != nil || rsp == nil || rsp.IsFailure() || rsp.OutTradeNo != o.trade {
		return checkout{}, errUnavailable
	}
	return checkout{qr: rsp.QRCode}, nil
}

// Sign a second presentation of the same order. No return URL is needed for
// the embedded QR page because the parent page polls the order status.
func (a *aliChannel) qrPage(o order, publicURL string) (*url.URL, error) {
	trade := a.trade(o, publicURL)
	trade.ProductCode = "FAST_INSTANT_TRADE_PAY"
	return a.client.TradePagePay(alipay.TradePagePay{Trade: trade, QRPayMode: "4", QRCodeWidth: "220"})
}

func (a *aliChannel) query(ctx context.Context, trade string) (*receipt, error) {
	rsp, err := a.client.TradeQuery(ctx, alipay.TradeQuery{OutTradeNo: trade})
	var apiErr *alipay.Error
	if (errors.As(err, &apiErr) && apiErr.SubCode == "ACQ.TRADE_NOT_EXIST") || (rsp != nil && rsp.SubCode == "ACQ.TRADE_NOT_EXIST") {
		return nil, nil
	}
	if err != nil || rsp == nil || rsp.IsFailure() {
		return nil, errUnavailable
	}
	if rsp.TransCurrency != "" && rsp.TransCurrency != "CNY" && rsp.TransCurrency != "156" {
		return nil, errInvalid
	}
	return aliReceipt(rsp.TradeStatus, rsp.OutTradeNo, rsp.TradeNo, rsp.TotalAmount)
}

// Never let callback parameters trigger SDK downloads of unknown certificates.
func (a *aliChannel) acceptsSignature(v url.Values) bool {
	return v.Get("sign_type") == "RSA2" && (!v.Has("alipay_cert_sn") || (a.certSN != "" && v.Get("alipay_cert_sn") == a.certSN))
}

func (a *aliChannel) verify(r *http.Request) (*receipt, error) {
	v, err := form(r)
	if err != nil || !a.acceptsSignature(v) {
		return nil, errInvalid
	}
	n, err := a.client.DecodeNotification(r.Context(), v)
	if err != nil || n.AppId != a.app || n.SellerId != a.seller {
		return nil, errInvalid
	}
	return aliReceipt(n.TradeStatus, n.OutTradeNo, n.TradeNo, n.TotalAmount)
}

// The synchronous return is signed separately from the payment notification.
// A valid return only authorizes navigation, never settlement.
func (a *aliChannel) verifyReturn(r *http.Request) (*receipt, error) {
	v, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || !a.acceptsSignature(v) {
		return nil, errInvalid
	}
	if v.Get("method") != "alipay.trade.page.pay.return" || v.Get("app_id") != a.app || v.Get("seller_id") != a.seller {
		return nil, errInvalid
	}
	if v.Get("trade_no") == "" || v.Get("out_trade_no") == "" {
		return nil, errInvalid
	}
	for _, values := range v {
		if len(values) != 1 {
			return nil, errInvalid
		}
	}
	issued, err := time.ParseInLocation(time.DateTime, v.Get("timestamp"), china)
	if err != nil || time.Since(issued).Abs() > 5*time.Minute {
		return nil, errInvalid
	}
	if err = a.client.VerifySign(r.Context(), v); err != nil {
		return nil, errInvalid
	}
	fen, err := parseFen(v.Get("total_amount"))
	if err != nil {
		return nil, err
	}
	return &receipt{trade: v.Get("out_trade_no"), transaction: v.Get("trade_no"), fen: fen}, nil
}

func aliReceipt(status alipay.TradeStatus, trade, transaction, amount string) (*receipt, error) {
	if status != alipay.TradeStatusSuccess && status != alipay.TradeStatusFinished {
		return nil, nil
	}
	fen, err := parseFen(amount)
	if err != nil {
		return nil, err
	}
	return &receipt{trade, transaction, fen}, nil
}
