package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/wechatpay-apiv3/wechatpay-go/core"
	"github.com/wechatpay-apiv3/wechatpay-go/core/auth/verifiers"
	"github.com/wechatpay-apiv3/wechatpay-go/core/notify"
	"github.com/wechatpay-apiv3/wechatpay-go/core/option"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments/native"
	"github.com/wechatpay-apiv3/wechatpay-go/utils"
)

type wxChannel struct {
	app, merchant string
	api           native.NativeApiService
	handler       *notify.Handler
}

func newWechat(c settings, httpClient *http.Client) (provider, error) {
	app, merchant, serial, keyID := c.Config.WxApp, c.Config.Merchant, c.Config.Serial, c.Config.KeyID
	if app == "" || merchant == "" || serial == "" || keyID == "" {
		return nil, errors.New("wxpay_ids")
	}
	key := c.Secrets["wxpay_api_v3_key"]
	if len(key) != 32 {
		return nil, errors.New("wxpay_api_v3_key")
	}
	private, err := utils.LoadPrivateKey(c.Secrets["wxpay_private_key"])
	if err != nil {
		return nil, errors.New("wxpay_private_key")
	}
	public, err := utils.LoadPublicKey(c.Secrets["wxpay_public_key"])
	if err != nil {
		return nil, errors.New("wxpay_public_key")
	}
	verifier := verifiers.NewSHA256WithRSAPubkeyVerifier(keyID, *public)
	client, err := core.NewClient(context.Background(), option.WithMerchantCredential(merchant, serial, private), option.WithVerifier(verifier), option.WithHTTPClient(httpClient))
	if err != nil {
		return nil, errors.New("wxpay_ids")
	}
	handler, err := notify.NewRSANotifyHandler(key, verifier)
	if err != nil {
		return nil, errors.New("wxpay_ids")
	}
	return &wxChannel{app, merchant, native.NativeApiService{Client: client}, handler}, nil
}

func (a *wxChannel) create(ctx context.Context, o order, publicURL string) (checkout, error) {
	expiry := time.Unix(o.expires, 0).In(china)
	rsp, _, err := a.api.Prepay(ctx, native.PrepayRequest{
		Appid: &a.app, Mchid: &a.merchant, Description: &o.name, OutTradeNo: &o.trade,
		TimeExpire: &expiry, NotifyUrl: core.String(publicURL + "/notify/wxpay"), Amount: &native.Amount{Currency: core.String("CNY"), Total: &o.fen},
	})
	if err != nil || rsp == nil || rsp.CodeUrl == nil {
		return checkout{}, errUnavailable
	}
	return checkout{qr: *rsp.CodeUrl}, nil
}

func (a *wxChannel) query(ctx context.Context, trade string) (*receipt, error) {
	tx, _, err := a.api.QueryOrderByOutTradeNo(ctx, native.QueryOrderByOutTradeNoRequest{OutTradeNo: &trade, Mchid: &a.merchant})
	if core.IsAPIError(err, "ORDER_NOT_EXIST") {
		return nil, nil
	}
	if err != nil {
		return nil, errUnavailable
	}
	return a.receipt(tx)
}

func (a *wxChannel) verify(r *http.Request) (*receipt, error) {
	var tx payments.Transaction
	n, err := a.handler.ParseNotifyRequest(r.Context(), r, &tx)
	if err != nil || n.EventType != "TRANSACTION.SUCCESS" {
		return nil, errInvalid
	}
	return a.receipt(&tx)
}

func (a *wxChannel) receipt(tx *payments.Transaction) (*receipt, error) {
	if tx == nil || tx.Appid == nil || *tx.Appid != a.app || tx.Mchid == nil || *tx.Mchid != a.merchant || tx.TradeState == nil {
		return nil, errInvalid
	}
	if *tx.TradeState != "SUCCESS" {
		return nil, nil
	}
	if tx.OutTradeNo == nil || tx.TransactionId == nil || tx.Amount == nil || tx.Amount.Total == nil || tx.Amount.Currency == nil || *tx.Amount.Currency != "CNY" {
		return nil, errInvalid
	}
	return &receipt{*tx.OutTradeNo, *tx.TransactionId, *tx.Amount.Total}, nil
}
