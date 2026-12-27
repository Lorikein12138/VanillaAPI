package service

import (
	"slices"
	"strings"
)

func (o *WorkbenchOption) configureFields() {
	number := func(key string, low, high, step, value float64) {
		o.Fields = append(o.Fields, WorkbenchField{Key: key, Type: "number", Min: low, Max: high, Step: step, Default: value})
	}
	choice := func(key string, values ...string) {
		if len(values) > 0 {
			o.Fields = append(o.Fields, WorkbenchField{Key: key, Type: "select", Options: values, Default: values[0]})
		}
	}
	input := func(role, kind string, required bool, n int) {
		o.Inputs = append(o.Inputs, WorkbenchInput{Role: role, Kind: kind, Required: required, MaxCount: n})
	}
	switch o.Operation {
	case "text":
		number("max_tokens", 64, 8192, 1, 2048)
		// Reasoning-only OpenAI endpoints may reject an explicit temperature.
		if o.protocol == "messages" || o.protocol == "gemini" {
			number("temperature", 0, 1, .1, .7)
		}
	case "image", "edit":
		switch o.protocol {
		case "images":
			choice("size", "1024x1024", "1536x1024", "1024x1536")
			choice("quality", "auto", "low", "medium", "high")
		case "gemini_image":
			choice("size", "1K", "2K", "4K")
			choice("aspect_ratio", "1:1", "3:2", "2:3", "16:9", "9:16")
		case "grok_image":
			choice("aspect_ratio", "1:1", "3:2", "2:3", "16:9", "9:16")
		}
		if o.Operation == "edit" {
			maxInputs := 4
			if o.protocol == "grok_image" {
				maxInputs = 1
			}
			input("image", "image", true, maxInputs)
		}
	case "audio":
		number("duration", 1, 60, 1, 10)
		if o.pricing.AudioReferenceVideoSecondPrice != nil {
			input("reference_video", "video", false, 1)
		}
	case "tts":
		choice("voice", "Ara", "Eve", "Leo", "Rex", "Sal")
		choice("language", "zh", "en")
	case "video":
		maxDuration := VideoBillingMaxDurationSeconds
		if o.protocol == "compatible_video" {
			maxDuration = 60
		}
		resolutions, defaultDuration := o.videoFields(maxDuration)
		number("duration", 1, float64(maxDuration), 1, float64(defaultDuration))
		choice("resolution", resolutions...)
		choice("aspect_ratio", "16:9", "9:16", "1:1", "4:3", "3:4")
		input("first_frame", "image", false, 1)
		if o.protocol != "grok_video" {
			input("last_frame", "image", false, 1)
			input("reference_image", "image", false, 4)
		}
	}
}

// Start from priced specifications. A single unrestricted fallback is not a
// declaration that every possible video size exists.
func (o *WorkbenchOption) videoFields(maxDuration int) ([]string, int) {
	var values []string
	add := func(v string) {
		res, ok := LookupVideoBillingResolution(v)
		if !ok || slices.Contains(values, res) {
			return
		}
		if o.protocol != "compatible_video" && !slices.Contains(nativeVideoBillingResolutions, res) {
			return
		}
		values = append(values, res)
	}
	for _, v := range o.pricing.VideoRequestPriceTiers {
		add(v.Resolution)
	}
	for _, v := range o.pricing.Intervals {
		add(v.TierLabel)
	}
	if len(values) == 0 {
		add("720p")
	}
	if i := slices.Index(values, "720p"); i > 0 {
		values[i], values[0] = values[0], values[i]
	}
	// Compare adjacent whole seconds with the same resolver used at
	// checkout. Do not join equal prices across an unpriced gap, a change
	// of unit, or a resolution boundary.
	duration := 5
	resolutions := values[:0]
	for _, res := range values {
		start := len(o.VideoSpecs)
		for n := 1; n <= maxDuration; n++ {
			sel := o.videoSelection(res, n)
			if !sel.Matched || !validVideoUnitPrice(sel.UnitPrice*o.multiplier) {
				continue
			}
			unit := "request"
			if sel.Unit == VideoPricingUnitPerSecond {
				unit = "second"
			}
			price := sel.UnitPrice * o.multiplier
			if len(o.VideoSpecs) > start {
				prev := &o.VideoSpecs[len(o.VideoSpecs)-1]
				if prev.MaxSeconds+1 == n && prev.UnitPrice == price && prev.Unit == unit {
					prev.MaxSeconds = n
					continue
				}
			}
			o.VideoSpecs = append(o.VideoSpecs, WorkbenchVideoSpec{Resolution: res, MinSeconds: n, MaxSeconds: n, Unit: unit, UnitPrice: price})
		}
		if len(o.VideoSpecs) > start {
			resolutions = append(resolutions, res)
		}
	}
	if len(resolutions) > 0 && !o.videoSelection(resolutions[0], duration).Matched {
		duration = o.VideoSpecs[0].MinSeconds
	}
	return resolutions, duration
}

func (o *WorkbenchOption) videoSelection(res string, seconds int) VideoPriceSelection {
	return SelectVideoCardPricing(o.pricing, VideoPricingInput{Model: o.billingModel, Resolution: res, DurationSeconds: seconds, Count: 1, RateMultiplier: o.multiplier}, "workbench")
}

func (o *WorkbenchOption) imageUnitPrice(size string) *float64 {
	p := o.pricing
	tier := NormalizeImageBillingTierOrDefault(size)
	for _, v := range p.Intervals {
		if strings.EqualFold(v.TierLabel, tier) && v.PerRequestPrice != nil {
			return v.PerRequestPrice
		}
	}
	if p.PerRequestPrice != nil {
		return p.PerRequestPrice
	}
	return o.group.GetImagePrice(tier)
}

func workbenchScaledPrice(price *float64, multiplier float64) *float64 {
	if price == nil || !validVideoUnitPrice(*price*multiplier) {
		return nil
	}
	value := *price * multiplier
	return &value
}

func (o *WorkbenchOption) setDisplayPrice() bool {
	p := o.pricing
	if p == nil {
		return false
	}
	var unit *float64
	o.Unit = "request"
	switch o.Operation {
	case "video":
		if len(o.Fields) < 2 || o.Fields[1].Key != "resolution" {
			return false
		}
		resolution, validResolution := o.Fields[1].Default.(string)
		duration, validDuration := o.Fields[0].Default.(float64)
		if !validResolution || !validDuration {
			return false
		}
		sel := o.videoSelection(resolution, int(duration))
		if !sel.Matched {
			return false
		}
		if sel.Unit == VideoPricingUnitPerSecond {
			o.Unit = "second"
		}
		unit = &sel.UnitPrice
	case "audio":
		o.Unit, unit = "second", p.AudioSecondPrice
		o.ReferenceVideoUnitPrice = workbenchScaledPrice(p.AudioReferenceVideoSecondPrice, o.multiplier)
	case "tts":
		o.Unit, unit = "million_chars", p.PerRequestPrice
	case "image", "edit":
		o.Unit, unit = "image", o.imageUnitPrice("1K")
	case "text":
		unit = p.PerRequestPrice
		if p.BillingMode == BillingModeToken || p.BillingMode == "" {
			if p.InputPrice == nil && p.OutputPrice == nil {
				return false
			}
			o.InputUnitPrice = workbenchScaledPrice(p.InputPrice, 1_000_000*o.multiplier)
			o.OutputUnitPrice = workbenchScaledPrice(p.OutputPrice, 1_000_000*o.multiplier)
			price := p.InputPrice
			if price == nil {
				price = p.OutputPrice
			}
			million := *price * 1_000_000
			o.Unit, unit = "million_tokens", &million
		} else if unit == nil && len(p.Intervals) > 0 {
			unit = p.Intervals[0].PerRequestPrice
		}
	}
	if unit == nil || !validVideoUnitPrice(*unit) {
		return false
	}
	amount := *unit * o.multiplier
	if !validVideoUnitPrice(amount) {
		return false
	}
	o.UnitPrice = &amount
	return true
}
