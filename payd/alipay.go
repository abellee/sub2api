package main

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"time"

	"github.com/smartwalle/alipay/v3"
)

var china = time.FixedZone("CST", 8*3600)

type aliChannel struct {
	app, seller, mode string
	client            *alipay.Client
}

func newAlipay(app string, httpClient *http.Client) (provider, error) {
	mode := env("ALIPAY_MODE", "page")
	if mode != "page" && mode != "precreate" {
		return nil, errors.New("PAYD_ALIPAY_MODE must be page or precreate")
	}
	seller := env("ALIPAY_SELLER_ID", "")
	if seller == "" {
		return nil, errors.New("PAYD_ALIPAY_SELLER_ID is required")
	}
	private, err := secret("ALIPAY_PRIVATE_KEY")
	if err != nil {
		return nil, err
	}
	public, err := secret("ALIPAY_PUBLIC_KEY")
	if err != nil {
		return nil, err
	}
	client, err := alipay.New(app, private, true, alipay.WithHTTPClient(httpClient), alipay.WithTimeLocation(china))
	if err != nil {
		return nil, errors.New("invalid Alipay private key")
	}
	if client.LoadAliPayPublicKey(public) != nil {
		return nil, errors.New("invalid Alipay public key")
	}
	return &aliChannel{app, seller, mode, client}, nil
}

func (a *aliChannel) create(ctx context.Context, o order, publicURL string) (checkout, error) {
	trade := alipay.Trade{
		OutTradeNo: o.trade, Subject: o.name, SellerId: a.seller, TotalAmount: money(o.fen),
		NotifyURL: publicURL + "/notify/alipay", TimeExpire: time.Unix(o.expires, 0).In(china).Format(time.DateTime),
	}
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

func (a *aliChannel) verify(r *http.Request) (*receipt, error) {
	v, err := form(r)
	if err != nil || v.Get("sign_type") != "RSA2" || v.Has("alipay_cert_sn") {
		return nil, errInvalid
	}
	n, err := a.client.DecodeNotification(r.Context(), v)
	if err != nil || n.AppId != a.app || n.SellerId != a.seller {
		return nil, errInvalid
	}
	return aliReceipt(n.TradeStatus, n.OutTradeNo, n.TradeNo, n.TotalAmount)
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
