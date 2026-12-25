package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	detectionVisionTimeoutLimit  = time.Minute
	detectionVisionResponseLimit = 64 << 10
)

var (
	errDetectionVisionConfig    = infraerrors.BadRequest("CHANNEL_DETECTION_INVALID_VISION_REVIEWER", "Enter a valid visual review URL, protocol, and model")
	errDetectionVisionTransient = errors.New("temporary visual review failure")
	errDetectionVisionRequest   = errors.New("visual review request failed")
	errDetectionVisionResponse  = errors.New("invalid visual review response")
)

type ChannelDetectionVisionConfig struct {
	AccountID int64  `json:"account_id,omitempty"`
	BaseURL   string `json:"base_url,omitempty"`
	Protocol  string `json:"protocol,omitempty"`
	Model     string `json:"model"`
	HasAPIKey bool   `json:"has_api_key,omitempty"`
}

func (c ChannelDetectionVisionConfig) configured() bool {
	return c.AccountID != 0 || c.BaseURL != "" || c.Protocol != "" || c.Model != ""
}

func validDetectionVisionModel(model string) bool {
	return concreteDetectionModel(model) && len(model) <= 256 &&
		!strings.ContainsFunc(model, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

type channelDetectionVisionAccounts interface {
	GetByID(context.Context, int64) (*Account, error)
	ListByGroup(context.Context, int64) ([]Account, error)
}

type channelDetectionVisionUpstream interface {
	Do(*http.Request, string, int64, int) (*http.Response, error)
}

type channelDetectionVisionSlots interface {
	AcquireAccountSlot(context.Context, int64, int) (*AcquireResult, error)
}

type channelDetectionVisionReviewer struct {
	accounts     channelDetectionVisionAccounts
	upstream     channelDetectionVisionUpstream
	slots        channelDetectionVisionSlots
	rateLimits   *RateLimitService
	cfg          *config.Config
	encryptor    SecretEncryptor
	customBudget ChannelDetectionVisionBudget
}

type detectionVisionTarget struct {
	url, apiKey, model, proxy string
	protocol                  string
	accountID                 int64
	concurrency               int
	fingerprint               [sha256.Size]byte
}

func (r channelDetectionVisionReviewer) target(ctx context.Context, selection ChannelDetectionVisionConfig, groups []ChannelDetectionSelection) (detectionVisionTarget, error) {
	var target detectionVisionTarget
	if r.accounts == nil || r.upstream == nil || !validDetectionVisionModel(selection.Model) || selection.AccountID <= 0 {
		return target, errDetectionVisionConfig
	}
	account, err := r.accounts.GetByID(ctx, selection.AccountID)
	if err != nil || account == nil || !account.IsOpenAIApiKey() || !account.IsSchedulableForModelWithContext(ctx, selection.Model) || account.IsShadow() ||
		account.IsOpenAIPersonalAccessToken() || !account.IsModelSupported(selection.Model) ||
		!account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions) ||
		account.HasAnyQuotaLimit() || account.GetBaseRPM() > 0 || account.GetWindowCostLimit() > 0 || account.GetMaxSessions() > 0 ||
		(account.ProxyID != nil && account.Proxy == nil) {
		return target, errDetectionVisionConfig
	}
	token := strings.TrimSpace(account.GetOpenAIProtocolAPIKey())
	if token == "" {
		return target, errDetectionVisionConfig
	}
	base, err := validateOpenAIOutboundURL(r.cfg, account.GetOpenAIBaseURL())
	if err != nil {
		return target, errDetectionVisionConfig
	}
	model := account.GetMappedModel(selection.Model)
	if !validDetectionVisionModel(model) {
		return target, errDetectionVisionConfig
	}
	fingerprint, err := detectionAccountRouteFingerprint(account)
	if err != nil {
		return target, errDetectionVisionConfig
	}
	target = detectionVisionTarget{
		url: buildOpenAIChatCompletionsURL(base), apiKey: token, model: model, proxy: resolveAccountProxyURL(account),
		accountID: account.ID, concurrency: max(1, account.Concurrency), fingerprint: fingerprint,
	}
	if err := r.checkIsolation(ctx, target, account.GroupIDs, groups); err != nil {
		return detectionVisionTarget{}, errDetectionVisionConfig
	}
	return target, nil
}

func (r channelDetectionVisionReviewer) request(ctx context.Context, target detectionVisionTarget, pngBytes []byte, subject ...string) (detectionVisionScore, error) {
	prompt, score := detectionVisionScorer(subject)
	answer, err := r.requestText(ctx, target, pngBytes, prompt)
	if err != nil {
		return detectionVisionScore{}, err
	}
	return score(ctx, target.protocol, answer)
}

const (
	detectionVisionTokenLimit     channelDetectionVisionFailure = "token_limit"
	detectionVisionInvalidVerdict channelDetectionVisionFailure = "invalid_verdict"
)

type detectionVisionResponseError struct {
	failure channelDetectionVisionFailure
}

func (e detectionVisionResponseError) Error() string { return errDetectionVisionResponse.Error() }
func (e detectionVisionResponseError) Unwrap() error { return errDetectionVisionResponse }

func detectionVisionResponseFailure(err error) channelDetectionVisionFailure {
	if detail, ok := errors.AsType[detectionVisionResponseError](err); ok {
		return detail.failure
	}
	return detectionVisionResponse
}

func invalidDetectionVisionResponse(ctx context.Context, protocol, stage string) error {
	if protocol == "" {
		protocol = detectionVisionOpenAI
	}
	slog.WarnContext(ctx, "channel_detection.invalid_vision_response", "protocol", protocol, "stage", stage)
	if protocol == detectionVisionGemini {
		switch stage {
		case "max_tokens_no_text":
			return detectionVisionResponseError{failure: detectionVisionTokenLimit}
		case "unexpected_verdict":
			return detectionVisionResponseError{failure: detectionVisionInvalidVerdict}
		}
	}
	return errDetectionVisionResponse
}

func temporaryVisionError(err error) bool {
	var netErr net.Error
	// Windows sockets return Winsock codes instead of Go's synthetic POSIX values.
	const wsaConnectionReset = syscall.Errno(10054)
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		(runtime.GOOS == "windows" && errors.Is(err, wsaConnectionReset)) ||
		errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout())
}

func (r channelDetectionVisionReviewer) requestText(ctx context.Context, target detectionVisionTarget, pngBytes []byte, prompt string) (string, error) {
	if len(pngBytes) == 0 || len(pngBytes) > detectionReviewImageMaxBytes {
		return "", errDetectionVisionRequest
	}
	payload := detectionVisionPayload(target, pngBytes, prompt)
	data, err := json.Marshal(payload)
	if err != nil {
		return "", errDetectionVisionRequest
	}
	if target.accountID == 0 && target.protocol != "" {
		ctx = WithHTTPUpstreamProfile(WithHTTPUpstreamPublicHostsOnly(ctx), HTTPUpstreamProfilePublicDirect)
	}
	request, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), http.MethodPost, target.url, bytes.NewReader(data))
	if err != nil {
		return "", errDetectionVisionRequest
	}
	// A fresh, non-replayable request keeps the image out of any transport
	// retry and uses only the dedicated account's authentication header.
	request.GetBody = nil
	request.Close = true
	switch target.protocol {
	case detectionVisionGemini:
		request.Header.Set("x-goog-api-key", target.apiKey)
	case detectionVisionAnthropic:
		request.Header.Set("x-api-key", target.apiKey)
		request.Header.Set("anthropic-version", "2023-06-01")
	default:
		request.Header.Set("Authorization", "Bearer "+target.apiKey)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := r.upstream.Do(request, target.proxy, target.accountID, target.concurrency)
	if temporaryVisionError(err) {
		return "", errDetectionVisionTransient
	}
	if err != nil || response == nil || response.Body == nil {
		return "", errDetectionVisionRequest
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == 408 || response.StatusCode >= 500 {
		return "", errDetectionVisionTransient
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusTooManyRequests {
		return "", errDetectionVisionRequest
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, detectionVisionResponseLimit+1))
	if response.StatusCode == http.StatusTooManyRequests {
		if err == nil && len(body) <= detectionVisionResponseLimit {
			r.recordRateLimit(ctx, target, response.Header, body)
		}
		return "", errDetectionVisionTransient
	}
	if temporaryVisionError(err) {
		return "", errDetectionVisionTransient
	}
	if err != nil {
		return "", invalidDetectionVisionResponse(ctx, target.protocol, "body_read_failed")
	}
	if len(body) > detectionVisionResponseLimit {
		return "", invalidDetectionVisionResponse(ctx, target.protocol, "body_too_large")
	}
	var answer string
	switch target.protocol {
	case detectionVisionGemini:
		text, stage := detectionVisionGeminiAnswer(body, prompt)
		if stage != "" {
			return "", invalidDetectionVisionResponse(ctx, target.protocol, stage)
		}
		return text, nil
	case detectionVisionAnthropic:
		answer = detectionVisionAnthropicAnswer(body)
	default:
		answer = detectionVisionOpenAIAnswer(body)
	}
	if answer = strings.TrimSpace(answer); answer == "" {
		stage := "unexpected_envelope_or_empty"
		if !json.Valid(body) {
			stage = "invalid_json"
		}
		return "", invalidDetectionVisionResponse(ctx, target.protocol, stage)
	}
	return answer, nil
}

func detectionVisionOpenAIAnswer(body []byte) string {
	var reply struct {
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   string `json:"content"`
				Refusal   string `json:"refusal"`
				ToolCalls []any  `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &reply); err != nil || (len(reply.Error) != 0 && string(reply.Error) != "null") ||
		len(reply.Choices) != 1 || reply.Choices[0].FinishReason != "stop" ||
		reply.Choices[0].Message.Refusal != "" || len(reply.Choices[0].Message.ToolCalls) != 0 {
		return ""
	}
	return reply.Choices[0].Message.Content
}

func (r channelDetectionVisionReviewer) routeAccount(ctx context.Context, target detectionVisionTarget) *Account {
	if r.accounts == nil {
		return nil
	}
	account, err := r.accounts.GetByID(ctx, target.accountID)
	if err != nil || account == nil || !account.IsOpenAIApiKey() {
		return nil
	}
	fingerprint, err := detectionAccountRouteFingerprint(account)
	if err != nil || fingerprint != target.fingerprint {
		return nil
	}
	return account
}

type detectionVisionRateLimitRepository interface {
	SetRateLimitedIfUnchanged(context.Context, int64, time.Time, *time.Time, *time.Time, time.Time) (bool, error)
}

func (r channelDetectionVisionReviewer) recordRateLimit(ctx context.Context, target detectionVisionTarget, headers http.Header, body []byte) {
	if target.accountID == 0 || r.rateLimits == nil || isOpenAIRequestScopedCapacityShed(ExtractUpstreamErrorMessage(body), body) {
		return
	}
	repo, ok := r.accounts.(detectionVisionRateLimitRepository)
	if !ok {
		return
	}
	account := r.routeAccount(ctx, target)
	if account == nil {
		return
	}
	now := time.Now().UTC()
	var reset time.Time
	if openAIReset := calculateOpenAI429ResetTime(headers); openAIReset != nil && openAIReset.After(now) {
		reset = *openAIReset
	} else if seconds, ok := UpstreamRateLimitRetryAfterSeconds(http.StatusTooManyRequests, headers, body, maxRateLimit429CooldownSeconds); ok {
		reset = now.Add(time.Duration(seconds) * time.Second)
	} else if duration, enabled := r.rateLimits.get429FallbackCooldown(ctx, account); enabled {
		reset = now.Add(duration)
	}
	if reset.IsZero() || (account.RateLimitResetAt != nil && !reset.After(*account.RateLimitResetAt)) {
		return
	}
	// Keep this update on the account that served the request, and do not
	// overwrite a concurrent route or cooldown change.
	written, err := repo.SetRateLimitedIfUnchanged(ctx, account.ID, account.UpdatedAt, account.RateLimitedAt, account.RateLimitResetAt, reset)
	if err != nil {
		slog.Warn("channel_detection.vision_rate_limit_write_failed", "account_id", account.ID)
	} else if written {
		r.rateLimits.notifyAccountSchedulingBlocked(account, reset, "429")
	}
}

func (r channelDetectionVisionReviewer) review(ctx context.Context, selection ChannelDetectionVisionConfig, groups []ChannelDetectionSelection, svg string, current func(context.Context) bool) (channelDetectionQuality, channelDetectionVisionFailure) {
	result, failure := r.reviewConfigured(ctx, selection, "", groups, svg, current)
	if failure == detectionVisionTransient {
		failure = detectionVisionRequest
	}
	return result.final, failure
}

type detectionReviewResult struct {
	final  channelDetectionQuality
	source channelDetectionReviewSource
	score  *detectionVisionScore
}

func (r channelDetectionVisionReviewer) reviewConfigured(ctx context.Context, selection ChannelDetectionVisionConfig, keyCiphertext string, groups []ChannelDetectionSelection, svg string, current func(context.Context) bool, subject ...string) (detectionReviewResult, channelDetectionVisionFailure) {
	if !selection.configured() {
		return detectionReviewResult{}, detectionVisionNotConfigured
	}
	ctx, cancel := context.WithTimeout(ctx, detectionVisionTimeoutLimit)
	defer cancel()
	image, uniform, err := renderDetectionPNG(ctx, svg)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return detectionReviewResult{}, detectionVisionTimeout
	}
	if err != nil {
		return detectionReviewResult{}, detectionVisionRaster
	}
	if uniform {
		valid := current(ctx)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return detectionReviewResult{}, detectionVisionTimeout
		}
		if !valid || ctx.Err() != nil {
			return detectionReviewResult{}, detectionVisionInterrupted
		}
		return detectionReviewResult{final: detectionQualityObvious, source: detectionReviewStructure}, ""
	}
	score, failure := r.reviewImage(ctx, selection, keyCiphertext, groups, image, current, subject...)
	if failure != "" {
		return detectionReviewResult{}, failure
	}
	if len(subject) > 0 && subject[0] == detectionCrocodileSubject && !detectionSVGHasAnimation(svg) && score.ScoreCap > detectionVisionNormalMin-1 {
		score.ScoreCap = detectionVisionNormalMin - 1
		score.CapReason = "animation_not_declared"
		score.FinalScore = min(score.RawScore, score.ScoreCap)
	}
	return detectionReviewResult{final: score.quality(), source: detectionReviewVision, score: &score}, ""
}

func (r channelDetectionVisionReviewer) reviewImage(ctx context.Context, selection ChannelDetectionVisionConfig, keyCiphertext string, groups []ChannelDetectionSelection, image []byte, current func(context.Context) bool, subject ...string) (detectionVisionScore, channelDetectionVisionFailure) {
	if selection.BaseURL != "" {
		target, err := r.storedTarget(ctx, selection, keyCiphertext, groups)
		if err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return detectionVisionScore{}, detectionVisionTimeout
			}
			return detectionVisionScore{}, detectionVisionAccount
		}
		prompt, scoreAnswer := detectionVisionScorer(subject)
		answer, failure := r.runCustom(ctx, target, groups, image, prompt, current)
		if failure != "" {
			return detectionVisionScore{}, failure
		}
		score, err := scoreAnswer(ctx, target.protocol, answer)
		if err != nil {
			return detectionVisionScore{}, detectionVisionResponseFailure(err)
		}
		return score, ""
	}
	target, err := r.target(ctx, selection, groups)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return detectionVisionScore{}, detectionVisionTimeout
	}
	if err != nil || r.slots == nil {
		return detectionVisionScore{}, detectionVisionAccount
	}
	slot, err := r.slots.AcquireAccountSlot(ctx, target.accountID, target.concurrency)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		if slot != nil && slot.ReleaseFunc != nil {
			slot.ReleaseFunc()
		}
		return detectionVisionScore{}, detectionVisionTimeout
	}
	if err != nil || slot == nil || !slot.Acquired || slot.ReleaseFunc == nil {
		return detectionVisionScore{}, detectionVisionAccount
	}
	defer slot.ReleaseFunc()

	verify := func() channelDetectionVisionFailure {
		if !current(ctx) {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return detectionVisionTimeout
			}
			return detectionVisionInterrupted
		}
		fresh, err := r.target(ctx, selection, groups)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return detectionVisionTimeout
		}
		if err != nil || fresh != target {
			return detectionVisionAccount
		}
		return ""
	}
	if failure := verify(); failure != "" {
		return detectionVisionScore{}, failure
	}
	if r.rateLimits != nil {
		account := r.routeAccount(ctx, target)
		if account == nil || !account.IsSchedulableForModelWithContext(ctx, selection.Model) || r.rateLimits.ApplyAccountSchedulingThreshold(ctx, account) {
			return detectionVisionScore{}, detectionVisionAccount
		}
	}
	score, err := r.request(ctx, target, image, subject...)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return detectionVisionScore{}, detectionVisionTimeout
	case errors.Is(err, errDetectionVisionTransient):
		return detectionVisionScore{}, detectionVisionTransient
	case errors.Is(err, errDetectionVisionResponse):
		return detectionVisionScore{}, detectionVisionResponseFailure(err)
	case err != nil:
		return detectionVisionScore{}, detectionVisionRequest
	}
	if failure := verify(); failure != "" {
		return detectionVisionScore{}, failure
	}
	return score, ""
}
