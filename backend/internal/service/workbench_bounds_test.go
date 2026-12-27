//go:build unit

package service

import (
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func TestWorkbenchTextBoundCoversUnicodeContextAndReachableTiers(t *testing.T) {
	p := &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: wbPrice(.001), OutputPrice: wbPrice(0)}
	o := wbOption("responses", "text", p)
	input, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: strings.Repeat("黎", 100), Messages: []WorkbenchMessage{{"user", "你好"}, {"assistant", "大家好"}}})
	require.NoError(t, err)
	q, err := o.quote([]byte("test"), 1, 10, input, time.Now())
	require.NoError(t, err)
	require.Greater(t, q.ReservationCost, q.EstimatedCost)
	require.GreaterOrEqual(t, q.ReservationCost, 1.5*.001*float64(len(input.Prompt)+64))
	p.Intervals = []PricingInterval{{MinTokens: 200, InputMultiplier: wbPrice(2), OutputPrice: wbPrice(.001)}, {MinTokens: 100000, InputPrice: wbPrice(1e3)}}
	higher, err := o.quote([]byte("test"), 1, 10, input, time.Now())
	require.NoError(t, err)
	require.GreaterOrEqual(t, higher.ReservationCost, 1.5*(.002*300+.001*float64(input.number("max_tokens"))))
	require.Less(t, higher.ReservationCost, 10.)
	require.NotEqual(t, q.QuoteID, higher.QuoteID)
	p.BillingMode = BillingModePerRequest
	p.PerRequestPrice = wbPrice(.3)
	p.Intervals[0].PerRequestPrice = wbPrice(.5)
	bounded, err := o.quote([]byte("test"), 1, 10, input, time.Now())
	require.NoError(t, err)
	require.InDelta(t, .75, bounded.ReservationCost, 1e-9)
}
func TestWorkbenchQuotesMatchWalletRounding(t *testing.T) {
	for _, v := range []float64{.000000001, .000000005, .123456789} {
		o := wbOption("chat", "text", &ChannelModelPricing{BillingMode: BillingModePerRequest, PerRequestPrice: wbPrice(v)})
		o.multiplier = 1
		q, err := o.quote([]byte("test"), 1, 10, WorkbenchCreate{OptionID: o.ID, Prompt: "ok"}, time.Now())
		require.NoError(t, err)
		require.Equal(t, QuantizeUsageBillingAmount(v), q.EstimatedCost)
		require.Equal(t, q.EstimatedCost, q.ReservationCost)
	}
}
