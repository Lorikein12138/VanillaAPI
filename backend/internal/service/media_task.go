package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func (t *AudioTask) IsProtocolMedia() bool {
	return t.VideoProtocol() == VideoProtocolCompatible && t.Snapshot.Video.Quote.Media != nil
}

type MediaResponse struct {
	TaskNo      string
	Status      int
	ContentType string
	Body        []byte
	ImageError  *OpenAIImagesUpstreamError
}

func mediaJSON(status int, v any) *MediaResponse {
	body, _ := json.Marshal(v)
	return &MediaResponse{Status: status, ContentType: "application/json", Body: body}
}

func mediaResult(t *AudioTask, r mediaReceipt, creating bool) *MediaResponse {
	out := gin.H{"status": "running"}
	if t.PublicID != "" {
		out["task_no"] = t.PublicID
	}
	if r.Failed {
		out["status"] = "failed"
		out["error"] = gin.H{"code": "generation_failed", "message": "Generation failed"}
		return mediaJSON(200, out)
	}
	if r.Binary != nil {
		return &MediaResponse{Status: 200, ContentType: r.ContentType, Body: r.Binary}
	}
	if len(r.Files) == 0 {
		if creating {
			return mediaJSON(202, out)
		}
		return mediaJSON(200, out)
	}
	out["status"] = "succeeded"
	out["data"] = r.Files
	assets := gin.H{}
	kind := "audio"
	if t.Snapshot.Video.Quote.Media.Mode == BillingModeImage {
		kind = "image"
		assets["images"] = r.Files
	}
	if r.Files[0].URL != "" {
		assets[kind+"_url"] = r.Files[0].URL
	}
	out["output"] = assets
	if r.DurationMS > 0 {
		out["usage"] = gin.H{"billable_duration_ms": r.DurationMS}
	}
	return mediaJSON(200, out)
}

// Never follow a poll or download link supplied by the provider. Events are
// progress snapshots only, and cannot settle a task or expose unpaid outputs.
func mediaEvents(t *AudioTask, body []byte) (*MediaResponse, error) {
	root := gjson.ParseBytes(body)
	if id, err := mediaTaskIdentity(root); err != nil || id != "" && id != t.UpstreamID {
		return nil, errMediaReceipt
	}
	items := root.Get("items")
	if !items.Exists() {
		items = root.Get("data.items")
	}
	if items.Type != gjson.Null && !items.IsArray() {
		return nil, errMediaReceipt
	}
	events := []gin.H{}
	for _, v := range items.Array() {
		typ := v.Get("event_type").String()
		if !isSafeUpstreamPathSegment(typ) {
			continue
		}
		payload := gin.H{}
		for _, name := range []string{"progress", "percent", "index", "step"} {
			if n := v.Get("payload." + name); n.Type == gjson.Number {
				payload[name] = n.Float()
			}
		}
		if status := v.Get("payload.status").String(); isSafeUpstreamPathSegment(status) {
			payload["status"] = status
		}
		event := gin.H{"event_type": typ, "payload": payload}
		if ts := v.Get("created_at"); ts.Type == gjson.Number {
			event["created_at"] = ts.Int()
		} else if _, err := time.Parse(time.RFC3339Nano, ts.String()); err == nil {
			event["created_at"] = ts.String()
		}
		events = append(events, event)
	}
	slices.SortStableFunc(events, func(a, b gin.H) int {
		switch x := a["created_at"].(type) {
		case string:
			if y, ok := b["created_at"].(string); ok {
				return strings.Compare(x, y)
			}
		case int64:
			if y, ok := b["created_at"].(int64); ok {
				if x < y {
					return -1
				}
				if x > y {
					return 1
				}
			}
		}
		return 0
	})
	return mediaJSON(200, gin.H{"task_no": t.PublicID, "items": events}), nil
}

func (s *AudioTaskService) ReadMedia(ctx context.Context, t *AudioTask, events bool) (*MediaResponse, error) {
	a, err := s.gateway.accountRepo.GetByID(ctx, t.AccountID)
	if err != nil || a == nil {
		return nil, errMediaReceipt
	}
	return s.pollMedia(ctx, t, a, events)
}

func (s *AudioTaskService) pollMedia(ctx context.Context, t *AudioTask, a *Account, events bool) (*MediaResponse, error) {
	if !t.IsProtocolMedia() || t.Snapshot.Video.Quote.Media.Version != 1 || t.AccountID != a.ID || a.Platform != t.Snapshot.Video.AccountPlatform || audioTaskOrigin(a) != t.Snapshot.OriginHash || t.Snapshot.Video.PrincipalHash == "" || compatibleVideoPrincipal(a) != t.Snapshot.Video.PrincipalHash || !isSafeUpstreamPathSegment(t.UpstreamID) {
		return nil, errMediaReceipt
	}
	if t.State == audioFailed && !events {
		return mediaResult(t, mediaReceipt{Failed: true}, false), nil
	}
	base, err := s.gateway.validateUpstreamBaseURL(a.GetCredential("base_url"))
	if err != nil {
		return nil, err
	}
	slot, err := s.gateway.tryAcquireAccountSlot(ctx, a.ID, a.Concurrency)
	if err != nil || slot == nil || !slot.Acquired {
		return nil, ErrNoAvailableAccounts
	}
	if slot.ReleaseFunc != nil {
		defer slot.ReleaseFunc()
	}
	ctx = WithHeaderOverrideRequestScope(ctx, t.UserID, t.APIKeyID, &t.GroupID)
	path := "/v1/tasks/" + t.UpstreamID
	if events {
		path += "/events"
	}
	body, resp, err := s.gateway.compatibleVideoGET(ctx, a, base, strings.TrimSpace(a.GetCredential("api_key")), path)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		if !events && (resp.StatusCode == 404 || resp.StatusCode == 202 || resp.StatusCode == 429 || resp.StatusCode >= 500) {
			return mediaResult(t, mediaReceipt{}, false), nil
		}
		return nil, errMediaReceipt
	}
	if events {
		return mediaEvents(t, body)
	}
	r, err := parseMediaReceipt(body, resp.Header, t.Snapshot.Video.Quote.Media.Mode)
	if r.ID != "" && r.ID != t.UpstreamID {
		return nil, errMediaReceipt
	}
	if r.Unusable {
		return mediaResult(t, mediaReceipt{}, false), nil
	}
	if err != nil {
		return nil, errMediaReceipt
	}
	return s.observeMedia(ctx, t, r, false)
}

func (s *AudioTaskService) observeMedia(ctx context.Context, t *AudioTask, r mediaReceipt, creating bool) (*MediaResponse, error) {
	count := len(r.Files)
	if r.Binary != nil {
		count = 1
	}
	if count == 0 && !r.Failed {
		if t.UpstreamID == "" {
			s.MarkVideoUnknown(ctx, t, "")
			return nil, errMediaReceipt
		}
		return mediaResult(t, r, creating), nil
	}
	if t.Snapshot.Video.Quote.Media.Mode != BillingModeImage && count > 0 {
		count = 1
	}
	if err := s.ObserveVideo(ctx, t, VideoObservation{MediaOutputTier: r.outputTier(), Count: count, Failed: r.Failed, MediaDurationMS: r.DurationMS}); err != nil {
		return nil, err
	}
	return mediaResult(t, r, creating), nil
}

// CreateMedia performs exactly one POST after durable admission. Once sent,
// no error from this path is eligible for account rotation or another POST.
func (s *AudioTaskService) CreateMedia(ctx context.Context, c *gin.Context, in *OpenAIRecordUsageInput, q *VideoQuote, body []byte, contentType string) (*MediaResponse, error) {
	if s == nil || s.gateway == nil || q == nil || q.Media == nil {
		return nil, ErrBillingServiceUnavailable
	}
	a := in.Account
	base, err := s.gateway.validateUpstreamBaseURL(a.GetCredential("base_url"))
	if err != nil {
		return nil, err
	}
	setWorkbenchMediaOrigin(ctx, base)
	path := in.UpstreamEndpoint
	switch path {
	case SpeechPath:
		contentType = "application/json"
		body, err = sjson.SetBytes(body, "model", q.UpstreamModel)
	case "/v1/images/generations", "/v1/images/edits":
		body, contentType, err = rewriteOpenAIImagesModel(body, contentType, q.UpstreamModel)
	default:
		return nil, errMediaReceipt
	}
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
		for _, field := range compatibleVideoPrivateFields {
			body, err = sjson.DeleteBytes(body, field)
			if err != nil {
				return nil, err
			}
		}
	}
	up, cancel := detachUpstreamContext(ctx, s.gateway.openAIImageDrainTimeout())
	defer cancel()
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(up), http.MethodPost, buildOpenAIEndpointURL(base, path), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(a.GetCredential("api_key")))
	req.Header.Set("Content-Type", contentType)
	a.ApplyHeaderOverrides(req.Context(), req.Header)
	req.Header.Set("Content-Type", contentType)
	proxy := ""
	if a.ProxyID != nil && a.Proxy != nil {
		proxy = a.Proxy.URL()
	}
	cache := s.gateway.billingCacheService
	if cache == nil {
		return nil, ErrBillingServiceUnavailable
	}
	hold, err := cache.ReserveMediaCharge(ctx, in.User, in.APIKey, in.APIKey.Group, in.Subscription, q.ReservedAmount)
	if err != nil {
		return nil, err
	}
	defer hold.HandlerDone()
	hold.StartAudioFixedRenewal()
	t, err := s.BeginVideo(ctx, VideoProtocolCompatible, in, q, hold)
	if err != nil {
		return nil, err
	}
	if c != nil {
		c.Header("X-Media-Task-Ref", t.Snapshot.ReconciliationID)
		SetOpsUpstreamModel(c, q.UpstreamModel)
	}
	resp, err := s.gateway.httpUpstream.Do(req, proxy, a.ID, a.Concurrency)
	if resp != nil && resp.Body != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if err != nil || resp == nil || resp.Body == nil {
		s.MarkVideoUnknown(ctx, t, "")
		return nil, errMediaReceipt
	}
	raw, err := ReadUpstreamResponseBody(resp.Body, s.gateway.cfg, nil, nil)
	if err != nil {
		s.MarkVideoUnknown(ctx, t, "")
		return nil, err
	}
	status := resp.StatusCode
	r, parseErr := parseMediaReceipt(raw, resp.Header, q.Media.Mode)
	if status >= 200 && status < 300 && status != http.StatusAccepted && r.ID == "" && r.Unusable {
		// No task can be polled to recover missing delivery or billing evidence.
		settleCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer stop()
		return nil, errors.Join(errMediaReceipt, s.RejectVideo(settleCtx, t))
	}
	if r.ID != "" {
		bound, e := s.AcceptVideo(ctx, t, r.ID)
		if e != nil {
			s.MarkVideoUnknownAfterError(ctx, t, r.ID, e)
			return nil, e
		}
		t = bound
		if parseErr != nil || status == 504 || status >= 500 && !r.Failed {
			return mediaResult(t, mediaReceipt{}, true), nil
		}
	}
	if status >= 400 && status < 500 && status != 408 && r.ID == "" {
		r = mediaReceipt{Failed: true}
		parseErr = nil
	}
	if parseErr != nil || status < 200 || status >= 300 && !r.Failed {
		if t.UpstreamID != "" {
			return mediaResult(t, mediaReceipt{}, true), nil
		}
		s.MarkVideoUnknown(ctx, t, "")
		return nil, errMediaReceipt
	}
	if t.UpstreamID == "" && !r.Failed && (len(r.Files) > 0 || r.Binary != nil) {
		// There is no way to retrieve a synchronous response after this request.
		// If admission fails, leave no ready row for a later automatic debit.
		settleCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer stop()
		actual := q.withMediaOutput(r.outputTier())
		cost, priceErr := actual.mediaCost(max(1, len(r.Files)), r.DurationMS)
		if priceErr != nil {
			return nil, errors.Join(priceErr, s.RejectVideo(settleCtx, t))
		}
		admitted, admitErr := s.reserveTaskSupplement(settleCtx, t, in, cost.ActualCost)
		if admitErr != nil {
			rejectErr := s.RejectVideo(settleCtx, t)
			if rejectErr != nil {
				return nil, errors.Join(admitErr, rejectErr)
			}
			return nil, admitErr
		}
		t = admitted
	}
	result, err := s.observeMedia(ctx, t, r, true)
	if err != nil {
		if t.PublicID != "" {
			return &MediaResponse{TaskNo: t.PublicID}, err
		}
		return nil, err
	}
	if r.Failed {
		if status >= 400 {
			result.Status = status
		}
		if q.Media.Mode == BillingModeImage {
			result.ImageError = extractOpenAIImagesUpstreamError(raw)
			if result.ImageError != nil {
				result.ImageError.StatusCode = status
			}
		} else if c != nil {
			MarkOpenAIUpstreamSafetyEvent(c, status, raw, resp.Header.Get("x-request-id"))
		}
		if s.gateway.rateLimitService != nil && status >= 400 {
			s.gateway.rateLimitService.HandleUpstreamError(ctx, a, status, resp.Header, raw, q.UpstreamModel)
		}
	}
	return result, nil
}

func (s *OpenAIGatewayService) ResolveSpeechInput(body []byte) (string, int64, []byte, error) {
	canonical, err := canonicalCompatibleVideoJSON(body)
	if err != nil {
		return "", 0, nil, errMediaReceipt
	}
	v := gjson.ParseBytes(canonical)
	model := strings.TrimSpace(v.Get("model").Str)
	if model == "" || len(model) > 100 || v.Get("stream").Bool() {
		return "", 0, nil, errMediaReceipt
	}
	texts := []string{}
	for _, key := range []string{"input", "instruction", "instructions", "lyrics", "styles", "prompt", "reference_text"} {
		for _, value := range v.Get(key).Array() {
			if value.Type == gjson.String && strings.TrimSpace(value.Str) != "" {
				texts = append(texts, value.Str)
			}
		}
	}
	if len(texts) == 0 && !v.Get("instrumental").Bool() {
		return "", 0, nil, errors.New("audio input is required")
	}
	if hasMediaControls(v) {
		return "", 0, nil, errMediaReceipt
	}
	ms := int64(5000)
	if duration := v.Get("duration"); duration.Exists() {
		ms, err = mediaDurationMS(gjson.Result{}, http.Header{"X-Billable-Seconds": []string{duration.String()}})
		if err != nil {
			return "", 0, nil, err
		}
	}
	audit, _ := json.Marshal(gin.H{"input": strings.Join(texts, "\n")})
	return model, ms, audit, nil
}

func reservedMediaField(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "task_no", "task_id", "task", "poll_url", "callback_url", "webhook_url", "job", "billing", "usage", "billable_seconds", "billable_duration_ms", "audio_duration_ms", "output", "outputs", "error", "state", "status":
		return true
	}
	return false
}
func hasMediaControls(v gjson.Result) bool {
	if !v.IsObject() && !v.IsArray() {
		return false
	}
	reserved := false
	v.ForEach(func(key, value gjson.Result) bool {
		reserved = reservedMediaField(key.Str) || hasMediaControls(value)
		return !reserved
	})
	return reserved
}
