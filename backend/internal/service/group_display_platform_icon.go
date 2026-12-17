package service

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"unicode"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	_ "golang.org/x/image/webp"
)

// DisplayPlatformIconKey matches the UI's locale-independent toLowerCase,
// including context-sensitive final sigma and the expansion of dotted I.
// Use it on normalized categories for both writes and reference checks.
func DisplayPlatformIconKey(category string) string {
	if !strings.HasPrefix(category, "custom:") {
		return ""
	}
	if !strings.ContainsAny(category, "İΣ") {
		return strings.ToLower(category)
	}
	// Unicode SpecialCasing for default (non-locale-specific) lowercase.
	// Inspect the original key, including its prefix, just as JavaScript does.
	runes := []rune(category)
	key := make([]rune, 0, len(runes))
	for i, r := range runes {
		switch r {
		case 'İ':
			key = append(key, 'i', '\u0307')
		case 'Σ':
			if adjacentDisplayPlatformRuneIsCased(runes, i, -1) && !adjacentDisplayPlatformRuneIsCased(runes, i, 1) {
				key = append(key, 'ς')
			} else {
				key = append(key, 'σ')
			}
		default:
			key = append(key, unicode.ToLower(r))
		}
	}
	return string(key)
}

// Final_Sigma skips Case_Ignorable characters in both directions. In addition
// to the five general categories, Unicode includes MidLetter, MidNumLet and
// Single_Quote punctuation from Word_Break.
func adjacentDisplayPlatformRuneIsCased(key []rune, index, step int) bool {
	const punctuation = "'\u002E\u003A\u00B7\u0387\u055F\u05F4\u2018\u2019\u2024\u2027\uFE13\uFE52\uFE55\uFF07\uFF0E\uFF1A"
	for i := index + step; i >= 0 && i < len(key); i += step {
		r := key[i]
		if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) || strings.ContainsRune(punctuation, r) {
			continue
		}
		return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Other_Lowercase, unicode.Other_Uppercase)
	}
	return false
}

func validateDisplayPlatformIcon(category string, icon *string) error {
	if icon == nil || *icon == "" {
		return nil
	}
	if DisplayPlatformIconKey(category) == "" {
		return infraerrors.BadRequest("INVALID_GROUP_DISPLAY_PLATFORM_ICON", "only custom display platforms support icons")
	}
	const maxSize = 64 * 1024
	invalid := infraerrors.BadRequest("INVALID_GROUP_DISPLAY_PLATFORM_ICON", "expected a square 32–256 pixel PNG, JPEG or WebP data URL up to 64 KiB")
	header, payload, ok := strings.Cut(*icon, ",")
	if !ok || len(payload) > base64.StdEncoding.EncodedLen(maxSize) || strings.ContainsAny(payload, "\r\n") {
		return invalid
	}
	switch header {
	case "data:image/png;base64", "data:image/jpeg;base64", "data:image/webp;base64":
	default:
		return invalid
	}
	data, err := base64.StdEncoding.Strict().DecodeString(payload)
	if err != nil || len(data) > maxSize {
		return invalid
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || header != "data:image/"+format+";base64" || cfg.Width != cfg.Height || cfg.Width < 32 || cfg.Width > 256 {
		return invalid
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || decoded.Bounds().Dx() != cfg.Width || decoded.Bounds().Dy() != cfg.Height {
		return invalid
	}
	return nil
}
