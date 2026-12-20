package service

import (
	"fmt"
	"math"
)

func calculateAudioDurationCost(pricing *ChannelModelPricing, durationMS int64, referenceVideo bool, multiplier float64) (*CostBreakdown, error) {
	if pricing == nil || pricing.BillingMode != BillingModeAudio || durationMS <= 0 {
		return nil, fmt.Errorf("audio pricing and positive actual duration are required")
	}
	unitPrice := pricing.AudioSecondPrice
	if referenceVideo {
		unitPrice = pricing.AudioReferenceVideoSecondPrice
	}
	if unitPrice == nil || *unitPrice < 0 || math.IsNaN(*unitPrice) || math.IsInf(*unitPrice, 0) {
		return nil, fmt.Errorf("invalid audio second price")
	}
	total := float64(durationMS) / 1000 * *unitPrice
	return &CostBreakdown{TotalCost: total, ActualCost: total * math.Max(0, multiplier), BillingMode: string(BillingModeAudio)}, nil
}

type AudioProfitVetoError struct{}

func (*AudioProfitVetoError) Error() string {
	return "audio account fails the configured profit margin"
}
