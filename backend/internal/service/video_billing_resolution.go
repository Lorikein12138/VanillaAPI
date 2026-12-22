package service

import (
	"slices"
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

// Compatible upstreams offer these additional model-specific pricing tiers.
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

// LookupVideoBillingResolution 归一化分辨率并报告是否为已知档位。
// 配置解析路径必须用它而不是 OrDefault：把无法识别的档位（如拼错的
// "1080i"）静默折算成 480p，会让管理员配的高分辨率单价被挂到低分辨率档上。
func LookupVideoBillingResolution(resolution string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "360", "360p":
		return VideoBillingResolution360P, true
	case "480", "480p", "sd":
		return VideoBillingResolution480P, true
	case "608", "608p":
		return VideoBillingResolution608P, true
	case "720", "720p", "hd":
		return VideoBillingResolution720P, true
	case "768", "768p":
		return VideoBillingResolution768P, true
	case "896", "896p":
		return VideoBillingResolution896P, true
	case "960", "960p":
		return VideoBillingResolution960P, true
	case "1080", "1080p", "full_hd", "full-hd", "fhd":
		return VideoBillingResolution1080P, true
	case "1088", "1088p":
		return VideoBillingResolution1088P, true
	case "1280", "1280p":
		return VideoBillingResolution1280P, true
	case "1440", "1440p", "qhd":
		return VideoBillingResolution1440P, true
	case "2k":
		return VideoBillingResolution2K, true
	case "2160", "2160p", "4k", "uhd":
		return VideoBillingResolution2160P, true
	default:
		return "", false
	}
}

func lookupNativeVideoBillingResolution(resolution string) (string, bool) {
	normalized, ok := LookupVideoBillingResolution(resolution)
	if ok && slices.Contains(nativeVideoBillingResolutions, normalized) {
		return normalized, true
	}
	return "", false
}

// NormalizeVideoBillingResolutionOrDefault preserves legacy native billing:
// missing and unknown native resolutions use the original 480p fallback.
func NormalizeVideoBillingResolutionOrDefault(resolution string) string {
	if normalized, ok := lookupNativeVideoBillingResolution(resolution); ok {
		return normalized
	}
	return VideoBillingResolution480P
}
