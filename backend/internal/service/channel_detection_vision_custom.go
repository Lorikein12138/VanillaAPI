package service

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

const (
	detectionVisionOpenAI    = "openai"
	detectionVisionGemini    = "gemini"
	detectionVisionAnthropic = "anthropic"
)

var (
	errDetectionVisionURL         = infraerrors.BadRequest("CHANNEL_DETECTION_VISION_INVALID_URL", "Enter a public HTTPS URL for the selected visual review protocol")
	errDetectionVisionKey         = infraerrors.BadRequest("CHANNEL_DETECTION_VISION_KEY_REQUIRED", "Enter the API key for this visual review URL and protocol")
	errDetectionVisionIsolation   = infraerrors.BadRequest("CHANNEL_DETECTION_VISION_NOT_INDEPENDENT", "The visual review service must use a different host and credential from the channels under test")
	errDetectionVisionEncryption  = infraerrors.ServiceUnavailable("CHANNEL_DETECTION_VISION_ENCRYPTION_UNAVAILABLE", "Visual review credential encryption is unavailable")
	detectionVisionGeminiEndpoint = regexp.MustCompile(`/(v1beta|v1)/models/([^/]+):generateContent$`)
)

// ChannelDetectionVisionInput keeps a submitted secret outside the response and
// persisted configuration types.
type ChannelDetectionVisionInput struct {
	ChannelDetectionVisionConfig
	APIKey string `json:"api_key,omitempty"`
}

func normalizeDetectionVision(selection ChannelDetectionVisionConfig, apiKey string) (ChannelDetectionVisionConfig, string) {
	selection.BaseURL = strings.TrimSpace(selection.BaseURL)
	selection.Model = strings.TrimSpace(selection.Model)
	selection.Protocol = strings.ToLower(strings.TrimSpace(selection.Protocol))
	selection.HasAPIKey = false
	return selection, strings.TrimSpace(apiKey)
}

func detectionVisionSecretMatches(first, second string) bool {
	return first != "" && second != "" && subtle.ConstantTimeCompare([]byte(first), []byte(second)) == 1
}

func (r channelDetectionVisionReviewer) prepareConfig(ctx context.Context, selection ChannelDetectionVisionConfig, apiKey string, current channelDetectionConfigRecord, groups []ChannelDetectionSelection, revalidate bool) (ChannelDetectionVisionConfig, string, error) {
	selection, apiKey = normalizeDetectionVision(selection, apiKey)
	if !selection.configured() {
		if apiKey != "" {
			return selection, "", errDetectionVisionConfig
		}
		return selection, "", nil
	}
	if selection.AccountID != 0 {
		if selection != *current.VisionReviewer || apiKey != "" || current.VisionKeyCiphertext != "" {
			return selection, "", errDetectionVisionConfig
		}
		if revalidate {
			_, err := r.target(ctx, selection, groups)
			return selection, "", err
		}
		return selection, "", nil
	}
	if selection == *current.VisionReviewer && apiKey == "" && !revalidate {
		return selection, current.VisionKeyCiphertext, nil
	}
	selection, target, err := r.customTarget(ctx, selection, apiKey, current, groups)
	if err != nil {
		return selection, "", err
	}
	if err := validateDetectionVisionPublicDestination(ctx, selection.BaseURL); err != nil {
		return selection, "", err
	}
	if apiKey == "" {
		return selection, current.VisionKeyCiphertext, nil
	}
	if current.VisionKeyCiphertext != "" && selection.BaseURL == current.VisionReviewer.BaseURL &&
		selection.Protocol == current.VisionReviewer.Protocol {
		previous, err := r.encryptor.Decrypt(current.VisionKeyCiphertext)
		if err == nil && detectionVisionSecretMatches(previous, target.apiKey) {
			return selection, current.VisionKeyCiphertext, nil
		}
	}
	ciphertext, err := r.encryptor.Encrypt(target.apiKey)
	if err != nil || ciphertext == "" {
		return selection, "", errDetectionVisionEncryption
	}
	return selection, ciphertext, nil
}

func (r channelDetectionVisionReviewer) customTarget(ctx context.Context, selection ChannelDetectionVisionConfig, apiKey string, current channelDetectionConfigRecord, groups []ChannelDetectionSelection) (ChannelDetectionVisionConfig, detectionVisionTarget, error) {
	selection, apiKey = normalizeDetectionVision(selection, apiKey)
	selection, target, err := detectionVisionEndpoint(r.cfg, selection)
	if err != nil {
		return selection, target, err
	}
	if r.encryptor == nil {
		return selection, target, errDetectionVisionEncryption
	}
	if apiKey == "" {
		if current.VisionReviewer == nil || current.VisionKeyCiphertext == "" ||
			selection.BaseURL != current.VisionReviewer.BaseURL || selection.Protocol != current.VisionReviewer.Protocol {
			return selection, target, errDetectionVisionKey
		}
		apiKey, err = r.encryptor.Decrypt(current.VisionKeyCiphertext)
		if err != nil {
			return selection, target, errDetectionVisionEncryption
		}
	}
	if !validDetectionVisionKey(apiKey) {
		return selection, target, errDetectionVisionKey
	}
	// These fields are returned to the admin settings page and the endpoint
	// may appear in transport errors. Reject keys copied into either field.
	if strings.Contains(selection.Model, apiKey) {
		return selection, target, errDetectionVisionConfig
	}
	endpoint, err := url.Parse(target.url)
	if err != nil || strings.Contains(target.url, apiKey) || strings.Contains(endpoint.Path, apiKey) ||
		strings.Contains(endpoint.Host, apiKey) {
		return selection, target, errDetectionVisionURL
	}
	target.apiKey = apiKey
	if err := r.checkIsolation(ctx, target, nil, groups); err != nil {
		return selection, detectionVisionTarget{}, err
	}
	return selection, target, nil
}

func validDetectionVisionKey(key string) bool {
	return key != "" && len(key) <= 4096 && !strings.ContainsFunc(key, func(value rune) bool {
		return value <= ' ' || value >= 127
	})
}

func (r channelDetectionVisionReviewer) storedTarget(ctx context.Context, selection ChannelDetectionVisionConfig, ciphertext string, groups []ChannelDetectionSelection) (detectionVisionTarget, error) {
	current := channelDetectionConfigRecord{
		ChannelDetectionConfig: ChannelDetectionConfig{VisionReviewer: &selection},
		VisionKeyCiphertext:    ciphertext,
	}
	_, target, err := r.customTarget(ctx, selection, "", current, groups)
	return target, err
}

func detectionVisionEndpoint(cfg *config.Config, selection ChannelDetectionVisionConfig) (ChannelDetectionVisionConfig, detectionVisionTarget, error) {
	var target detectionVisionTarget
	if selection.AccountID != 0 || !validDetectionVisionModel(selection.Model) {
		return selection, target, errDetectionVisionConfig
	}
	if selection.Protocol == "" {
		selection.Protocol = detectionVisionOpenAI
	}
	target.protocol, target.model, target.concurrency = selection.Protocol, selection.Model, 1
	if len(selection.BaseURL) > 2048 || strings.ContainsAny(selection.BaseURL, "?#\\") {
		return selection, target, errDetectionVisionURL
	}
	parsed, err := url.Parse(selection.BaseURL)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.RawPath != "" ||
		strings.Contains(parsed.Path, "//") || slices.Contains(strings.Split(parsed.Path, "/"), ".") ||
		slices.Contains(strings.Split(parsed.Path, "/"), "..") {
		return selection, target, errDetectionVisionURL
	}
	host := normalizedDetectionVisionHost(parsed.Hostname())
	if host == "" || isBlockedHostname(host) || urlvalidator.IsBlockedHost(host) {
		return selection, target, errDetectionVisionURL
	}
	if ip := net.ParseIP(host); ip != nil && (isPrivateIP(ip) || !ip.IsGlobalUnicast()) {
		return selection, target, errDetectionVisionURL
	}
	port := parsed.Port()
	parsed.Host = host
	if strings.Contains(host, ":") {
		parsed.Host = "[" + host + "]"
	}
	if port != "" && port != "443" {
		parsed.Host = net.JoinHostPort(host, port)
	}
	options := urlvalidator.ValidationOptions{}
	if cfg != nil && cfg.Security.URLAllowlist.Enabled {
		options.AllowedHosts = cfg.Security.URLAllowlist.UpstreamHosts
		options.RequireAllowlist = true
	}
	selection.BaseURL, err = urlvalidator.ValidateHTTPSURL(parsed.String(), options)
	if err != nil {
		return selection, target, errDetectionVisionURL
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	switch selection.Protocol {
	case detectionVisionOpenAI, detectionVisionAnthropic:
		endpoint := "/chat/completions"
		otherEndpoint := "/messages"
		if selection.Protocol == detectionVisionAnthropic {
			endpoint, otherEndpoint = otherEndpoint, endpoint
		}
		if strings.HasSuffix(parsed.Path, otherEndpoint) || detectionVisionGeminiEndpoint.MatchString(parsed.Path) {
			return selection, target, errDetectionVisionURL
		}
		if strings.HasSuffix(parsed.Path, endpoint) {
			target.url = parsed.String()
			parsed.Path = strings.TrimSuffix(parsed.Path, endpoint)
			if !openAIBaseURLHasVersionSuffix(parsed.String()) {
				return selection, target, nil
			}
		}
		if !openAIBaseURLHasVersionSuffix(parsed.String()) {
			parsed.Path += "/v1"
		}
		selection.BaseURL = parsed.String()
		parsed.Path += endpoint
		target.url = parsed.String()
	case detectionVisionGemini:
		if strings.HasSuffix(parsed.Path, "/chat/completions") || strings.HasSuffix(parsed.Path, "/messages") {
			return selection, target, errDetectionVisionURL
		}
		if match := detectionVisionGeminiEndpoint.FindStringSubmatchIndex(parsed.Path); match != nil {
			if parsed.Path[match[4]:match[5]] != selection.Model {
				return selection, target, errDetectionVisionURL
			}
			parsed.Path = parsed.Path[:match[3]]
		}
		version := "/v1beta"
		if strings.HasSuffix(parsed.Path, "/v1beta") {
			parsed.Path = strings.TrimSuffix(parsed.Path, "/v1beta")
		} else if strings.HasSuffix(parsed.Path, "/v1") {
			version = "/v1"
			parsed.Path = strings.TrimSuffix(parsed.Path, "/v1")
		}
		target.url, err = buildGeminiAIStudioModelActionURL(parsed.String(), selection.Model, "generateContent", false)
		if err != nil {
			return selection, target, errDetectionVisionURL
		}
		if version == "/v1" {
			target.url = parsed.String() + "/v1/models/" + selection.Model + ":generateContent"
		}
		parsed.Path += version
		selection.BaseURL = parsed.String()
	default:
		return selection, target, errDetectionVisionConfig
	}
	return selection, target, nil
}

// ChannelDetectionVisionBudget reserves capacity shared by self-tests and scheduled reviews.
type ChannelDetectionVisionBudget interface {
	Acquire(ctx context.Context, leaseDuration time.Duration) (release func(), err error)
}

// ErrDetectionVisionBusy indicates that the shared send or concurrency budget is exhausted.
var ErrDetectionVisionBusy = errors.New("visual review budget exhausted")

func (r channelDetectionVisionReviewer) runCustom(ctx context.Context, target detectionVisionTarget, groups []ChannelDetectionSelection, image []byte, prompt string, current func(context.Context) bool) (string, channelDetectionVisionFailure) {
	if r.customBudget == nil || r.upstream == nil {
		return "", detectionVisionAccount
	}
	release, err := r.customBudget.Acquire(ctx, detectionVisionTimeoutLimit+5*time.Second)
	if err != nil || release == nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", detectionVisionTimeout
		}
		if errors.Is(err, ErrDetectionVisionBusy) {
			return "", detectionVisionBusy
		}
		return "", detectionVisionAccount
	}
	defer release()
	if err := r.checkIsolation(ctx, target, nil, groups); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", detectionVisionTimeout
		}
		return "", detectionVisionAccount
	}
	if !current(ctx) {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", detectionVisionTimeout
		}
		return "", detectionVisionInterrupted
	}
	answer, err := r.requestText(ctx, target, image, prompt)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "", detectionVisionTimeout
	case errors.Is(err, errDetectionVisionResponse):
		return "", detectionVisionResponse
	case err != nil:
		return "", detectionVisionRequest
	case !current(ctx):
		return "", detectionVisionInterrupted
	default:
		return answer, ""
	}
}

func validateDetectionVisionPublicDestination(ctx context.Context, baseURL string) error {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return errDetectionVisionURL
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	blocked, err := isPrivateOrLoopbackHost(ctx, parsed.Hostname())
	if err != nil || blocked {
		return errDetectionVisionURL
	}
	return nil
}
