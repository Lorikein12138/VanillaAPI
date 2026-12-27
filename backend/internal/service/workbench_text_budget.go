package service

import (
	"encoding/json"
	"math"
)

// Use the gateway's interval resolver, including explicit zeroes and
// multipliers. The estimate uses the likely context; the wallet ceiling must
// also cover tokenizers with a byte fallback and surrounding protocol frames.
func (o WorkbenchOption) textAmount(input, output int, tier *PricingInterval, conservative bool) (float64, error) {
	p := o.pricing
	if p.BillingMode == BillingModePerRequest {
		price := p.PerRequestPrice
		if tier != nil && tier.PerRequestPrice != nil {
			price = tier.PerRequestPrice
		}
		if price == nil || !validVideoUnitPrice(*price) {
			return 0, ErrWorkbenchOption
		}
		return *price * o.multiplier, nil
	}
	if p.InputPrice == nil && p.OutputPrice == nil {
		return 0, ErrWorkbenchOption
	}
	prices := &ModelPricing{}
	applyChannelTokenPriceOverrides(prices, p)
	if tier != nil {
		prices = intervalToModelPricing(tier, prices, p)
	}
	inputPrice := prices.InputPricePerToken
	if conservative {
		for _, rate := range []float64{prices.CacheReadPricePerToken, prices.CacheCreationPricePerToken, prices.CacheCreation5mPrice, prices.CacheCreation1hPrice} {
			inputPrice = math.Max(inputPrice, rate)
		}
		if prices.CacheCreation12hPricePerToken != nil {
			inputPrice = math.Max(inputPrice, *prices.CacheCreation12hPricePerToken)
		}
	}
	amount := (float64(input)*inputPrice + float64(output)*prices.OutputPricePerToken) * o.multiplier
	if !validVideoUnitPrice(amount) {
		return 0, ErrWorkbenchOption
	}
	return amount, nil
}

func (o WorkbenchOption) textBudget(in WorkbenchCreate, estimate float64) (float64, error) {
	// One token per encoded byte is deliberately conservative. Allow space
	// for message delimiters and the gateway's fixed system instructions.
	messages, _ := json.Marshal(in.Messages)
	bound := len(in.Prompt) + len(messages) + o.prefixBytes + 128 + 16*(len(in.Messages)+1)
	output := in.number("max_tokens")
	limit := estimate
	p := o.pricing
	if p.BillingMode != BillingModePerRequest || p.PerRequestPrice != nil {
		value, err := o.textAmount(bound, output, nil, true)
		if err != nil {
			return 0, err
		}
		limit = math.Max(limit, value)
	}
	for i := range p.Intervals {
		t := &p.Intervals[i]
		if t.MinTokens >= bound {
			continue
		}
		count := bound
		if t.MaxTokens != nil {
			count = min(count, *t.MaxTokens)
		}
		value, err := o.textAmount(count, output, t, true)
		if err != nil {
			return 0, err
		}
		limit = math.Max(limit, value)
	}
	return limit, nil
}
