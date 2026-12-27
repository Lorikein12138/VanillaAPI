package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/servertiming"
)

// --- Cancel & Expire ---

// Cancel rate limit configuration constants.
const (
	rateLimitUnitDay               = "day"
	rateLimitUnitMinute            = "minute"
	rateLimitUnitHour              = "hour"
	rateLimitModeFixed             = "fixed"
	checkPaidResultAlreadyPaid     = "already_paid"
	checkPaidResultPaidUnfulfilled = "paid_unfulfilled"
	checkPaidResultPaidUnconfirmed = "paid_unconfirmed"
	checkPaidResultCancelled       = "cancelled"
	checkPaidResultTerminalSynced  = "terminal_synced"
	checkPaidResultPendingVerified = "pending_verified"
	// The payment provider could not confirm whether expiry may close the order.
	checkPaidResultQueryFailed = "query_failed"

	pendingPaymentReconcileLimit = 20
	paymentExpiryPageSize        = 100

	// paymentExpiryQueryRetryWindow bounds how long the expiry job keeps a
	// timed-out order pending while the upstream status query keeps failing.
	// After it the order expires anyway; a late success webhook still
	// recovers it.
	paymentExpiryQueryRetryWindow = time.Hour
)

type checkPaidOptions struct {
	cancelIfUnpaid         bool
	expiring               bool
	syncTerminal           bool
	requireVerifiedPending bool
}

func (s *PaymentService) checkCancelRateLimit(ctx context.Context, userID int64, cfg *PaymentConfig) error {
	if !cfg.CancelRateLimitEnabled || cfg.CancelRateLimitMax <= 0 {
		return nil
	}
	windowStart := cancelRateLimitWindowStart(cfg)
	operator := fmt.Sprintf("user:%d", userID)
	count, err := s.entClient.PaymentAuditLog.Query().
		Where(
			paymentauditlog.ActionEQ("ORDER_CANCELLED"),
			paymentauditlog.OperatorEQ(operator),
			paymentauditlog.CreatedAtGTE(windowStart),
		).Count(ctx)
	if err != nil {
		slog.Error("check cancel rate limit failed", "userID", userID, "error", err)
		return nil // fail open
	}
	if count >= cfg.CancelRateLimitMax {
		return infraerrors.TooManyRequests("CANCEL_RATE_LIMITED", "cancel rate limited").
			WithMetadata(map[string]string{
				"max":    strconv.Itoa(cfg.CancelRateLimitMax),
				"window": strconv.Itoa(cfg.CancelRateLimitWindow),
				"unit":   cfg.CancelRateLimitUnit,
			})
	}
	return nil
}

func cancelRateLimitWindowStart(cfg *PaymentConfig) time.Time {
	now := time.Now()
	w := cfg.CancelRateLimitWindow
	if w <= 0 {
		w = 1
	}
	unit := cfg.CancelRateLimitUnit
	if unit == "" {
		unit = rateLimitUnitDay
	}
	if cfg.CancelRateLimitMode == rateLimitModeFixed {
		switch unit {
		case rateLimitUnitMinute:
			t := now.Truncate(time.Minute)
			return t.Add(-time.Duration(w-1) * time.Minute)
		case rateLimitUnitDay:
			y, m, d := now.Date()
			t := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
			return t.AddDate(0, 0, -(w - 1))
		default: // hour
			t := now.Truncate(time.Hour)
			return t.Add(-time.Duration(w-1) * time.Hour)
		}
	}
	// rolling window
	switch unit {
	case rateLimitUnitMinute:
		return now.Add(-time.Duration(w) * time.Minute)
	case rateLimitUnitDay:
		return now.AddDate(0, 0, -w)
	default: // hour
		return now.Add(-time.Duration(w) * time.Hour)
	}
}

func (s *PaymentService) CancelOrder(ctx context.Context, orderID, userID int64) (string, error) {
	o, err := s.entClient.PaymentOrder.Get(ctx, orderID)
	if err != nil {
		return "", infraerrors.NotFound("NOT_FOUND", "order not found")
	}
	if o.UserID != userID {
		return "", infraerrors.Forbidden("FORBIDDEN", "no permission for this order")
	}
	if o.Status != OrderStatusPending {
		return "", infraerrors.BadRequest("INVALID_STATUS", "order cannot be cancelled in current status")
	}
	return s.cancelCore(ctx, o, OrderStatusCancelled, fmt.Sprintf("user:%d", userID), "user cancelled order")
}

func (s *PaymentService) AdminCancelOrder(ctx context.Context, orderID int64) (string, error) {
	o, err := s.entClient.PaymentOrder.Get(ctx, orderID)
	if err != nil {
		return "", infraerrors.NotFound("NOT_FOUND", "order not found")
	}
	if o.Status != OrderStatusPending {
		return "", infraerrors.BadRequest("INVALID_STATUS", "order cannot be cancelled in current status")
	}
	return s.cancelCore(ctx, o, OrderStatusCancelled, "admin", "admin cancelled order")
}

func (s *PaymentService) cancelCore(ctx context.Context, o *dbent.PaymentOrder, fs, op, ad string) (string, error) {
	if fs == OrderStatusExpired || o.PaymentTradeNo != "" || o.PaymentType != "" {
		switch s.checkPaidWithOptions(ctx, o, checkPaidOptions{cancelIfUnpaid: true, expiring: fs == OrderStatusExpired}) {
		case checkPaidResultAlreadyPaid, checkPaidResultPaidUnfulfilled:
			return checkPaidResultAlreadyPaid, nil
		case checkPaidResultPaidUnconfirmed:
			if fs != OrderStatusExpired {
				return "", paymentVerificationUnavailable()
			}
			return checkPaidResultPaidUnconfirmed, nil
		case checkPaidResultQueryFailed:
			if actualPaymentCreditEnabled(o) && fs != OrderStatusExpired {
				return "", paymentVerificationUnavailable()
			}
			if fs == OrderStatusExpired && time.Since(o.ExpiresAt) < paymentExpiryQueryRetryWindow {
				return checkPaidResultQueryFailed, nil
			}
		}
	}
	update := s.entClient.PaymentOrder.Update().Where(paymentorder.IDEQ(o.ID), paymentorder.StatusEQ(OrderStatusPending))
	if actualPaymentCreditEnabled(o) {
		update.Where(paymentorder.PaymentTradeNoEQ(o.PaymentTradeNo))
	}
	c, err := update.SetStatus(fs).Save(ctx)
	if err != nil {
		return "", fmt.Errorf("update order status: %w", err)
	}
	if c == 0 && actualPaymentCreditEnabled(o) && fs != OrderStatusExpired {
		current, getErr := s.entClient.PaymentOrder.Get(ctx, o.ID)
		if getErr != nil {
			return "", getErr
		}
		if current.PaidAt != nil {
			return checkPaidResultAlreadyPaid, nil
		}
		return "", paymentVerificationUnavailable()
	}
	if c == 0 && fs == OrderStatusExpired {
		// A webhook or another worker won the status update.
		return "", nil
	}
	if c > 0 {
		auditAction := "ORDER_CANCELLED"
		if fs == OrderStatusExpired {
			auditAction = "ORDER_EXPIRED"
		}
		s.writeAuditLog(ctx, o.ID, auditAction, op, map[string]any{"detail": ad})
	}
	return checkPaidResultCancelled, nil
}

func (s *PaymentService) reconcilePaid(ctx context.Context, o *dbent.PaymentOrder) string {
	return s.checkPaidWithOptions(ctx, o, checkPaidOptions{})
}

func (s *PaymentService) checkPaidWithOptions(ctx context.Context, o *dbent.PaymentOrder, opts checkPaidOptions) string {
	prov, err := s.getOrderProvider(ctx, o)
	if err != nil || prov == nil {
		return checkPaidResultQueryFailed
	}
	queryRef := paymentOrderQueryReference(o, prov)
	if queryRef == "" {
		return checkPaidResultQueryFailed
	}
	finishProviderCall := servertiming.ObserveDependency(ctx, "payment")
	resp, err := prov.QueryOrder(ctx, queryRef)
	finishProviderCall()
	if err != nil {
		slog.Warn("query upstream failed", "orderID", o.ID, "error", err)
		return checkPaidResultQueryFailed
	}
	if resp == nil {
		return checkPaidResultQueryFailed
	}
	if err := s.rememberActualPaymentExtension(ctx, o, prov.ProviderKey(), resp.Metadata); err != nil {
		if resp.Status == payment.ProviderStatusPaid {
			return checkPaidResultPaidUnconfirmed
		}
		return checkPaidResultQueryFailed
	}
	if actualPaymentCreditEnabled(o) && resp.Status != payment.ProviderStatusPaid && !actualPaymentUnpaidQueryMatches(o, prov.ProviderKey(), resp.Metadata) {
		return checkPaidResultQueryFailed
	}
	if resp.Status == payment.ProviderStatusPaid {
		if !isValidProviderAmount(resp.Amount) {
			s.writeAuditLog(ctx, o.ID, "PAYMENT_INVALID_AMOUNT", prov.ProviderKey(), map[string]any{
				"expected": o.PayAmount,
				"paid":     resp.Amount,
				"tradeNo":  resp.TradeNo,
				"queryRef": queryRef,
			})
			slog.Warn("query upstream returned invalid paid amount", "orderID", o.ID, "queryRef", queryRef, "paid", resp.Amount)
			retriedResp, retryOK := requeryPaidOrderOnce(ctx, prov, queryRef)
			if retriedResp != nil {
				if err := s.rememberActualPaymentExtension(ctx, o, prov.ProviderKey(), retriedResp.Metadata); err != nil {
					return checkPaidResultPaidUnconfirmed
				}
			}
			if !retryOK {
				if actualPaymentCreditEnabled(o) {
					return checkPaidResultPaidUnconfirmed
				}
				return checkPaidResultQueryFailed
			}
			resp = retriedResp
		}
		notificationTradeNo := o.PaymentTradeNo
		if upstreamTradeNo := strings.TrimSpace(resp.TradeNo); actualPaymentCreditEnabled(o) {
			if explicitTradeNo := resp.Metadata["easypay_query_trade"]; explicitTradeNo != "" {
				notificationTradeNo = explicitTradeNo
			}
		} else if paymentOrderShouldPersistUpstreamTradeNo(queryRef, upstreamTradeNo, notificationTradeNo) {
			if _, updateErr := s.entClient.PaymentOrder.Update().
				Where(paymentorder.IDEQ(o.ID)).
				SetPaymentTradeNo(upstreamTradeNo).
				Save(ctx); updateErr != nil {
				slog.Error("persist upstream trade no during checkPaid failed", "orderID", o.ID, "tradeNo", upstreamTradeNo, "error", updateErr)
			} else {
				o.PaymentTradeNo = upstreamTradeNo
			}
			notificationTradeNo = upstreamTradeNo
		}
		if err := s.HandlePaymentNotification(ctx, &payment.PaymentNotification{TradeNo: notificationTradeNo, OrderID: o.OutTradeNo, Amount: resp.Amount, Status: payment.ProviderStatusSuccess, Metadata: resp.Metadata}, prov.ProviderKey()); err != nil {
			slog.Error("fulfillment failed during checkPaid", "orderID", o.ID, "error", err)
			if actualPaymentCreditEnabled(o) {
				// A fulfillment failure after a successful settlement is already paid.
				current, getErr := s.entClient.PaymentOrder.Get(ctx, o.ID)
				if getErr != nil || current.PaidAt == nil {
					return checkPaidResultPaidUnconfirmed
				}
			}
			// Upstream confirmed payment so callers must not cancel or expire the order,
			// while reconciliation must not count an unfulfilled order as recovered.
			return checkPaidResultPaidUnfulfilled
		}
		return checkPaidResultAlreadyPaid
	}
	if opts.expiring {
		// Only act on recognized unpaid states. An ambiguous response must
		// never cause an upstream cancellation, even after our retry window.
		switch resp.Status {
		case payment.ProviderStatusPending:
			if !resp.PendingVerified {
				return checkPaidResultQueryFailed
			}
		case payment.ProviderStatusExpired, payment.ProviderStatusCancelled, payment.ProviderStatusFailed:
			return "" // Already terminal upstream; only the local status remains.
		default:
			return checkPaidResultQueryFailed
		}
	}
	if opts.requireVerifiedPending && resp.Status == payment.ProviderStatusPending && resp.PendingVerified && s.canSyncEasyPayTerminal(ctx, o, prov) {
		return checkPaidResultPendingVerified
	}
	if opts.syncTerminal && (resp.Status == payment.ProviderStatusExpired || resp.Status == payment.ProviderStatusCancelled) && s.canSyncEasyPayTerminal(ctx, o, prov) {
		status, action := OrderStatusExpired, "ORDER_EXPIRED"
		if resp.Status == payment.ProviderStatusCancelled {
			status, action = OrderStatusCancelled, "ORDER_CANCELLED"
		}
		updated, err := s.entClient.PaymentOrder.Update().
			Where(paymentorder.IDEQ(o.ID), paymentorder.StatusEQ(OrderStatusPending)).
			SetStatus(status).Save(ctx)
		if err != nil {
			slog.Error("sync upstream terminal order failed", "orderID", o.ID, "error", err)
			return ""
		}
		if updated > 0 {
			s.writeAuditLog(ctx, o.ID, action, "system", map[string]any{"detail": "upstream order terminal", "provider": prov.ProviderKey()})
		}
		// A zero-row CAS may mean a success notification won the race. The
		// caller must reload in either case rather than returning stale state.
		return checkPaidResultTerminalSynced
	}
	if !opts.cancelIfUnpaid {
		return ""
	}
	if cp, ok := prov.(payment.CancelableProvider); ok {
		finishProviderCall := servertiming.ObserveDependency(ctx, "payment")
		cancelErr := cp.CancelPayment(ctx, queryRef)
		finishProviderCall()
		if (opts.expiring || actualPaymentCreditEnabled(o)) && cancelErr != nil {
			// A payment may have settled between the query and the close request.
			return checkPaidResultQueryFailed
		}
	}
	return ""
}

func (s *PaymentService) canSyncEasyPayTerminal(ctx context.Context, o *dbent.PaymentOrder, prov payment.Provider) bool {
	if o.Status != OrderStatusPending || o.OrderType != payment.OrderTypeBalance || prov.ProviderKey() != payment.TypeEasyPay {
		return false
	}
	if snapshot := psOrderProviderSnapshot(o); snapshot != nil && snapshot.PaymentMode != "" {
		return snapshot.PaymentMode == "qrcode"
	}
	inst, err := s.getOrderProviderInstance(ctx, o)
	return err == nil && inst != nil && inst.PaymentMode == "qrcode"
}

// Missing provider/mode evidence must not silently exempt a possible EasyPay
// QR recharge from verification. Known non-target providers/modes keep their
// existing behavior; canSyncEasyPayTerminal still requires positive QR evidence.
func (s *PaymentService) requiresEasyPayPendingVerification(ctx context.Context, o *dbent.PaymentOrder) bool {
	if o.Status != OrderStatusPending || o.OrderType != payment.OrderTypeBalance {
		return false
	}
	key, mode := strings.TrimSpace(psStringValue(o.ProviderKey)), ""
	if snapshot := psOrderProviderSnapshot(o); snapshot != nil {
		if snapshot.ProviderKey != "" {
			key = snapshot.ProviderKey
		}
		mode = snapshot.PaymentMode
	}
	if key != "" && key != payment.TypeEasyPay {
		return false
	}
	if key == payment.TypeEasyPay && mode != "" {
		return mode != "popup" && mode != "redirect"
	}
	inst, err := s.getOrderProviderInstance(ctx, o)
	if err != nil {
		return key == payment.TypeEasyPay || psHasPinnedProviderInstance(o)
	}
	if inst != nil {
		if key == "" {
			key = inst.ProviderKey
		}
		if mode == "" {
			mode = inst.PaymentMode
		}
	}
	if key == "" {
		key = paymentOrderFallbackProviderKey(s.registry, o)
	}
	return key == payment.TypeEasyPay && mode != "popup" && mode != "redirect"
}

func paymentVerificationUnavailable() error {
	return infraerrors.ServiceUnavailable("PAYMENT_VERIFICATION_UNAVAILABLE", "Payment verification is temporarily unavailable; please retry.")
}

func requeryPaidOrderOnce(ctx context.Context, prov payment.Provider, queryRef string) (*payment.QueryOrderResponse, bool) {
	if prov == nil || strings.TrimSpace(queryRef) == "" {
		return nil, false
	}
	finishProviderCall := servertiming.ObserveDependency(ctx, "payment")
	resp, err := prov.QueryOrder(ctx, queryRef)
	finishProviderCall()
	if err != nil {
		slog.Warn("query upstream retry failed", "queryRef", queryRef, "error", err)
		return nil, false
	}
	if resp == nil || resp.Status != payment.ProviderStatusPaid || !isValidProviderAmount(resp.Amount) {
		return resp, false
	}
	return resp, true
}

func paymentOrderQueryReference(order *dbent.PaymentOrder, prov payment.Provider) string {
	if order == nil {
		return ""
	}

	providerKey := ""
	if prov != nil {
		providerKey = strings.TrimSpace(prov.ProviderKey())
	}
	if providerKey == "" {
		if snapshot := psOrderProviderSnapshot(order); snapshot != nil {
			providerKey = strings.TrimSpace(snapshot.ProviderKey)
		}
	}
	if providerKey == "" {
		providerKey = strings.TrimSpace(psStringValue(order.ProviderKey))
	}
	if providerKey == "" {
		providerKey = strings.TrimSpace(order.PaymentType)
	}

	switch payment.GetBasePaymentType(providerKey) {
	case payment.TypeAlipay, payment.TypeEasyPay, payment.TypeWxpay:
		return strings.TrimSpace(order.OutTradeNo)
	default:
		if tradeNo := strings.TrimSpace(order.PaymentTradeNo); tradeNo != "" {
			return tradeNo
		}
		return strings.TrimSpace(order.OutTradeNo)
	}
}

func paymentOrderShouldPersistUpstreamTradeNo(queryRef, upstreamTradeNo, currentTradeNo string) bool {
	upstreamTradeNo = strings.TrimSpace(upstreamTradeNo)
	if upstreamTradeNo == "" {
		return false
	}
	if strings.EqualFold(upstreamTradeNo, strings.TrimSpace(currentTradeNo)) {
		return false
	}
	if strings.EqualFold(upstreamTradeNo, strings.TrimSpace(queryRef)) {
		return false
	}
	return true
}

// VerifyOrderByOutTradeNo actively queries the upstream provider to check
// if a payment was made, and processes it if so. This handles the case where
// the provider's notify callback was missed (e.g. EasyPay popup mode).
func (s *PaymentService) VerifyOrderByOutTradeNo(ctx context.Context, outTradeNo string, userID int64) (*dbent.PaymentOrder, error) {
	outTradeNo, err := normalizeOrderLookupOutTradeNo(outTradeNo)
	if err != nil {
		return nil, err
	}
	o, err := s.entClient.PaymentOrder.Query().
		Where(paymentorder.OutTradeNo(outTradeNo)).
		Only(ctx)
	if err != nil {
		return nil, infraerrors.NotFound("NOT_FOUND", "order not found")
	}
	if o.UserID != userID {
		return nil, infraerrors.Forbidden("FORBIDDEN", "no permission for this order")
	}
	// Only verify orders that are still pending or recently expired
	if o.Status == OrderStatusPending || o.Status == OrderStatusExpired || actualOrderCanRecover(o) {
		requireVerifiedPending := s.requiresEasyPayPendingVerification(ctx, o)
		result := s.checkPaidWithOptions(ctx, o, checkPaidOptions{syncTerminal: true, requireVerifiedPending: requireVerifiedPending})
		if result == checkPaidResultPaidUnconfirmed {
			return nil, paymentVerificationUnavailable()
		}
		if requireVerifiedPending || result == checkPaidResultAlreadyPaid || result == checkPaidResultPaidUnfulfilled || result == checkPaidResultTerminalSynced {
			// Reload order to get updated status
			o, err = s.entClient.PaymentOrder.Get(ctx, o.ID)
			if err != nil {
				if requireVerifiedPending {
					return nil, paymentVerificationUnavailable()
				}
				return nil, fmt.Errorf("reload order: %w", err)
			}
			if requireVerifiedPending && o.Status == OrderStatusPending && result != checkPaidResultPendingVerified {
				return nil, paymentVerificationUnavailable()
			}
		}
	}
	return o, nil
}

// ReconcilePendingPaymentOrders actively checks recent pending Alipay and WeChat
// orders so missed provider notifications do not wait until order expiry to fulfill.
func (s *PaymentService) ReconcilePendingPaymentOrders(ctx context.Context) (int, error) {
	now := time.Now()
	orders, err := s.entClient.PaymentOrder.Query().
		Where(
			paymentorder.StatusEQ(OrderStatusPending),
			paymentorder.ExpiresAtGT(now),
			paymentorder.Or(
				paymentorder.PaymentTypeEQ(payment.TypeWxpay),
				paymentorder.PaymentTypeHasPrefix(payment.TypeWxpay+"_"),
				paymentorder.ProviderKeyEQ(payment.TypeWxpay),
				paymentorder.ProviderKeyHasPrefix(payment.TypeWxpay+"_"),
				paymentorder.PaymentTypeEQ(payment.TypeAlipay),
				paymentorder.PaymentTypeHasPrefix(payment.TypeAlipay+"_"),
				paymentorder.ProviderKeyEQ(payment.TypeAlipay),
				paymentorder.ProviderKeyHasPrefix(payment.TypeAlipay+"_"),
			),
		).
		Order(dbent.Asc(paymentorder.FieldCreatedAt)).
		Limit(pendingPaymentReconcileLimit).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("query pending payment orders: %w", err)
	}

	recovered := 0
	for _, order := range orders {
		if s.reconcilePaid(ctx, order) == checkPaidResultAlreadyPaid {
			recovered++
		}
	}
	return recovered, nil
}

// VerifyOrderPublic returns the currently persisted public order state without
// triggering any upstream reconciliation. Signed resume-token recovery is the
// only public recovery path allowed to query upstream state.
func (s *PaymentService) VerifyOrderPublic(ctx context.Context, outTradeNo string) (*dbent.PaymentOrder, error) {
	outTradeNo, err := normalizeOrderLookupOutTradeNo(outTradeNo)
	if err != nil {
		return nil, err
	}
	o, err := s.entClient.PaymentOrder.Query().
		Where(paymentorder.OutTradeNo(outTradeNo)).
		Only(ctx)
	if err != nil {
		return nil, infraerrors.NotFound("NOT_FOUND", "order not found")
	}
	return o, nil
}

func normalizeOrderLookupOutTradeNo(raw string) (string, error) {
	outTradeNo := strings.TrimSpace(raw)
	if outTradeNo == "" {
		return "", infraerrors.BadRequest("INVALID_OUT_TRADE_NO", "out_trade_no is required")
	}
	if len(outTradeNo) > 64 {
		return "", infraerrors.BadRequest("INVALID_OUT_TRADE_NO", "out_trade_no is invalid")
	}
	for _, ch := range outTradeNo {
		switch {
		case ch >= 'a' && ch <= 'z':
		case ch >= 'A' && ch <= 'Z':
		case ch >= '0' && ch <= '9':
		case ch == '_' || ch == '-':
		default:
			return "", infraerrors.BadRequest("INVALID_OUT_TRADE_NO", "out_trade_no is invalid")
		}
	}
	return outTradeNo, nil
}

func (s *PaymentService) ExpireTimedOutOrders(ctx context.Context) (int, error) {
	expired, _, err := s.expireTimedOutOrders(ctx, 0)
	return expired, err
}

// Resume interrupted sweeps after the last attempted ID so a slow pending
// order cannot monopolize every cycle. A completed sweep resets the cursor.
func (s *PaymentService) expireTimedOutOrders(ctx context.Context, afterID int64) (int, int64, error) {
	now := time.Now()
	var expired, failed int
	var firstErr error
	for {
		orders, err := s.entClient.PaymentOrder.Query().Where(
			paymentorder.StatusEQ(OrderStatusPending), paymentorder.ExpiresAtLTE(now), paymentorder.IDGT(afterID),
		).Order(dbent.Asc(paymentorder.FieldID)).Limit(paymentExpiryPageSize).All(ctx)
		if err != nil {
			return expired, afterID, errors.Join(firstErr, fmt.Errorf("query expired: %w", err))
		}
		for _, o := range orders {
			if err := ctx.Err(); err != nil {
				return expired, afterID, errors.Join(firstErr, err)
			}
			afterID = o.ID
			// A provider notification may still be in flight at expiry.
			outcome, err := s.cancelCore(ctx, o, OrderStatusExpired, "system", "order expired")
			if err != nil {
				failed++
				if firstErr == nil {
					firstErr = fmt.Errorf("expire order %d: %w", o.ID, err)
				}
				continue
			}
			switch outcome {
			case checkPaidResultAlreadyPaid:
				slog.Info("order was paid during expiry", "orderID", o.ID)
			case checkPaidResultPaidUnconfirmed, checkPaidResultQueryFailed:
				slog.Warn("upstream settlement/query failed, keeping order pending for the next expiry run", "orderID", o.ID)
			case checkPaidResultCancelled:
				expired++
			}
		}
		if len(orders) < paymentExpiryPageSize {
			// The page was fully attempted, including a possible timeout on
			// its final query. Revisit pending orders from the start next time.
			afterID = 0
		}
		if afterID == 0 || ctx.Err() != nil {
			break
		}
	}
	if firstErr != nil {
		firstErr = fmt.Errorf("%d order expiry updates failed: %w", failed, firstErr)
	}
	return expired, afterID, errors.Join(firstErr, ctx.Err())
}

// getOrderProvider creates a provider using the order's original instance config.
// Falls back to registry lookup if instance ID is missing (legacy orders).
func (s *PaymentService) getOrderProvider(ctx context.Context, o *dbent.PaymentOrder) (payment.Provider, error) {
	inst, err := s.getOrderProviderInstance(ctx, o)
	if err != nil {
		return nil, fmt.Errorf("load order provider instance: %w", err)
	}
	if inst != nil {
		return s.createProviderFromInstance(ctx, inst)
	}
	if !paymentOrderAllowsRegistryFallback(o) {
		return nil, fmt.Errorf("order %d provider instance is unresolved", o.ID)
	}
	providerKey := paymentOrderFallbackProviderKey(s.registry, o)
	if providerKey == "" {
		return nil, fmt.Errorf("order %d provider fallback key is missing", o.ID)
	}
	if !s.webhookRegistryFallbackAllowed(ctx, providerKey) {
		return nil, fmt.Errorf("order %d provider fallback is ambiguous for %s", o.ID, providerKey)
	}
	s.EnsureProviders(ctx)
	return s.registry.GetProvider(o.PaymentType)
}

func paymentOrderAllowsRegistryFallback(order *dbent.PaymentOrder) bool {
	if order == nil {
		return false
	}
	if psOrderProviderSnapshot(order) != nil {
		return false
	}
	if strings.TrimSpace(psStringValue(order.ProviderInstanceID)) != "" {
		return false
	}
	if strings.TrimSpace(psStringValue(order.ProviderKey)) != "" {
		return false
	}
	return true
}

func paymentOrderFallbackProviderKey(registry *payment.Registry, order *dbent.PaymentOrder) string {
	if order == nil {
		return ""
	}
	if registry != nil {
		if key := strings.TrimSpace(registry.GetProviderKey(payment.PaymentType(order.PaymentType))); key != "" {
			return key
		}
	}
	return strings.TrimSpace(payment.GetBasePaymentType(strings.TrimSpace(order.PaymentType)))
}

func (s *PaymentService) createProviderFromInstance(ctx context.Context, inst *dbent.PaymentProviderInstance) (payment.Provider, error) {
	if inst == nil {
		return nil, fmt.Errorf("payment provider instance is missing")
	}

	cfg, err := s.loadBalancer.GetInstanceConfig(ctx, int64(inst.ID))
	if err != nil {
		return nil, fmt.Errorf("load provider instance config: %w", err)
	}
	if inst.PaymentMode != "" {
		cfg["paymentMode"] = inst.PaymentMode
	}

	instID := strconv.FormatInt(int64(inst.ID), 10)
	prov, err := createPaymentProviderFromInstance(inst.ProviderKey, instID, cfg)
	if err != nil {
		return nil, fmt.Errorf("create provider from instance: %w", err)
	}
	return prov, nil
}

func psStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
