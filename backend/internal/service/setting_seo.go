package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/net/idna"
)

const SettingKeySEO = "seo_settings"

// SEOSettings stores overrides. Empty strings inherit the public site settings.
type SEOSettings struct {
	IndexEnabled    bool   `json:"index_enabled"`
	HomeTitle       string `json:"home_title"`
	HomeDescription string `json:"home_description"`
	CanonicalOrigin string `json:"canonical_origin"`
	SocialImageURL  string `json:"social_image_url"`
}

func normalizeSEOSettings(settings SEOSettings) (SEOSettings, error) {
	settings.HomeTitle = strings.TrimSpace(settings.HomeTitle)
	settings.HomeDescription = strings.TrimSpace(settings.HomeDescription)
	if len([]rune(settings.HomeTitle)) > 200 || len([]rune(settings.HomeDescription)) > 1000 {
		return SEOSettings{}, fmt.Errorf("SEO title or description exceeds the allowed length")
	}
	origin, err := normalizeSEOURL(settings.CanonicalOrigin, true)
	if err != nil {
		return SEOSettings{}, fmt.Errorf("invalid canonical_origin: %w", err)
	}
	image, err := normalizeSEOURL(settings.SocialImageURL, false)
	if err != nil {
		return SEOSettings{}, fmt.Errorf("invalid social_image_url: %w", err)
	}
	settings.CanonicalOrigin = origin
	settings.SocialImageURL = image
	return settings, nil
}

func normalizeSEOURL(raw string, origin bool) (string, error) {
	invalidChars := func(value string) bool {
		return strings.ContainsRune(value, '\\') || strings.ContainsFunc(value, unicode.IsControl)
	}
	if invalidChars(raw) || len(raw) > 4096 {
		return "", fmt.Errorf("invalid URL characters or length")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || invalidChars(decoded) || strings.ContainsAny(raw, "#") {
		return "", fmt.Errorf("invalid URL characters")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Opaque != "" {
		return "", fmt.Errorf("invalid URL")
	}
	if !origin && strings.HasPrefix(raw, "/") && !strings.HasPrefix(decoded, "//") && parsed.Host == "" && parsed.Scheme == "" {
		return parsed.String(), nil
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return "", fmt.Errorf("must use an absolute HTTP(S) URL or a permitted root-relative image path")
	}
	parsed.Host, err = normalizeSEOHost(parsed)
	if err != nil {
		return "", err
	}
	if origin {
		if (parsed.EscapedPath() != "" && parsed.EscapedPath() != "/") || parsed.ForceQuery || parsed.RawQuery != "" {
			return "", fmt.Errorf("must be a root origin without path or query")
		}
		parsed.Path = ""
	}
	return parsed.String(), nil
}

func normalizeSEOHost(parsed *url.URL) (string, error) {
	host := parsed.Hostname()
	bracketed := strings.HasPrefix(parsed.Host, "[")
	if strings.ContainsRune(host, '%') || strings.HasSuffix(parsed.Host, ":") {
		return "", fmt.Errorf("invalid URL host")
	}
	if address, err := netip.ParseAddr(host); err == nil {
		if address.Is6() != bracketed {
			return "", fmt.Errorf("invalid URL IP host")
		}
		host = address.String()
		if address.Is6() {
			host = "[" + host + "]"
		}
	} else {
		if bracketed {
			return "", fmt.Errorf("invalid URL IP host")
		}
		host, err = idna.Lookup.ToASCII(host)
		if err != nil {
			return "", fmt.Errorf("invalid URL DNS host")
		}
		host = strings.ToLower(host)
		dnsName := strings.TrimSuffix(host, ".")
		labels := strings.Split(dnsName, ".")
		if len(dnsName) > 253 {
			return "", fmt.Errorf("URL DNS host exceeds maximum length")
		}
		for _, label := range labels {
			if len(label) == 0 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
				return "", fmt.Errorf("invalid URL DNS label")
			}
		}
		// Reject nonstandard numeric IPv4 forms (including abbreviated, octal,
		// hexadecimal and out-of-range forms) rather than emitting a different
		// host than browsers would interpret from the same URL.
		last := labels[len(labels)-1]
		if strings.Trim(last, "0123456789") == "" || (strings.HasPrefix(last, "0x") && strings.Trim(last[2:], "0123456789abcdef") == "") {
			return "", fmt.Errorf("invalid numeric URL host")
		}
	}
	if port := parsed.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return "", fmt.Errorf("invalid URL port")
		}
		if (parsed.Scheme != "http" || number != 80) && (parsed.Scheme != "https" || number != 443) {
			host += ":" + strconv.Itoa(number)
		}
	}
	return host, nil
}

func parseSEOSettings(values map[string]string) SEOSettings {
	raw, found := values[SettingKeySEO]
	if !found {
		return SEOSettings{IndexEnabled: true}
	}
	var settings struct {
		SEOSettings
		IndexEnabled *bool `json:"index_enabled"`
	}
	if err := json.Unmarshal([]byte(raw), &settings); err == nil && settings.IndexEnabled != nil {
		settings.SEOSettings.IndexEnabled = *settings.IndexEnabled
		if normalized, err := normalizeSEOSettings(settings.SEOSettings); err == nil {
			return normalized
		}
	}
	// Malformed stored configuration disables indexing until corrected.
	return SEOSettings{}
}

func (s *SettingService) GetSEOSettings(ctx context.Context) (SEOSettings, error) {
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeySEO})
	if err != nil {
		return SEOSettings{}, fmt.Errorf("get SEO settings: %w", err)
	}
	return parseSEOSettings(values), nil
}

func (s *SettingService) SetSEOSettings(ctx context.Context, settings SEOSettings) (SEOSettings, error) {
	normalized, err := normalizeSEOSettings(settings)
	if err != nil {
		return SEOSettings{}, infraerrors.BadRequest("INVALID_SEO_SETTINGS", err.Error())
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return SEOSettings{}, err
	}
	if err := s.settingRepo.Set(ctx, SettingKeySEO, string(data)); err != nil {
		return SEOSettings{}, fmt.Errorf("save SEO settings: %w", err)
	}
	if s.onUpdate != nil {
		s.onUpdate()
	}
	return normalized, nil
}

func (s *SettingService) publicSEOSettings(values map[string]string) SEOSettings {
	settings := parseSEOSettings(values)
	if settings.HomeTitle == "" {
		settings.HomeTitle = s.getStringOrDefault(values, SettingKeySiteName, "Sub2API")
	}
	if settings.HomeDescription == "" {
		settings.HomeDescription = s.getStringOrDefault(values, SettingKeySiteSubtitle, "Subscription to API Conversion Platform")
	}
	if settings.CanonicalOrigin == "" {
		frontendURL := values[SettingKeyFrontendURL]
		if strings.TrimSpace(frontendURL) == "" && s.cfg != nil {
			frontendURL = s.cfg.Server.FrontendURL
		}
		settings.CanonicalOrigin, _ = normalizeSEOURL(frontendURL, true)
	}
	if settings.SocialImageURL == "" {
		settings.SocialImageURL, _ = normalizeSEOURL(values[SettingKeySiteLogo], false)
	}
	if strings.HasPrefix(settings.SocialImageURL, "/") {
		if settings.CanonicalOrigin == "" {
			settings.SocialImageURL = ""
		} else {
			settings.SocialImageURL = settings.CanonicalOrigin + settings.SocialImageURL
		}
	}
	return settings
}
