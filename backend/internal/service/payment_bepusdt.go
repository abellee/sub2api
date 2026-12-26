package service

import (
	"context"
	"fmt"
	"math"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/provider"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// getBEpusdtCheckout checks ownership before contacting the gateway.
func (s *PaymentService) getBEpusdtCheckout(ctx context.Context, orderID, userID int64) (*dbent.PaymentOrder, *provider.BEpusdt, *provider.BEpusdtCheckout, error) {
	order, err := s.GetOrder(ctx, orderID, userID)
	if err != nil {
		return nil, nil, nil, err
	}
	prov, info, err := s.readBEpusdtCheckout(ctx, order)
	return order, prov, info, err
}

func (s *PaymentService) readBEpusdtCheckout(ctx context.Context, order *dbent.PaymentOrder) (*provider.BEpusdt, *provider.BEpusdtCheckout, error) {
	prov, err := s.getOrderProvider(ctx, order)
	if err != nil {
		return nil, nil, err
	}
	bepusdt, ok := prov.(*provider.BEpusdt)
	if !ok {
		return nil, nil, infraerrors.BadRequest("INVALID_PAYMENT_TYPE", "not a BEpusdt order")
	}
	info, err := bepusdt.Checkout(ctx, order.PaymentTradeNo)
	if err != nil {
		return nil, nil, err
	}
	amount, err := info.Money.Float64()
	if err != nil || info.OrderID != order.OutTradeNo || math.Abs(amount-order.PayAmount) > 0.005 {
		return nil, nil, fmt.Errorf("BEpusdt checkout does not match the payment order")
	}
	return bepusdt, info, nil
}

func (s *PaymentService) GetBEpusdtCheckout(ctx context.Context, orderID, userID int64) (*provider.BEpusdtCheckout, error) {
	order, prov, info, err := s.getBEpusdtCheckout(ctx, orderID, userID)
	if err != nil {
		return nil, err
	}
	if info.Status == 1 && order.Status == payment.OrderStatusPending && time.Now().Before(order.ExpiresAt) {
		methods, methodErr := prov.Methods(ctx, info.TradeID)
		if methodErr != nil {
			// A quote outage must not hide an already allocated payment address.
			if info.TradeType == "" {
				return nil, methodErr
			}
			return info, nil
		}
		if info.TradeType == "" {
			info.Methods = methods
		}
		for _, method := range methods {
			if method.Network == info.Network.Network {
				info.ExchangeRate = method.ExchangeRate
				break
			}
		}
	}
	return info, err
}

func (s *PaymentService) SelectBEpusdtNetwork(ctx context.Context, orderID, userID int64, network string) (*provider.BEpusdtCheckout, error) {
	order, prov, _, err := s.getBEpusdtCheckout(ctx, orderID, userID)
	if err != nil {
		return nil, err
	}
	return s.selectBEpusdtNetwork(ctx, order, prov, network)
}

func (s *PaymentService) selectBEpusdtNetwork(ctx context.Context, order *dbent.PaymentOrder, prov *provider.BEpusdt, network string) (*provider.BEpusdtCheckout, error) {
	// Serialize network selection across replicas before exposing a payment address.
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	locked, err := tx.PaymentOrder.Update().Where(paymentorder.IDEQ(order.ID), paymentorder.StatusEQ(payment.OrderStatusPending), paymentorder.ExpiresAtGT(time.Now())).SetStatus(payment.OrderStatusPending).Save(ctx)
	if err != nil {
		return nil, err
	}
	if locked == 0 {
		return nil, infraerrors.BadRequest("INVALID_STATUS", "payment network can no longer be selected")
	}
	info, err := prov.Checkout(ctx, order.PaymentTradeNo)
	if err != nil {
		return nil, err
	}
	if order.Status != payment.OrderStatusPending || time.Now().After(order.ExpiresAt) || info.Status != 1 || info.TradeType != "" {
		return nil, infraerrors.BadRequest("INVALID_STATUS", "payment network can no longer be selected")
	}
	methods, err := prov.Methods(ctx, info.TradeID)
	if err != nil {
		return nil, err
	}
	available := false
	for _, method := range methods {
		if method.Network == network {
			available = true
			break
		}
	}
	if !available {
		return nil, infraerrors.BadRequest("INVALID_PAYMENT_NETWORK", "payment network is not available")
	}
	if err := prov.SelectNetwork(ctx, info.TradeID, network); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	// Read back the gateway's exact amount and allocated address, including any amount adjustment.
	return s.GetBEpusdtCheckout(ctx, order.ID, order.UserID)
}
