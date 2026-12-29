package service

import (
	"fmt"
	"slices"
	"strings"
)

// Model-specific controls must survive every possible account mapping.
// Routing itself can enforce a size tier, so a single matching account
// suffices for that tier. Account identifiers never enter the catalog.
func (o *WorkbenchOption) configureImageFields(accounts []Account) {
	choice := func(key string, values ...string) {
		o.Fields = append(o.Fields, WorkbenchField{Key: key, Type: "select", Options: values, Default: values[0]})
	}
	allModels := func(supported func(string) bool) bool {
		if len(accounts) == 0 {
			return supported(o.billingModel)
		}
		for i := range accounts {
			name := strings.ToLower(strings.TrimSpace(accounts[i].GetMappedModel(o.billingModel)))
			if !supported(name[strings.LastIndex(name, "/")+1:]) {
				return false
			}
		}
		return true
	}
	o.ImageUnitPrices = map[string]float64{}
	sizes := func(values ...string) bool {
		var allowed []string
		for _, v := range values {
			tier := NormalizeImageBillingTierOrDefault(v)
			price := workbenchScaledPrice(o.imageUnitPrice(v), o.multiplier)
			if price == nil {
				continue
			}
			if o.protocol == "images" && len(accounts) > 0 && !slices.ContainsFunc(accounts, func(a Account) bool { return a.SupportsOpenAIImageSizeTier(tier) }) {
				continue
			}
			allowed = append(allowed, v)
			o.ImageUnitPrices[tier] = *price
		}
		if len(allowed) == 0 {
			return false
		}
		choice("size", allowed...)
		return true
	}
	switch o.protocol {
	case "grok_image":
		if !sizes("1K", "2K") {
			return
		}
		var ratios []string
		for _, r := range grokImagineAspectRatioValues {
			ratios = append(ratios, r.label)
		}
		choice("aspect_ratio", ratios...)
	case "gemini_image":
		resolutions := []string{"1K", "2K", "4K"}
		if !allModels(func(m string) bool { return !strings.HasPrefix(m, "gemini-2.5-flash-image") }) {
			resolutions = []string{"1K"}
		}
		if !sizes(resolutions...) {
			return
		}
		ratios := []string{"1:1", "3:2", "2:3", "16:9", "9:16", "4:3", "3:4", "4:5", "5:4", "21:9"}
		if allModels(func(m string) bool {
			return strings.HasPrefix(m, "gemini-3.1-flash-image") || strings.HasPrefix(m, "gemini-nano-banana-2.1") || isGeminiNanoBanana3(m)
		}) {
			ratios = append(ratios, "1:4", "4:1", "1:8", "8:1")
		}
		choice("aspect_ratio", ratios...)
	case "images":
		legacy := func(m string) bool {
			return m == "gpt-image-1" || m == "gpt-image-1-mini" || m == "gpt-image-1.5" || m == "gpt-image-1.5-2025-12-16"
		}
		flare := func(m string) bool {
			return (strings.HasPrefix(m, "gpt-image-2.5-") && usesCodexDirectImages(m)) || m == "gpt-image-2.6-sunburst" || m == "gpt-image-2.6-flare"
		}
		custom := func(m string) bool { return flare(m) || m == "gpt-image-2" || m == "gpt-image-2-2026-04-21" }
		options := []string{"1024x1024", "1536x1024", "1024x1536"}
		if allModels(custom) {
			options = append(options, "1536x864", "864x1536", "1280x960", "960x1280", "1280x1024", "1024x1280", "2048x2048", "2048x1152", "1152x2048", "2560x1440", "1440x2560", "3840x2160", "2160x3840")
		}
		if !sizes(options...) {
			return
		}
		if allModels(custom) {
			for _, tier := range openAIImageSizeTierOrder {
				if _, ok := o.ImageUnitPrices[tier]; ok {
					o.Fields[0].CustomTiers = append(o.Fields[0].CustomTiers, tier)
				}
			}
		}
		if allModels(flare) {
			choice("quality", "auto", "low", "medium", "high", "xhigh", "max")
			choice("complexity", "auto", "low", "medium", "high")
		} else {
			choice("quality", "auto", "low", "medium", "high")
		}
		if !allModels(func(m string) bool { return custom(m) || legacy(m) }) {
			return
		}
		if allModels(func(m string) bool { return legacy(m) || flare(m) }) {
			choice("background", "auto", "opaque", "transparent")
		} else {
			choice("background", "auto", "opaque")
		}
		choice("output_format", "png", "webp", "jpeg")
		o.Fields = append(o.Fields, WorkbenchField{Key: "output_compression", Type: "number", Max: 100, Step: 1, Default: float64(100)})
		choice("moderation", "auto", "low")
		// The Responses bridge drops input_fidelity. Only direct edits
		// and API-key routes on compatible legacy models support it.
		if o.Operation == "edit" && allModels(func(m string) bool { return legacy(m) && m != "gpt-image-1-mini" }) && !slices.ContainsFunc(accounts, func(a Account) bool {
			return a.Type != AccountTypeAPIKey && !usesCodexDirectImages(a.GetMappedModel(o.billingModel))
		}) {
			choice("input_fidelity", "auto", "low", "high")
		}
	}
}

func (f WorkbenchField) validImageDimensions(size string) bool {
	if f.Key != "size" || len(f.CustomTiers) == 0 || len(size) > 9 {
		return false
	}
	w, h, ok := parseImageBillingDimensions(size)
	return ok && w <= 3840 && h <= 3840 && w%16 == 0 && h%16 == 0 && w <= 3*h && h <= 3*w &&
		w*h >= 655360 && w*h <= 8294400 && fmt.Sprintf("%dx%d", w, h) == size &&
		slices.Contains(f.CustomTiers, NormalizeImageBillingTierOrDefault(size))
}
