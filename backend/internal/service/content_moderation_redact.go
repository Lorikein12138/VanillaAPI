package service

import (
	"regexp"
	"strings"
)

const contentModerationRedactedPlaceholder = "[已脱敏]"

var (
	// Audit excerpts can contain credentials in arbitrary URL components,
	// including short path signatures and encoded query names.
	contentModerationURLSpanPattern = regexp.MustCompile(`(?i)https?:(?:/|\\/|\\u002f){2}[^\s"'<>，。；、]+`)

	// Key/value credentials in plain text or JSON ("token": "xxx", api_key=xxx, password: xxx).
	contentModerationKeyValueSecretPattern = regexp.MustCompile(
		`(?i)\b((?:api[_-]?key|x-api-key|apikey|access[_-]?token|refresh[_-]?token|id[_-]?token|session[_-]?token|security[_-]?token|fallback[_-]?credit[_-]?token|token|session|cookie|set[_-]?cookie|authorization|bearer|password|passwd|pwd|secret|client[_-]?secret|private[_-]?key)\b["']?\s*[:=]\s*["']?)([^"'\s,;&}\]\n\r，。；、]{6,})`,
	)

	contentModerationBearerPattern = regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._~+/=-]{12,}`)

	// Inline credential patterns in free text.
	contentModerationInlineSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`),
		regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{12,}\b`),
		regexp.MustCompile(`\bsk-proj-[A-Za-z0-9_-]{12,}\b`),
		regexp.MustCompile(`\bxai-[A-Za-z0-9_-]{12,}\b`),
		regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{30,}\b`),
		regexp.MustCompile(`\bAQ\.Ab[A-Za-z0-9_-]{30,}\b`),
		regexp.MustCompile(`\btk_ref_[A-Za-z0-9_-]{8,}\b`),
		regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
		regexp.MustCompile(`(?i)\b(?:sk|sess|rk|pk|ak|api|key|token|secret)[_-][A-Za-z0-9._~+=-]{12,}\b`),
		regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`),
		regexp.MustCompile(`\b[A-Za-z0-9_-]{48,}\b`),
		regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`),
	}

	// Slash-containing base64 blobs outside URLs.
	contentModerationBase64Pattern = regexp.MustCompile(`\b[A-Za-z0-9+/]{48,}={0,2}\b`)
)

func redactContentModerationSecrets(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	locs := contentModerationURLSpanPattern.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return redactContentModerationNonURLSegment(text)
	}
	var b strings.Builder
	b.Grow(len(text))
	last := 0
	for _, loc := range locs {
		if loc[0] > last {
			_, _ = b.WriteString(redactContentModerationNonURLSegment(text[last:loc[0]]))
		}
		_, _ = b.WriteString(contentModerationRedactedPlaceholder)
		last = loc[1]
	}
	if last < len(text) {
		_, _ = b.WriteString(redactContentModerationNonURLSegment(text[last:]))
	}
	return b.String()
}

func redactContentModerationNonURLSegment(segment string) string {
	if segment == "" {
		return ""
	}
	out := contentModerationKeyValueSecretPattern.ReplaceAllStringFunc(segment, func(match string) string {
		sub := contentModerationKeyValueSecretPattern.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		val := sub[2]
		if strings.HasPrefix(val, contentModerationRedactedPlaceholder) {
			return match
		}
		lowerVal := strings.ToLower(val)
		if lowerVal == "null" || lowerVal == "true" || lowerVal == "false" || lowerVal == "undefined" {
			return match
		}
		return sub[1] + contentModerationRedactedPlaceholder
	})
	out = contentModerationBearerPattern.ReplaceAllString(out, `${1}`+contentModerationRedactedPlaceholder)
	for _, pattern := range contentModerationInlineSecretPatterns {
		out = pattern.ReplaceAllString(out, contentModerationRedactedPlaceholder)
	}
	out = contentModerationBase64Pattern.ReplaceAllStringFunc(out, func(match string) string {
		if looksLikePlainSlashFilePath(match) {
			return match
		}
		return contentModerationRedactedPlaceholder
	})
	return out
}

// looksLikePlainSlashFilePath avoids wiping multi-segment relative file paths
// such as "backend/internal/service/openai/gateway/responses/handler" while
// still redacting high-entropy base64 secrets containing '/'.
func looksLikePlainSlashFilePath(s string) bool {
	if strings.Contains(s, "+") || strings.HasSuffix(s, "=") {
		return false
	}
	if strings.Count(s, "/") < 3 {
		return false
	}
	totalDigits := 0
	hasUpper := false
	hasLower := false
	for _, seg := range strings.Split(s, "/") {
		if len(seg) == 0 || len(seg) > 24 {
			return false
		}
		first := seg[0]
		if (first < 'a' || first > 'z') && (first < 'A' || first > 'Z') {
			return false
		}
		segUpper, segLower, segDigit := false, false, false
		for i := 0; i < len(seg); i++ {
			ch := seg[i]
			switch {
			case ch >= 'A' && ch <= 'Z':
				hasUpper = true
				segUpper = true
			case ch >= 'a' && ch <= 'z':
				hasLower = true
				segLower = true
			case ch >= '0' && ch <= '9':
				totalDigits++
				segDigit = true
			}
		}
		if segUpper && segLower && segDigit {
			return false
		}
	}
	if totalDigits >= 4 && hasUpper && hasLower {
		return false
	}
	return true
}
