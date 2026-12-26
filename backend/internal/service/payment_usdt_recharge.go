package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

// USDTRecharge deliberately excludes account details, provider IDs and redemption codes.
type USDTRecharge struct {
	OrderID    int64     `json:"order_id"`
	Status     string    `json:"status"`
	PayCNY     float64   `json:"pay_cny"`
	CreditUSD  float64   `json:"credit_usd"`
	ExpiresAt  time.Time `json:"expires_at"`
	Network    string    `json:"network,omitempty"`
	Address    string    `json:"address,omitempty"`
	AmountUSDT string    `json:"amount_usdt,omitempty"`
}

func usdtRechargeStatus(order *dbent.PaymentOrder) *USDTRecharge {
	result := &USDTRecharge{OrderID: order.ID, Status: order.Status, PayCNY: order.PayAmount, CreditUSD: order.Amount, ExpiresAt: order.ExpiresAt}
	if result.Status == OrderStatusPending && !time.Now().Before(result.ExpiresAt) {
		result.Status = OrderStatusExpired
	}
	return result
}

// Poll local fulfillment state. Provider callbacks and reconciliation update it independently.
func (s *PaymentService) GetUSDTRecharge(ctx context.Context, orderID, userID int64) (*USDTRecharge, error) {
	order, err := s.GetOrder(ctx, orderID, userID)
	if err != nil {
		return nil, err
	}
	if order.PaymentType != payment.TypeBEpusdt || order.OrderType != payment.OrderTypeBalance {
		return nil, infraerrors.NotFound("NOT_FOUND", "USDT recharge order not found")
	}
	return usdtRechargeStatus(order), nil
}

func (s *PaymentService) CreateUSDTRecharge(ctx context.Context, userID int64, amount float64, key, ip, host string) (*USDTRecharge, error) {
	if strings.TrimSpace(key) == "" {
		return nil, ErrIdempotencyKeyRequired
	}
	if decimal.NewFromFloat(amount).Exponent() < -2 {
		return nil, infraerrors.BadRequest("INVALID_AMOUNT", "CNY amount must have at most two decimal places")
	}
	coordinator := DefaultIdempotencyCoordinator()
	if coordinator == nil {
		return nil, ErrIdempotencyStoreUnavail
	}

	// Persist just the order ID before network selection. A retry resumes that
	// order after a gateway timeout and never replays stale transfer instructions.
	actor := "user:" + strconv.FormatInt(userID, 10)
	result, err := coordinator.Execute(ctx, IdempotencyExecuteOptions{
		Scope: "recharge.usdt." + actor, ActorScope: actor, Method: "POST", Route: "/v1/recharge/usdt",
		IdempotencyKey: key, Payload: amount, ExecutionTimeout: 20 * time.Second,
	}, func(createCtx context.Context) (any, error) {
		order, err := s.CreateOrder(createCtx, CreateOrderRequest{
			UserID: userID, PaymentType: payment.TypeBEpusdt, OrderType: payment.OrderTypeBalance,
			Amount: amount, ClientIP: ip, SrcHost: host, ReturnURL: "https://" + host + paymentResultReturnPath,
		})
		if err != nil {
			return nil, err
		}
		return strconv.FormatInt(order.OrderID, 10), nil
	})
	if err != nil {
		return nil, err
	}
	rawID, _ := result.Data.(string)
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		return nil, ErrIdempotencyStoreUnavail
	}
	order, err := s.GetOrder(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	response := usdtRechargeStatus(order)
	if response.Status != OrderStatusPending {
		return response, nil
	}

	prov, info, err := s.readBEpusdtCheckout(ctx, order)
	if err != nil {
		return nil, err
	}
	if info.Status == 1 && info.TradeType == "" {
		info, err = s.selectBEpusdtNetwork(ctx, order, prov, "bsc")
		if err != nil {
			return nil, err
		}
	}
	if info.Status == 2 {
		response.Status = OrderStatusPaid
		return response, nil
	}
	if info.ExpiresAt > 0 && info.ExpiresAt < response.ExpiresAt.Unix() {
		response.ExpiresAt = time.Unix(info.ExpiresAt, 0).UTC()
	}
	if !time.Now().Before(response.ExpiresAt) {
		response.Status = OrderStatusExpired
		return response, nil
	}
	quantity, err := decimal.NewFromString(info.ActualAmount)
	if info.Status != 1 || info.Network.Network != "bsc" || !strings.EqualFold(info.Network.Crypto, "USDT") ||
		strings.TrimSpace(info.Address) == "" || err != nil || !quantity.IsPositive() {
		return nil, infraerrors.ServiceUnavailable("USDT_CHECKOUT_UNAVAILABLE", "BEP20 transfer instructions unavailable")
	}
	response.Network, response.Address, response.AmountUSDT = "BEP20", info.Address, info.ActualAmount
	return response, nil
}
