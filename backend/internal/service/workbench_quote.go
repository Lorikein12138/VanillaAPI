package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

var (
	ErrWorkbenchContext             = infraerrors.BadRequest("WORKBENCH_CONTEXT_BUDGET", "Increase the context window, reduce the output limit or shorten the prompt.")
	ErrWorkbenchConversationChanged = infraerrors.Conflict("WORKBENCH_CONVERSATION_CHANGED", "Reload the conversation before sending another message.")
	ErrWorkbenchConversationTurn    = infraerrors.Conflict("WORKBENCH_CONVERSATION_TURN", "Manage this answer from its conversation.")
	ErrWorkbenchDisabled            = infraerrors.Forbidden("WORKBENCH_DISABLED", "The creation workbench is not available.")
	ErrWorkbenchOption              = infraerrors.Conflict("WORKBENCH_OPTION_UNAVAILABLE", "Choose an available group and model.")
	ErrWorkbenchInvalid             = infraerrors.BadRequest("WORKBENCH_INVALID_INPUT", "Check the prompt, parameters and reference materials.")
	ErrWorkbenchPrice               = infraerrors.Conflict("WORKBENCH_QUOTE_CHANGED", "Review the updated price before submitting.")
	ErrWorkbenchBalance             = infraerrors.Forbidden("WORKBENCH_INSUFFICIENT_BALANCE", "Your balance is insufficient for this request.")
	ErrWorkbenchConflict            = infraerrors.Conflict("WORKBENCH_IDEMPOTENCY_CONFLICT", "This submission key is already in use for another request.")
	ErrWorkbenchBusy                = infraerrors.TooManyRequests("WORKBENCH_BUSY", "Wait for an active task to finish.")
	ErrWorkbenchMissing             = infraerrors.NotFound("WORKBENCH_NOT_FOUND", "The requested item does not exist or has expired.")
	ErrWorkbenchStorage             = infraerrors.Conflict("WORKBENCH_STORAGE_FULL", "Free up space before creating new media.")
	ErrWorkbenchInUse               = infraerrors.Conflict("WORKBENCH_IN_USE", "An active task is using this item.")
	ErrWorkbenchDraftConflict       = infraerrors.Conflict("WORKBENCH_DRAFT_CONFLICT", "A newer draft exists. Reload it before saving.")
	ErrWorkbenchUnavailable         = infraerrors.ServiceUnavailable("WORKBENCH_UNAVAILABLE", "The creation service is temporarily unavailable.")
)

func WorkbenchValidKind(kind string) bool {
	switch kind {
	case "text", "image", "audio", "video":
		return true
	}
	return false
}

func WorkbenchValidDraftKind(kind string) bool {
	return WorkbenchValidKind(kind) || kind == "roles" || kind == "preferences" || kind == "canvas"
}

func workbenchValidText(s string, maxSize int) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= maxSize
}

func (o WorkbenchOption) normalize(raw WorkbenchCreate) (WorkbenchCreate, error) {
	bad := func() (WorkbenchCreate, error) { return WorkbenchCreate{}, ErrWorkbenchInvalid }
	if o.ID != raw.OptionID || !workbenchValidText(raw.Prompt, 16000) || len(raw.Messages) > 2*workbenchContextTurns || len(raw.Messages)%2 != 0 || len(raw.Assets) > 4 {
		return bad()
	}
	in := raw
	in.Prompt = strings.TrimSpace(raw.Prompt)
	if o.Operation == "tts" && utf8.RuneCountInString(in.Prompt) > 4000 {
		return bad()
	}
	if o.Kind != "text" && len(raw.Messages) > 0 {
		return bad()
	}
	length := utf8.RuneCountInString(in.Prompt)
	for i, m := range raw.Messages {
		if m.Role != []string{"user", "assistant"}[i%2] || !workbenchValidText(m.Text, workbenchContextChars) {
			return bad()
		}
		length += utf8.RuneCountInString(m.Text)
	}
	if length > workbenchContextChars {
		return bad()
	}
	in.Parameters = make(map[string]any, len(o.Fields))
	for _, f := range o.Fields {
		x, ok := raw.Parameters[f.Key]
		if f.Key == "output_compression" && in.option("output_format") != "webp" && in.option("output_format") != "jpeg" ||
			f.Key == "bit_rate" && in.option("output_format") != "mp3" {
			if ok {
				return bad()
			}
			continue
		}
		if !ok {
			x = f.Default
		}
		switch f.Type {
		case "select":
			s, valid := x.(string)
			if !valid || !slices.Contains(f.Options, s) && !f.validImageDimensions(s) {
				return bad()
			}
		case "number":
			n, valid := x.(float64)
			if !valid || !validVideoUnitPrice(n) || n < f.Min || n > f.Max || f.Step <= 0 {
				return bad()
			}
			steps := (n - f.Min) / f.Step
			if math.Abs(steps-math.Round(steps)) > 1e-7 {
				return bad()
			}
		default:
			return bad()
		}
		in.Parameters[f.Key] = x
	}
	if in.option("background") == "transparent" && in.option("output_format") == "jpeg" {
		return bad()
	}
	if o.Operation == "text" && in.number("context_window") > 0 && in.number("max_tokens") >= in.number("context_window") {
		return WorkbenchCreate{}, ErrWorkbenchContext
	}
	if o.Operation == "video" && !o.videoSelection(in.option("resolution"), in.number("duration")).Matched {
		return bad()
	}
	for key := range raw.Parameters {
		if _, ok := in.Parameters[key]; !ok {
			return bad()
		}
	}
	if in.Assets == nil {
		in.Assets = []WorkbenchReference{}
	}
	seen := map[string]bool{}
	counts := map[string]int{}
	for _, ref := range in.Assets {
		id, err := uuid.Parse(ref.ID)
		if err != nil || id == uuid.Nil || id.String() != ref.ID || seen[ref.ID] {
			return bad()
		}
		seen[ref.ID] = true
		counts[ref.Role]++
	}
	if counts["last_frame"] > 0 && counts["first_frame"] == 0 || counts["reference_image"] > 0 && counts["first_frame"] > 0 {
		return bad()
	}
	for _, spec := range o.Inputs {
		n := counts[spec.Role]
		if n > spec.MaxCount || (spec.Required && n == 0) {
			return bad()
		}
		delete(counts, spec.Role)
	}
	if len(counts) != 0 {
		return bad()
	}
	return in, nil
}

func (in WorkbenchCreate) number(key string) int {
	value, _ := in.Parameters[key].(float64)
	return int(value)
}
func (in WorkbenchCreate) option(key string) string {
	value, _ := in.Parameters[key].(string)
	return value
}

func workbenchFingerprint(in WorkbenchCreate) string {
	b, _ := json.Marshal(in)
	digest := sha256.Sum256(b)
	return hex.EncodeToString(digest[:])
}

// Estimates are advisory. Final usage and the only debit are produced by the
// regular gateway's actual usage pipeline, including asynchronous settlement.
func (o WorkbenchOption) estimate(in WorkbenchCreate) (float64, error) {
	p := o.pricing
	if p == nil || !validVideoUnitPrice(o.multiplier) {
		return 0, ErrWorkbenchOption
	}
	var amount float64
	switch o.Operation {
	case "video":
		res, seconds := in.option("resolution"), in.number("duration")
		cost, err := CalculateVideoPricing(VideoPricingInput{Model: o.billingModel, Resolution: res, DurationSeconds: seconds, Count: 1, RateMultiplier: o.multiplier}, o.videoSelection(res, seconds))
		if err != nil {
			return 0, ErrWorkbenchInvalid
		}
		amount = cost.ActualCost
	case "tts":
		if p.PerRequestPrice == nil {
			return 0, ErrWorkbenchOption
		}
		amount = float64(utf8.RuneCountInString(in.Prompt)) / 1e6 * *p.PerRequestPrice * o.multiplier
	case "audio":
		cost, err := calculateAudioDurationCost(p, int64(in.number("duration"))*1000, len(in.Assets) > 0, o.multiplier)
		if err != nil {
			return 0, ErrWorkbenchInvalid
		}
		amount = cost.ActualCost
	case "image", "edit":
		price := o.imageUnitPrice(in.option("size"))
		if price == nil {
			return 0, ErrWorkbenchInvalid
		}
		amount = (*price + referenceImageSurcharge(p, len(in.Assets))) * o.multiplier
	case "text":
		b, _ := json.Marshal(in.Messages)
		count := max(1, (len(in.Prompt)+len(b)+o.prefixBytes+inflightInputBytesPerTokenEstimate-1)/inflightInputBytesPerTokenEstimate)
		return o.textAmount(count, in.number("max_tokens"), p.GetIntervalForContext(count), false)
	default:
		return 0, ErrWorkbenchOption
	}
	if !validVideoUnitPrice(amount) {
		return 0, ErrWorkbenchOption
	}
	return amount, nil
}

const workbenchQuoteLifetime = time.Minute

// Bind the user's approval to the complete selection, live terms, immutable
// asset IDs, message history and expiry, without writing a row per keystroke.
func (o WorkbenchOption) signQuote(secret []byte, userID int64, in WorkbenchCreate, expires int64) (string, error) {
	if len(secret) == 0 || userID <= 0 {
		return "", ErrWorkbenchUnavailable
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = fmt.Fprintf(mac, "workbench/quote/v2\x00%d\x00%d\x00", userID, expires)
	if err := json.NewEncoder(mac).Encode([]any{o.ID, o.protocol, o.billingModel, o.multiplier, o.pricing, o.prefixBytes, in}); err != nil {
		return "", ErrWorkbenchInvalid
	}
	if o.retiringConversationID != "" {
		_, _ = fmt.Fprintf(mac, "retire/%s", o.retiringConversationID)
	}
	return strconv.FormatInt(expires, 10) + "." + hex.EncodeToString(mac.Sum(nil)), nil
}

func (o WorkbenchOption) quote(secret []byte, userID int64, balance float64, in WorkbenchCreate, now time.Time) (WorkbenchQuote, error) {
	amount, err := o.estimate(in)
	if err != nil {
		return WorkbenchQuote{}, err
	}
	hold, err := o.reservation(in, amount)
	if err != nil {
		return WorkbenchQuote{}, err
	}
	// Match UsageBillingCommand.Normalize before displaying or checking
	// the limit, including ninth-decimal rounding at the wallet boundary.
	amount = QuantizeUsageBillingAmount(amount)
	hold = QuantizeUsageBillingAmount(math.Max(hold, amount))
	expiry := now.Add(workbenchQuoteLifetime).Truncate(time.Second)
	id, err := o.signQuote(secret, userID, in, expiry.Unix())
	if err != nil {
		return WorkbenchQuote{}, err
	}
	return WorkbenchQuote{QuoteID: id, Balance: balance, EstimatedCost: amount, ReservationCost: hold, Affordable: balance > 0 && balance >= math.Max(hold, amount), ExpiresAt: expiry}, nil
}

// The gateway may temporarily reserve more than the requested sample costs.
// Derive those bounds with the exact same media billing routines as admission.
func (o WorkbenchOption) reservation(in WorkbenchCreate, amount float64) (float64, error) {
	switch o.Operation {
	case "text":
		return o.textBudget(in, amount)
	case "audio":
		cost, err := calculateAudioDurationCost(o.pricing, seedanceDefaultMaxAudioDurationMS, len(in.Assets) > 0, o.multiplier)
		if err != nil {
			return 0, ErrWorkbenchInvalid
		}
		return cost.ActualCost, nil
	case "video":
		endpoint := map[string]GrokMediaEndpoint{"grok_video": GrokMediaEndpointVideosGenerations, "compatible_video": CompatibleVideoCreate, "ark_video": SeedanceEndpointCreate}[o.protocol]
		res, seconds := in.option("resolution"), in.number("duration")
		q := VideoQuote{Input: VideoPricingInput{Model: o.billingModel, Resolution: res, DurationSeconds: seconds, Count: 1, RateMultiplier: o.multiplier}, Customer: o.videoSelection(res, seconds), CustomerSecondPrices: videoSecondPrices(o.pricing, res), Endpoint: endpoint, OutputBounds: workbenchVideoBounds(endpoint)}
		if err := q.freezeCustomerAmounts(); err != nil {
			return 0, ErrWorkbenchInvalid
		}
		return q.ReservedAmount, nil
	}
	return amount, nil
}

func (o WorkbenchOption) verifyQuote(secret []byte, userID int64, in WorkbenchCreate, id string, now time.Time) bool {
	expiry, _, ok := strings.Cut(id, ".")
	n, err := strconv.ParseInt(expiry, 10, 64)
	if !ok || err != nil || n <= now.Unix() || n > now.Add(workbenchQuoteLifetime).Unix() {
		return false
	}
	return o.matchesSignedQuote(secret, userID, in, id)
}

func (o WorkbenchOption) matchesSignedQuote(secret []byte, userID int64, in WorkbenchCreate, id string) bool {
	expiry, _, ok := strings.Cut(id, ".")
	n, err := strconv.ParseInt(expiry, 10, 64)
	if !ok || err != nil || n <= 0 {
		return false
	}
	expected, err := o.signQuote(secret, userID, in, n)
	return err == nil && hmac.Equal([]byte(expected), []byte(id))
}
