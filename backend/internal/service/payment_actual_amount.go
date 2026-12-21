package service

import (
	"context"
	"fmt"
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

func actualPaymentCreditEnabled(order *dbent.PaymentOrder) bool {
	if order == nil || order.OrderType != payment.OrderTypeBalance {
		return false
	}
	enabled, _ := order.ProviderSnapshot["actual_payment_credit"].(bool)
	return enabled
}

func actualOrderCanRecover(order *dbent.PaymentOrder) bool {
	return actualPaymentCreditEnabled(order) && order.PaidAt == nil && (order.Status == OrderStatusFailed || order.Status == OrderStatusCancelled)
}

// PaymentOrderOriginalPayAmount retains the protocol amount used for the
// merchant order and callback even after PayAmount reflects actual settlement.
func PaymentOrderOriginalPayAmount(order *dbent.PaymentOrder) *float64 {
	if !actualPaymentCreditEnabled(order) {
		return nil
	}
	original, err := strconv.ParseFloat(psSnapshotStringValue(order.ProviderSnapshot["original_pay_amount"]), 64)
	if err != nil || !isValidProviderAmount(original) {
		return nil
	}
	return &original
}

// Float order adjustments are bounded by VanillaPay's supported 999-cent
// maximum. The original quote fixes the conversion, fee and promotion rates.
func settleActualPayment(order *dbent.PaymentOrder, trade string, paid float64, providerKey string, metadata map[string]string) (float64, float64, float64, error) {
	if !actualPaymentCreditEnabled(order) {
		return paid, order.Amount, order.BonusAmount, nil
	}
	original := PaymentOrderOriginalPayAmount(order)
	if providerKey != payment.TypeEasyPay || original == nil || metadata["easypay_order_confirmed"] != "true" {
		return 0, 0, 0, fmt.Errorf("easypay actual payment requires confirmed order query")
	}
	originalString := strconv.FormatFloat(*original, 'f', 2, 64)
	if metadata["easypay_query_order"] != order.OutTradeNo || metadata["easypay_query_money"] != originalString || decimal.NewFromFloat(paid).Cmp(decimal.NewFromFloat(*original)) != 0 {
		return 0, 0, 0, fmt.Errorf("easypay original payment amount or order mismatch")
	}
	if callback, present := metadata["easypay_callback_money"]; present && callback != originalString {
		return 0, 0, 0, fmt.Errorf("easypay callback original payment amount mismatch")
	}
	if queryTrade := metadata["easypay_query_trade"]; queryTrade != "" && queryTrade != trade {
		return 0, 0, 0, fmt.Errorf("easypay query trade_no mismatch")
	}
	if order.PaymentTradeNo != "" && order.PaymentTradeNo != trade {
		return 0, 0, 0, fmt.Errorf("easypay settlement trade_no mismatch")
	}
	actual := metadata["actual_money"]
	if actual == "" {
		created, _ := order.ProviderSnapshot["payment_create_completed"].(bool)
		if _, known := order.ProviderSnapshot["payment_info"]; known || !created || metadata["easypay_actual_extension"] == "true" {
			return 0, 0, 0, fmt.Errorf("easypay actual payment amount is missing")
		}
		actual = strconv.FormatFloat(*original, 'f', 2, 64)
	}
	actualDecimal, err := decimal.NewFromString(actual)
	originalDecimal := decimal.NewFromFloat(*original)
	if err != nil || !actualDecimal.IsPositive() || !actualDecimal.Equal(actualDecimal.Round(2)) ||
		actualDecimal.Sub(originalDecimal).Abs().GreaterThan(decimal.New(999, -2)) {
		return 0, 0, 0, fmt.Errorf("invalid easypay actual payment amount")
	}
	settled := actualDecimal.InexactFloat64()
	if order.PaidAt != nil || order.Status == OrderStatusCompleted {
		if settled != order.PayAmount {
			return 0, 0, 0, fmt.Errorf("easypay actual payment amount conflicts with recorded payment")
		}
		return settled, order.Amount, order.BonusAmount, nil
	}
	if actualDecimal.Equal(originalDecimal) {
		return settled, order.Amount, order.BonusAmount, nil
	}
	credit, bonus, err := calculateActualRechargeQuote(order, actualDecimal)
	if err != nil {
		return 0, 0, 0, err
	}
	return settled, credit, bonus, nil
}

func PaymentOrderRequiresManualRefund(order *dbent.PaymentOrder) bool {
	original := PaymentOrderOriginalPayAmount(order)
	return original != nil && order.PaidAt != nil && order.PayAmount != *original
}

type PaymentOrderSettlementDetails struct {
	OriginalPayAmount    *float64 `json:"original_pay_amount,omitempty"`
	SettledBaseAmount    *float64 `json:"settled_base_amount,omitempty"`
	SettledFeeAmount     *float64 `json:"settled_fee_amount,omitempty"`
	ManualRefundRequired bool     `json:"manual_refund_required,omitempty"`
}

func PaymentOrderSettlement(order *dbent.PaymentOrder) PaymentOrderSettlementDetails {
	details := PaymentOrderSettlementDetails{
		OriginalPayAmount:    PaymentOrderOriginalPayAmount(order),
		ManualRefundRequired: PaymentOrderRequiresManualRefund(order),
	}
	if details.OriginalPayAmount != nil && order.PaidAt != nil {
		fee, err := decimal.NewFromString(psSnapshotStringValue(order.ProviderSnapshot["recharge_fee_rate"]))
		if err == nil && !fee.IsNegative() {
			gross := decimal.NewFromFloat(order.PayAmount)
			principal := actualGatewayPrincipal(gross, fee)
			baseAmount, feeAmount := principal.InexactFloat64(), gross.Sub(principal).InexactFloat64()
			details.SettledBaseAmount, details.SettledFeeAmount = &baseAmount, &feeAmount
		}
	}
	return details
}

func calculateActualRechargeQuote(order *dbent.PaymentOrder, gross decimal.Decimal) (float64, float64, error) {
	multiplier, multErr := decimal.NewFromString(psSnapshotStringValue(order.ProviderSnapshot["recharge_multiplier"]))
	percent, percentErr := decimal.NewFromString(psSnapshotStringValue(order.ProviderSnapshot["recharge_bonus_percent"]))
	fee, feeErr := decimal.NewFromString(psSnapshotStringValue(order.ProviderSnapshot["recharge_fee_rate"]))
	mode, modeOK := NormalizeRechargeBonusMode(psSnapshotStringValue(order.ProviderSnapshot["recharge_bonus_mode"]))
	hundred := decimal.NewFromInt(100)
	if multErr != nil || !multiplier.IsPositive() || percentErr != nil || percent.IsNegative() || feeErr != nil || fee.IsNegative() || !modeOK ||
		(mode == RechargeBonusModeDiscount && percent.GreaterThanOrEqual(hundred)) {
		return 0, 0, fmt.Errorf("invalid actual recharge quote snapshot")
	}
	base := actualGatewayPrincipal(gross, fee)
	paidCredit := base.Mul(multiplier).Round(2)
	if mode == RechargeBonusModeDiscount {
		total := base.Mul(hundred).Mul(multiplier).Div(hundred.Sub(percent)).Round(2)
		return total.InexactFloat64(), total.Sub(paidCredit).InexactFloat64(), nil
	}
	bonus := paidCredit.Mul(percent).Div(hundred).Round(2)
	return paidCredit.Add(bonus).InexactFloat64(), bonus.InexactFloat64(), nil
}

func actualGatewayPrincipal(gross, fee decimal.Decimal) decimal.Decimal {
	hundred := decimal.NewFromInt(100)
	// Charge principal in whole cents. With an upward-rounded gateway fee,
	// ceil(principal_cents * (1 + feeRate/100)) <= settled gross cents.
	// The maximum such principal is floor(gross_cents / (1 + feeRate/100)).
	// If the floating amount lands between representable totals, the residual
	// cent is fee, never extra principal.
	baseCents, _ := gross.Mul(hundred).QuoRem(decimal.NewFromInt(1).Add(fee.Div(hundred)), 0)
	return baseCents.Div(hundred)
}

const paymentActualExtensionObserved = "PAYMENT_ACTUAL_EXTENSION_OBSERVED"

// Record capability from the authenticated query before rejecting its payment
// verdict. An inconsistent or incomplete amount still establishes that this
// order cannot safely use the ordinary EasyPay price fallback.
func (s *PaymentService) rememberActualPaymentExtension(ctx context.Context, order *dbent.PaymentOrder, providerKey string, metadata map[string]string) error {
	if !actualPaymentCreditEnabled(order) || metadata["easypay_actual_extension"] != "true" {
		return nil
	}
	if providerKey != payment.TypeEasyPay || metadata["easypay_query_order"] != order.OutTradeNo {
		return fmt.Errorf("easypay actual extension identity mismatch")
	}
	if err := validateProviderNotificationMetadata(order, providerKey, metadata); err != nil {
		return err
	}
	return s.observeActualPaymentExtension(ctx, order)
}

func actualPaymentUnpaidQueryMatches(order *dbent.PaymentOrder, providerKey string, metadata map[string]string) bool {
	original := PaymentOrderOriginalPayAmount(order)
	if original == nil || providerKey != payment.TypeEasyPay || metadata["easypay_unpaid_confirmed"] != "true" || metadata["easypay_query_order"] != order.OutTradeNo ||
		validateProviderNotificationMetadata(order, providerKey, metadata) != nil {
		return false
	}
	if amount := metadata["easypay_query_money"]; amount != "" && amount != strconv.FormatFloat(*original, 'f', 2, 64) {
		return false
	}
	trade := metadata["easypay_query_trade"]
	return trade == "" || order.PaymentTradeNo == "" || order.PaymentTradeNo == trade
}

func (s *PaymentService) observeActualPaymentExtension(ctx context.Context, order *dbent.PaymentOrder) error {
	oid := strconv.FormatInt(order.ID, 10)
	matches := []predicate.PaymentAuditLog{paymentauditlog.OrderIDEQ(oid), paymentauditlog.ActionEQ(paymentActualExtensionObserved)}
	exists, err := s.entClient.PaymentAuditLog.Query().Where(matches...).Exist(ctx)
	if err != nil || exists {
		return err
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Serialise observation with PAID CAS. A settlement that was calculated
	// before this durable evidence must retry instead of falling back to price.
	updated, err := tx.PaymentOrder.Update().Where(paymentorder.IDEQ(order.ID), paymentorder.PaidAtIsNil()).
		SetUpdatedAt(time.Now().UTC()).Save(ctx)
	if err != nil {
		return err
	}
	if updated == 0 {
		return nil
	}
	exists, err = tx.PaymentAuditLog.Query().Where(matches...).Exist(ctx)
	if err != nil {
		return err
	}
	if !exists {
		_, err = tx.PaymentAuditLog.Create().SetOrderID(oid).SetAction(paymentActualExtensionObserved).SetDetail("{}").SetOperator(payment.TypeEasyPay).Save(ctx)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
