//go:build unit

package provider

import (
	"github.com/smartwalle/alipay/v3"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v85"
	"testing"
)

func TestPendingEvidenceForExpiry(t *testing.T) {
	require.True(t, alipayPendingVerified("WAIT_BUYER_PAY"))
	require.True(t, wxPendingVerified("NOTPAY"))
	require.True(t, stripePendingVerified("requires_payment_method"))
	require.True(t, stripePendingVerified("requires_action"))
	require.True(t, stripePendingVerified("requires_confirmation"))
	require.True(t, airwallexPendingVerified("REQUIRES_PAYMENT_METHOD"))
	for _, state := range []string{"", "UNKNOWN", "PROCESSING", "USERPAYING", "SUCCEEDED", "REQUIRES_CAPTURE"} {
		require.False(t, wxPendingVerified(state))
		require.False(t, airwallexPendingVerified(state))
	}
	for _, state := range []string{"", "UNKNOWN", "TRADE_SUCCESS"} {
		require.False(t, alipayPendingVerified(alipay.TradeStatus(state)))
	}
	for _, state := range []string{"", "unknown", "processing", "requires_capture", "succeeded"} {
		require.False(t, stripePendingVerified(stripe.PaymentIntentStatus(state)))
	}
}
