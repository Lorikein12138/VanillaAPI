package provider

import (
	"strings"

	"github.com/smartwalle/alipay/v3"
	"github.com/stripe/stripe-go/v85"
)

// QueryOrder retains its conservative pending fallback for display. Automatic
// expiry needs positive evidence that payment is still awaiting customer action.
// In-flight and authorized payments must not be treated as unpaid.
func alipayPendingVerified(status alipay.TradeStatus) bool {
	return status == alipay.TradeStatusWaitBuyerPay
}

func wxPendingVerified(state string) bool {
	return state == "NOTPAY"
}

func stripePendingVerified(status stripe.PaymentIntentStatus) bool {
	switch status {
	case stripe.PaymentIntentStatusRequiresPaymentMethod, stripe.PaymentIntentStatusRequiresConfirmation, stripe.PaymentIntentStatusRequiresAction:
		return true
	default:
		return false
	}
}

func airwallexPendingVerified(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "REQUIRES_PAYMENT_METHOD")
}
