package service

import (
	"context"
	"fmt"
	"math"
	"net/http"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type GroupNarrowPatch interface {
	Operation() string
	apply(*Group) error
}

type GroupPresentation struct {
	DisplayCategory               *string `json:"display_category,omitempty"`
	ModelType                     *string `json:"model_type,omitempty"`
	ModelPlazaOriginalPriceSource *string `json:"model_plaza_original_price_source,omitempty"`
}

func (GroupPresentation) Operation() string { return "presentation" }
func GroupPresentationFromGroup(g *Group) GroupPresentation {
	return GroupPresentation{
		DisplayCategory:               &g.DisplayCategory,
		ModelType:                     &g.ModelType,
		ModelPlazaOriginalPriceSource: &g.ModelPlazaOriginalPriceSource,
	}
}

type GroupDisplayIcon struct {
	DisplayPlatformIcon *string `json:"display_platform_icon"`
}

func (GroupDisplayIcon) Operation() string { return "display-icon" }

type GroupPeakPricing struct {
	PeakRateEnabled    *bool    `json:"peak_rate_enabled,omitempty"`
	PeakStart          *string  `json:"peak_start,omitempty"`
	PeakEnd            *string  `json:"peak_end,omitempty"`
	PeakRateMultiplier *float64 `json:"peak_rate_multiplier,omitempty"`
}

func (GroupPeakPricing) Operation() string { return "peak-pricing" }
func GroupPeakPricingFromGroup(g *Group) GroupPeakPricing {
	return GroupPeakPricing{
		PeakRateEnabled:    &g.PeakRateEnabled,
		PeakStart:          &g.PeakStart,
		PeakEnd:            &g.PeakEnd,
		PeakRateMultiplier: &g.PeakRateMultiplier,
	}
}

type GroupModelPricingSettings struct {
	LongContextPricingEnabled *bool                  `json:"long_context_pricing_enabled,omitempty"`
	ModelPricing              *[]ChannelModelPricing `json:"model_pricing,omitempty"`
}

func (GroupModelPricingSettings) Operation() string { return "model-pricing" }
func GroupModelPricingSettingsFromGroup(g *Group) GroupModelPricingSettings {
	return GroupModelPricingSettings{
		LongContextPricingEnabled: &g.LongContextPricingEnabled,
		ModelPricing:              &g.ModelPricing,
	}
}

type GroupMediaPricing struct {
	ImageRateIndependent         *bool                          `json:"image_rate_independent,omitempty"`
	ImageRateMultiplier          *float64                       `json:"image_rate_multiplier,omitempty"`
	ImagePrice1K                 *float64                       `json:"image_price_1k,omitempty"`
	ImagePrice2K                 *float64                       `json:"image_price_2k,omitempty"`
	ImagePrice4K                 *float64                       `json:"image_price_4k,omitempty"`
	ImagePrice8K                 *float64                       `json:"image_price_8k,omitempty"`
	BatchImageDiscountMultiplier *float64                       `json:"batch_image_discount_multiplier,omitempty"`
	BatchImageHoldMultiplier     *float64                       `json:"batch_image_hold_multiplier,omitempty"`
	VideoRateIndependent         *bool                          `json:"video_rate_independent,omitempty"`
	VideoRateMultiplier          *float64                       `json:"video_rate_multiplier,omitempty"`
	VideoPrice480P               *float64                       `json:"video_price_480p,omitempty"`
	VideoPrice720P               *float64                       `json:"video_price_720p,omitempty"`
	VideoPrice1080P              *float64                       `json:"video_price_1080p,omitempty"`
	VideoPrice1440P              *float64                       `json:"video_price_1440p,omitempty"`
	VideoPrice960P               *float64                       `json:"video_price_960p,omitempty"`
	VideoPrice768P               *float64                       `json:"video_price_768p,omitempty"`
	VideoModelPrices             *map[string]map[string]float64 `json:"video_model_prices,omitempty"`
	AudioRealtimePricePerMin     *float64                       `json:"audio_realtime_price_per_min,omitempty"`
	AudioTTSPricePerMillionChars *float64                       `json:"audio_tts_price_per_million_chars,omitempty"`
	AudioSTTPricePerHour         *float64                       `json:"audio_stt_price_per_hour,omitempty"`
	ImageCountBilling            *bool                          `json:"image_count_billing,omitempty"`
}

func (GroupMediaPricing) Operation() string { return "multimedia-pricing" }
func GroupMediaPricingFromGroup(g *Group) GroupMediaPricing {
	return GroupMediaPricing{
		ImageRateIndependent:         &g.ImageRateIndependent,
		ImageRateMultiplier:          &g.ImageRateMultiplier,
		ImagePrice1K:                 g.ImagePrice1K,
		ImagePrice2K:                 g.ImagePrice2K,
		ImagePrice4K:                 g.ImagePrice4K,
		ImagePrice8K:                 g.ImagePrice8K,
		BatchImageDiscountMultiplier: &g.BatchImageDiscountMultiplier,
		BatchImageHoldMultiplier:     &g.BatchImageHoldMultiplier,
		VideoRateIndependent:         &g.VideoRateIndependent,
		VideoRateMultiplier:          &g.VideoRateMultiplier,
		VideoPrice480P:               g.VideoPrice480P,
		VideoPrice720P:               g.VideoPrice720P,
		VideoPrice1080P:              g.VideoPrice1080P,
		VideoPrice1440P:              g.VideoPrice1440P,
		VideoPrice960P:               g.VideoPrice960P,
		VideoPrice768P:               g.VideoPrice768P,
		VideoModelPrices:             &g.VideoModelPrices,
		AudioRealtimePricePerMin:     g.AudioRealtimePricePerMin,
		AudioTTSPricePerMillionChars: g.AudioTTSPricePerMillionChars,
		AudioSTTPricePerHour:         g.AudioSTTPricePerHour,
		ImageCountBilling:            &g.ImageCountBilling,
	}
}

func requireGroupPatch(present bool) error {
	if !present {
		return infraerrors.BadRequest("EMPTY_GROUP_PATCH", "At least one group setting is required")
	}
	return nil
}

func (p GroupPresentation) apply(g *Group) error {
	if p.DisplayCategory != nil {
		category, err := NormalizeGroupDisplayCategory(*p.DisplayCategory)
		if err != nil {
			return infraerrors.Newf(http.StatusBadRequest, "INVALID_GROUP_DISPLAY_CATEGORY", "%v", err)
		}
		g.DisplayCategory = category
	}
	if p.ModelType != nil {
		kind, err := normalizeGroupModelType(*p.ModelType)
		if err != nil {
			return infraerrors.BadRequest("INVALID_GROUP_MODEL_TYPE", err.Error())
		}
		g.ModelType = kind
	}
	if p.ModelPlazaOriginalPriceSource != nil {
		source, err := normalizeModelPlazaPriceSource(*p.ModelPlazaOriginalPriceSource)
		if err != nil {
			return infraerrors.BadRequest("INVALID_MODEL_PLAZA_PRICE_SOURCE", err.Error())
		}
		g.ModelPlazaOriginalPriceSource = source
	}
	return requireGroupPatch(p.DisplayCategory != nil || p.ModelType != nil || p.ModelPlazaOriginalPriceSource != nil)
}

func (p GroupDisplayIcon) apply(g *Group) error {
	if p.DisplayPlatformIcon == nil {
		return requireGroupPatch(false)
	}
	if DisplayPlatformIconKey(g.DisplayCategory) == "" {
		return infraerrors.BadRequest("INVALID_GROUP_DISPLAY_PLATFORM_ICON", "Custom display category is required")
	}
	if err := validateDisplayPlatformIcon(g.DisplayCategory, p.DisplayPlatformIcon); err != nil {
		return err
	}
	g.DisplayPlatformIcon = p.DisplayPlatformIcon
	return nil
}

func (p GroupPeakPricing) apply(g *Group) error {
	if err := requireGroupPatch(p.PeakRateEnabled != nil || p.PeakStart != nil || p.PeakEnd != nil || p.PeakRateMultiplier != nil); err != nil {
		return err
	}
	if p.PeakRateEnabled != nil {
		g.PeakRateEnabled = *p.PeakRateEnabled
	}
	if p.PeakStart != nil {
		g.PeakStart = *p.PeakStart
	}
	if p.PeakEnd != nil {
		g.PeakEnd = *p.PeakEnd
	}
	if p.PeakRateMultiplier != nil {
		g.PeakRateMultiplier = *p.PeakRateMultiplier
	}
	g.PeakRateEnabled, g.PeakStart, g.PeakEnd, g.PeakRateMultiplier = NormalizePeakRateConfig(g.SubscriptionType, g.PeakRateEnabled, g.PeakStart, g.PeakEnd, g.PeakRateMultiplier)
	if err := ValidatePeakRateConfig(g.SubscriptionType, g.PeakRateEnabled, g.PeakStart, g.PeakEnd, g.PeakRateMultiplier); err != nil {
		return infraerrors.BadRequest("INVALID_PEAK_RATE_CONFIG", err.Error())
	}
	return nil
}

func (p GroupModelPricingSettings) apply(g *Group) error {
	if p.LongContextPricingEnabled != nil {
		g.LongContextPricingEnabled = *p.LongContextPricingEnabled
	}
	if p.ModelPricing != nil {
		pricing, err := normalizeGroupModelPricing(g.Platform, *p.ModelPricing)
		if err != nil {
			return err
		}
		g.ModelPricing = pricing
	}
	return requireGroupPatch(p.LongContextPricingEnabled != nil || p.ModelPricing != nil)
}

func (p GroupMediaPricing) apply(g *Group) error {
	if err := requireGroupPatch(p.ImageRateIndependent != nil || p.ImageRateMultiplier != nil || p.ImagePrice1K != nil || p.ImagePrice2K != nil || p.ImagePrice4K != nil || p.ImagePrice8K != nil || p.BatchImageDiscountMultiplier != nil || p.BatchImageHoldMultiplier != nil || p.VideoRateIndependent != nil || p.VideoRateMultiplier != nil || p.VideoPrice480P != nil || p.VideoPrice720P != nil || p.VideoPrice1080P != nil || p.VideoPrice1440P != nil || p.VideoPrice960P != nil || p.VideoPrice768P != nil || p.VideoModelPrices != nil || p.AudioRealtimePricePerMin != nil || p.AudioTTSPricePerMillionChars != nil || p.AudioSTTPricePerHour != nil || p.ImageCountBilling != nil); err != nil {
		return err
	}
	if p.ImageRateIndependent != nil {
		g.ImageRateIndependent = *p.ImageRateIndependent
	}
	if p.ImageRateMultiplier != nil {
		if *p.ImageRateMultiplier < 0 || math.IsNaN(*p.ImageRateMultiplier) || math.IsInf(*p.ImageRateMultiplier, 0) {
			return infraerrors.BadRequest("INVALID_MEDIA_PRICING", "image_rate_multiplier must be nonnegative")
		}
		g.ImageRateMultiplier = *p.ImageRateMultiplier
	}
	if p.ImagePrice1K != nil {
		g.ImagePrice1K = normalizePrice(p.ImagePrice1K)
	}
	if p.ImagePrice2K != nil {
		g.ImagePrice2K = normalizePrice(p.ImagePrice2K)
	}
	if p.ImagePrice4K != nil {
		g.ImagePrice4K = normalizePrice(p.ImagePrice4K)
	}
	if p.ImagePrice8K != nil {
		g.ImagePrice8K = normalizePrice(p.ImagePrice8K)
	}
	if p.BatchImageDiscountMultiplier != nil {
		if *p.BatchImageDiscountMultiplier < 0 || math.IsNaN(*p.BatchImageDiscountMultiplier) || math.IsInf(*p.BatchImageDiscountMultiplier, 0) {
			return infraerrors.BadRequest("INVALID_MEDIA_PRICING", "batch_image_discount_multiplier must be nonnegative")
		}
		g.BatchImageDiscountMultiplier = *p.BatchImageDiscountMultiplier
	}
	if p.BatchImageHoldMultiplier != nil {
		if *p.BatchImageHoldMultiplier < 0 || math.IsNaN(*p.BatchImageHoldMultiplier) || math.IsInf(*p.BatchImageHoldMultiplier, 0) {
			return infraerrors.BadRequest("INVALID_MEDIA_PRICING", "batch_image_hold_multiplier must be nonnegative")
		}
		g.BatchImageHoldMultiplier = *p.BatchImageHoldMultiplier
	}
	if p.VideoRateIndependent != nil {
		g.VideoRateIndependent = *p.VideoRateIndependent
	}
	if p.VideoRateMultiplier != nil {
		if *p.VideoRateMultiplier < 0 || math.IsNaN(*p.VideoRateMultiplier) || math.IsInf(*p.VideoRateMultiplier, 0) {
			return infraerrors.BadRequest("INVALID_MEDIA_PRICING", "video_rate_multiplier must be nonnegative")
		}
		g.VideoRateMultiplier = *p.VideoRateMultiplier
	}
	if p.VideoPrice480P != nil {
		g.VideoPrice480P = normalizePrice(p.VideoPrice480P)
	}
	if p.VideoPrice720P != nil {
		g.VideoPrice720P = normalizePrice(p.VideoPrice720P)
	}
	if p.VideoPrice1080P != nil {
		g.VideoPrice1080P = normalizePrice(p.VideoPrice1080P)
	}
	if p.VideoPrice1440P != nil {
		g.VideoPrice1440P = normalizePrice(p.VideoPrice1440P)
	}
	if p.VideoPrice960P != nil {
		g.VideoPrice960P = normalizePrice(p.VideoPrice960P)
	}
	if p.VideoPrice768P != nil {
		g.VideoPrice768P = normalizePrice(p.VideoPrice768P)
	}
	if p.VideoModelPrices != nil {
		g.VideoModelPrices = NormalizeVideoModelPrices(*p.VideoModelPrices)
	}
	if p.AudioRealtimePricePerMin != nil {
		g.AudioRealtimePricePerMin = normalizePrice(p.AudioRealtimePricePerMin)
	}
	if p.AudioTTSPricePerMillionChars != nil {
		g.AudioTTSPricePerMillionChars = normalizePrice(p.AudioTTSPricePerMillionChars)
	}
	if p.AudioSTTPricePerHour != nil {
		g.AudioSTTPricePerHour = normalizePrice(p.AudioSTTPricePerHour)
	}
	if p.ImageCountBilling != nil {
		g.ImageCountBilling = *p.ImageCountBilling
	}
	if (p.BatchImageDiscountMultiplier != nil || p.BatchImageHoldMultiplier != nil) && g.BatchImageHoldMultiplier < g.BatchImageDiscountMultiplier {
		return infraerrors.BadRequest("INVALID_MEDIA_PRICING", "batch_image_hold_multiplier must be >= batch_image_discount_multiplier")
	}
	if p.ImageCountBilling != nil && (!g.AllowImageGeneration || (g.Platform != PlatformComposite && g.Platform != PlatformOpenAI)) {
		g.ImageCountBilling = false
	}
	return nil
}

func (s *adminServiceImpl) UpdateGroupNarrow(ctx context.Context, id int64, patch GroupNarrowPatch) (*Group, error) {
	if err := s.ValidateSimpleModeGroupOperation(AdminGroupOperationCompositeRoute); err != nil {
		return nil, err
	}
	repo, ok := s.groupRepo.(interface {
		UpdateGroupNarrow(context.Context, int64, string, func(*Group) error) (*Group, error)
	})
	if !ok {
		return nil, infraerrors.ServiceUnavailable("GROUP_NARROW_UNAVAILABLE", "Narrow group management unavailable")
	}
	result, err := repo.UpdateGroupNarrow(ctx, id, patch.Operation(), patch.apply)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("group update returned no group")
	}
	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByGroupID(ctx, id)
	}
	return result, nil
}
