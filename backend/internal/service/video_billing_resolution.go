package service

import (
	"slices"
	"strconv"
	"strings"
)

const (
	VideoBillingResolution360P  = "360p"
	VideoBillingResolution480P  = "480p"
	VideoBillingResolution608P  = "608p"
	VideoBillingResolution720P  = "720p"
	VideoBillingResolution768P  = "768p"
	VideoBillingResolution896P  = "896p"
	VideoBillingResolution960P  = "960p"
	VideoBillingResolution1080P = "1080p"
	VideoBillingResolution1088P = "1088p"
	VideoBillingResolution1280P = "1280p"
	VideoBillingResolution1440P = "1440p"
	VideoBillingResolution2K    = "2k"
	VideoBillingResolution2160P = "2160p"
)

// Native Grok bounds retain the provider's existing resolution catalog.
var nativeVideoBillingResolutions = []string{
	VideoBillingResolution480P, VideoBillingResolution720P, VideoBillingResolution768P,
	VideoBillingResolution960P, VideoBillingResolution1080P, VideoBillingResolution1440P,
}

// Only these legacy tiers may inherit a generic fallback. Additional short
// edges must be explicitly priced on the applicable model's card.
// 2K is independent of 1440p because providers can price both separately.
var videoQuoteResolutions = []string{
	VideoBillingResolution360P, VideoBillingResolution480P, VideoBillingResolution608P,
	VideoBillingResolution720P, VideoBillingResolution768P, VideoBillingResolution896P,
	VideoBillingResolution960P, VideoBillingResolution1080P, VideoBillingResolution1088P,
	VideoBillingResolution1280P, VideoBillingResolution1440P, VideoBillingResolution2K, VideoBillingResolution2160P,
}

// xAI 视频生成按秒计费，duration 请求参数允许 1-15 秒；未指定时上游默认生成 8 秒。
// 计费时长必须与上游实际消耗对齐，否则用户可通过拉长 duration 套利（提交时长由用户控制）。
const (
	VideoBillingMinDurationSeconds     = 1
	VideoBillingMaxDurationSeconds     = 15
	VideoBillingDefaultDurationSeconds = 8
)

// NormalizeVideoBillingDurationSecondsOrDefault 归一化计费用视频时长：
// 未指定（<=0）按上游默认 8 秒计，超出上游允许区间按边界收敛。
func NormalizeVideoBillingDurationSecondsOrDefault(durationSeconds int) int {
	if durationSeconds <= 0 {
		return VideoBillingDefaultDurationSeconds
	}
	if durationSeconds < VideoBillingMinDurationSeconds {
		return VideoBillingMinDurationSeconds
	}
	if durationSeconds > VideoBillingMaxDurationSeconds {
		return VideoBillingMaxDurationSeconds
	}
	return durationSeconds
}

// The canonical short edge plus "p" must fit usage_logs.video_resolution (varchar(10)).
func videoPixels(raw string) (int, bool) {
	if len(raw) == 0 || len(raw) > 9 || raw[0] < '1' || raw[0] > '9' {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	return n, err == nil
}

// LookupVideoBillingResolution normalizes price labels and compatible wire
// aliases. A syntactically valid dimension alone never implies a price.
func LookupVideoBillingResolution(resolution string) (string, bool) {
	value := strings.ToLower(strings.TrimSpace(resolution))
	switch value {
	case "sd":
		return VideoBillingResolution480P, true
	case "hd":
		return VideoBillingResolution720P, true
	case "full_hd", "full-hd", "fhd":
		return VideoBillingResolution1080P, true
	case "qhd":
		return VideoBillingResolution1440P, true
	case "2k":
		return VideoBillingResolution2K, true
	case "4k", "uhd":
		return VideoBillingResolution2160P, true
	}
	if width, height, ok := strings.Cut(strings.ReplaceAll(value, "×", "x"), "x"); ok {
		w, validW := videoPixels(strings.TrimSpace(width))
		h, validH := videoPixels(strings.TrimSpace(height))
		if !validW || !validH {
			return "", false
		}
		return strconv.Itoa(min(w, h)) + "p", true
	}
	pixels := strings.TrimSuffix(value, "p")
	if _, ok := videoPixels(pixels); ok {
		return pixels + "p", true
	}
	return "", false
}

func lookupNativeVideoBillingResolution(resolution string) (string, bool) {
	if strings.ContainsAny(resolution, "xX×") {
		return "", false
	}
	normalized, ok := LookupVideoBillingResolution(resolution)
	if ok && slices.Contains(nativeVideoBillingResolutions, normalized) {
		return normalized, true
	}
	return "", false
}

func customVideoResolution(resolution string) bool {
	return resolution != "" && !slices.Contains(videoQuoteResolutions, resolution)
}

type videoPricingCandidate struct {
	model          string
	group, channel *ChannelModelPricing
}

// Keep the historical order and append only explicitly configured custom
// resolutions. Never mutate the shared catalog or mix unrelated models.
func videoPricingResolutions(g *Group, candidates ...videoPricingCandidate) []string {
	extra := make(map[string]struct{})
	add := func(raw string) {
		if r, ok := LookupVideoBillingResolution(raw); ok && customVideoResolution(r) {
			extra[r] = struct{}{}
		}
	}
	for _, candidate := range candidates {
		for _, card := range []*ChannelModelPricing{candidate.group, candidate.channel} {
			if card == nil {
				continue
			}
			for _, iv := range card.Intervals {
				add(iv.TierLabel)
			}
			for _, tier := range card.VideoRequestPriceTiers {
				add(tier.Resolution)
			}
		}
		if g != nil {
			for r := range g.VideoModelPrices[videoPriceFamily(candidate.model)] {
				add(r)
			}
		}
	}
	all := slices.Clone(videoQuoteResolutions)
	for r := range extra {
		all = append(all, r)
	}
	slices.Sort(all[len(videoQuoteResolutions):])
	return all
}

// NormalizeVideoBillingResolutionOrDefault preserves legacy native billing:
// missing and unknown native resolutions use the original 480p fallback.
func NormalizeVideoBillingResolutionOrDefault(resolution string) string {
	if normalized, ok := lookupNativeVideoBillingResolution(resolution); ok {
		return normalized
	}
	return VideoBillingResolution480P
}
