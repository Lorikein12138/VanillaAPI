package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

type workbenchMediaFetcher struct {
	client *http.Client
	// Authorized local gateway read for proxied videos. It receives only a
	// validated public task ID, never an arbitrary URL from a response.
	content func(context.Context, string) ([]byte, error)
}

func wbFailed(code string, notCharged bool) WorkbenchOutcome {
	return WorkbenchOutcome{Status: "failed", ErrorCode: code, NoCharge: notCharged}
}

func wbUnknown() WorkbenchOutcome {
	return WorkbenchOutcome{Status: "unknown", ErrorCode: "WORKBENCH_OUTCOME_UNKNOWN"}
}

func workbenchPoll(e *WorkbenchExecution, id string) WorkbenchOutcome {
	if !isSafeUpstreamPathSegment(id) || e.PollCount >= 360 || !e.CreatedAt.IsZero() && (time.Since(e.CreatedAt) > 24*time.Hour || e.RecoveryCount == 0 && time.Since(e.CreatedAt) > 2*time.Hour) {
		return wbUnknown()
	}
	return WorkbenchOutcome{Status: "processing", UpstreamID: id, RetryAfter: time.Duration(min(20, 2+e.PollCount/2)) * time.Second}
}

func workbenchTransferFailure(e *WorkbenchExecution, id string, retry bool) WorkbenchOutcome {
	out := wbFailed("WORKBENCH_MEDIA_UNAVAILABLE", false)
	if !isSafeUpstreamPathSegment(id) {
		return out
	}
	out.UpstreamID = id
	if retry && e.TransferAttempts < 4 {
		out.Status = "processing"
		out.ErrorCode = ""
		out.TransferRetry = true
		out.RetryAfter = time.Duration(2<<min(4, max(0, e.TransferAttempts))) * time.Second
	}
	return out
}

func workbenchHTTPFailure(e *WorkbenchExecution, status int, body []byte) WorkbenchOutcome {
	if e.Status == "processing" {
		if status == http.StatusTooManyRequests || status >= 500 || status == http.StatusRequestTimeout || status == http.StatusNotFound && e.PollCount < 5 {
			return workbenchPoll(e, e.UpstreamID)
		}
		return wbUnknown()
	}
	if status == 0 || status >= 500 || status == http.StatusRequestTimeout || status == http.StatusConflict {
		return wbUnknown()
	}
	// Only expose a coarse, localized reason. Upstream messages may contain
	// account names, credentials, request fragments or signed URLs.
	switch status {
	case http.StatusPaymentRequired:
		return wbFailed("WORKBENCH_INSUFFICIENT_BALANCE", true)
	case http.StatusTooManyRequests:
		return wbFailed("WORKBENCH_BUSY", true)
	case http.StatusForbidden, http.StatusUnauthorized, http.StatusNotFound:
		for _, path := range []string{"error.code", "error.type", "code", "reason"} {
			switch strings.ToLower(gjson.GetBytes(body, path).String()) {
			case "insufficient_balance", "insufficient_quota", "balance_not_enough":
				return wbFailed("WORKBENCH_INSUFFICIENT_BALANCE", true)
			}
		}
		return wbFailed("WORKBENCH_OPTION_UNAVAILABLE", true)
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return wbFailed("WORKBENCH_INVALID_INPUT", true)
	default:
		return wbFailed("WORKBENCH_GENERATION_FAILED", false)
	}
}

func workbenchJSONText(protocol string, root gjson.Result) string {
	var b strings.Builder
	switch protocol {
	case "responses":
		for _, item := range root.Get("output").Array() {
			if item.Get("type").String() != "message" || item.Get("role").String() == "user" {
				continue
			}
			for _, part := range item.Get("content").Array() {
				if part.Get("type").String() == "output_text" {
					_, _ = b.WriteString(part.Get("text").String())
				}
				if part.Get("type").String() == "refusal" {
					_, _ = b.WriteString(part.Get("refusal").String())
				}
			}
		}
		if b.Len() == 0 {
			_, _ = b.WriteString(root.Get("output_text").String())
		}
	case "messages":
		for _, part := range root.Get("content").Array() {
			if part.Get("type").String() == "text" {
				_, _ = b.WriteString(part.Get("text").String())
			}
		}
	case "chat":
		content := root.Get("choices.0.message.content")
		if content.Type == gjson.String {
			_, _ = b.WriteString(content.String())
		} else {
			for _, part := range content.Array() {
				if part.Get("type").String() == "text" {
					_, _ = b.WriteString(part.Get("text").String())
				}
			}
		}
	case "gemini", "gemini_image":
		for _, part := range root.Get("candidates.0.content.parts").Array() {
			if !part.Get("thought").Bool() {
				_, _ = b.WriteString(part.Get("text").String())
			}
		}
	}
	return b.String()
}

func workbenchTextResult(text string, truncated bool) WorkbenchOutcome {
	if strings.TrimSpace(text) == "" || strings.ContainsRune(text, 0) {
		return wbFailed("WORKBENCH_NO_OUTPUT", false)
	}
	if len(text) > workbenchMaxText {
		return wbFailed("WORKBENCH_TRUNCATED", false)
	}
	out := WorkbenchOutcome{Status: "succeeded", Text: text}
	if truncated {
		out.ErrorCode = "WORKBENCH_TRUNCATED"
	}
	return out
}

type workbenchArtifact struct {
	raw    string
	base64 bool
}

func workbenchArtifacts(e *WorkbenchExecution, root gjson.Result) []workbenchArtifact {
	var artifacts []workbenchArtifact
	add := func(n gjson.Result, b64 bool) {
		if n.Type == gjson.String && n.String() != "" {
			artifacts = append(artifacts, workbenchArtifact{n.String(), b64})
		}
	}
	switch e.Protocol {
	case "images", "grok_image":
		for _, image := range root.Get("data").Array() {
			if n := image.Get("b64_json"); n.Type == gjson.String && n.String() != "" {
				add(n, true)
			} else {
				add(image.Get("url"), false)
			}
		}
	case "gemini_image":
		for _, part := range root.Get("candidates.0.content.parts").Array() {
			if part.Get("thought").Bool() {
				continue
			}
			add(part.Get("inlineData.data"), true)
			add(part.Get("inline_data.data"), true)
		}
	case "ark_audio":
		for _, audio := range root.Get("content.audios").Array() {
			add(audio.Get("url"), false)
		}
	case "tts":
		add(root.Get("audio"), true)
	case "ark_video":
		add(root.Get("content.video_url"), false)
	case "compatible_video":
		for _, item := range []gjson.Result{root, root.Get("data")} {
			add(item.Get("output.video_url"), false)
			for _, video := range item.Get("output.videos").Array() {
				add(video.Get("url"), false)
			}
		}
		if root.Get("data").IsArray() {
			for _, v := range root.Get("data").Array() {
				add(v.Get("url"), false)
			}
		}
	case "grok_video":
		for _, p := range []string{"video.url", "data.video.url", "video_url", "data.url", "url", "data.0.url"} {
			if n := root.Get(p); n.Type == gjson.String && n.String() != "" {
				add(n, false)
				break
			}
		}
	}
	return artifacts
}

func workbenchTaskID(protocol string, body []byte) string {
	switch protocol {
	case "ark_audio", "ark_video":
		return videoCreateTaskID(SeedanceEndpointCreate, body)
	case "compatible_video":
		return compatibleVideoID(body)
	case "grok_video":
		return videoCreateTaskID(GrokMediaEndpointVideosGenerations, body)
	}
	return ""
}

func workbenchResult(ctx context.Context, fetch *workbenchMediaFetcher, e *WorkbenchExecution, status int, contentType string, body []byte) WorkbenchOutcome {
	if status < 200 || status >= 300 {
		return workbenchHTTPFailure(e, status, body)
	}
	if e.Protocol == "tts" && !strings.Contains(contentType, "json") && !gjson.ValidBytes(body) {
		f, err := newWorkbenchFile("speech", body, false)
		if err != nil || f.Kind != "audio" {
			return wbFailed("WORKBENCH_MEDIA_UNAVAILABLE", false)
		}
		return WorkbenchOutcome{Status: "succeeded", Files: []WorkbenchFile{f}}
	}
	if !gjson.ValidBytes(body) {
		return wbUnknown()
	}
	root := gjson.ParseBytes(body)
	state := strings.ToLower(root.Get("status").String())
	if state == "" {
		state = strings.ToLower(root.Get("data.status").String())
	}
	if err := root.Get("error"); err.Exists() && err.Type != gjson.Null && err.String() != "" || compatibleVideoFailureStatus(state) || state == "error" {
		return wbFailed("WORKBENCH_GENERATION_FAILED", e.Status == "processing" && compatibleVideoFailureStatus(state))
	}
	if e.Kind == "text" {
		return workbenchTextResult(workbenchJSONText(e.Protocol, root), state == "incomplete" || root.Get("choices.0.finish_reason").String() == "length" || root.Get("stop_reason").String() == "max_tokens" || root.Get("candidates.0.finishReason").String() == "MAX_TOKENS")
	}
	id := workbenchTaskID(e.Protocol, body)
	if e.Status == "processing" {
		if id != "" && id != e.UpstreamID {
			return wbUnknown()
		}
		if id == "" {
			id = e.UpstreamID
		}
	}
	media := workbenchArtifacts(e, root)
	switch state {
	case "running", "queued", "pending", "in_progress", "processing", "submitted", "waiting", "created":
		return workbenchPoll(e, id)
	case "":
		if len(media) == 0 && id != "" {
			return workbenchPoll(e, id)
		}
	case "succeeded", "success", "done", "completed", "complete":
		// Some creation endpoints return the terminal task envelope before
		// its artifact. Query the same task instead of replaying generation.
		if len(media) == 0 && id != "" {
			if e.Status != "processing" {
				return workbenchPoll(e, id)
			}
			return workbenchTransferFailure(e, id, true)
		}
	default:
		return wbUnknown()
	}
	if len(media) == 0 || len(media) > 4 {
		return wbFailed("WORKBENCH_NO_OUTPUT", false)
	}
	out := WorkbenchOutcome{Status: "succeeded"}
	if e.Protocol == "gemini_image" {
		out.Text = workbenchJSONText(e.Protocol, root)
	}
	var client *http.Client
	if fetch != nil {
		client = fetch.client
	}
	remaining := WorkbenchFileLimit
	for i, a := range media {
		var data []byte
		var err error
		if e.Protocol == "grok_video" && isSafeUpstreamPathSegment(id) && a.raw == "/v1/videos/"+id+"/content" && fetch != nil && fetch.content != nil {
			data, err = fetch.content(ctx, id)
		} else {
			limit := remaining
			if e.Kind == "image" {
				limit = min(limit, WorkbenchImageLimit)
			}
			data, err = readWorkbenchMedia(ctx, client, a.raw, a.base64, limit)
		}
		if err != nil || len(data) > remaining {
			return workbenchTransferFailure(e, id, err == ErrWorkbenchUnavailable)
		}
		f, err := newWorkbenchFile(fmt.Sprintf("%s-%d", e.Kind, i+1), data, false)
		if err != nil || f.Kind != e.Kind {
			return wbFailed("WORKBENCH_MEDIA_UNAVAILABLE", false)
		}
		remaining -= len(data)
		out.Files = append(out.Files, f)
	}
	return out
}
