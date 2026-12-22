package service

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Reject duplicate object members before interpreting or relaying a result, so
// all consumers use exactly the same task IDs, status and artifacts.
func canonicalCompatibleVideoJSON(body []byte) ([]byte, error) {
	if !json.Valid(body) {
		return nil, errVideoConflict
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var read func(int) (any, error)
	read = func(depth int) (any, error) {
		if depth > 64 {
			return nil, errVideoConflict
		}
		token, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch token {
		case json.Delim('{'):
			object := map[string]any{}
			for d.More() {
				name, err := d.Token()
				if err != nil {
					return nil, err
				}
				key, ok := name.(string)
				if !ok {
					return nil, errVideoConflict
				}
				if _, ok = object[key]; ok {
					return nil, errVideoConflict
				}
				value, err := read(depth + 1)
				if err != nil {
					return nil, err
				}
				object[key] = value
			}
			_, err = d.Token()
			return object, err
		case json.Delim('['):
			array := make([]any, 0)
			for d.More() {
				value, err := read(depth + 1)
				if err != nil {
					return nil, err
				}
				array = append(array, value)
			}
			_, err = d.Token()
			return array, err
		default:
			return token, nil
		}
	}
	value, err := read(0)
	if err != nil {
		return nil, err
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, errVideoConflict
	}
	return json.Marshal(value)
}

type VideoOutputSpec struct {
	Resolution      string
	DurationSeconds int
	InvalidSpec     bool
}

func compatibleVideoArtifact(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http")
}

func compatibleOutputSpec(v gjson.Result, fallback gjson.Result) VideoOutputSpec {
	var spec VideoOutputSpec
	for _, node := range []gjson.Result{v, fallback} {
		for _, name := range []string{"duration", "duration_seconds"} {
			value := node.Get(name)
			if !value.Exists() {
				continue
			}
			n, err := compatibleVideoInteger(json.RawMessage(value.Raw))
			if err != nil || spec.DurationSeconds != 0 && spec.DurationSeconds != n {
				spec.InvalidSpec = true
				spec.DurationSeconds = 0
				return spec
			}
			spec.DurationSeconds = n
		}
		for _, name := range []string{"resolution", "size"} {
			value := node.Get(name)
			if !value.Exists() {
				continue
			}
			r, ok := compatibleVideoResolution(value.String())
			if !ok || spec.Resolution != "" && spec.Resolution != r {
				spec.InvalidSpec = true
				spec.Resolution = ""
				return spec
			}
			spec.Resolution = r
		}
	}
	return spec
}

func compatibleVideoObservation(body []byte, rawID string, create bool) (VideoObservation, error) {
	var o VideoObservation
	v := gjson.ParseBytes(body)
	if !gjson.ValidBytes(body) || !v.IsObject() {
		return o, errVideoConflict
	}
	// A supplied task identity must agree at all documented locations.
	for _, p := range []string{"task_no", "error.task_no", "data.task_no"} {
		id := v.Get(p)
		if id.Exists() && id.Type != gjson.Null && (rawID == "" || id.Type != gjson.String || id.String() != rawID) {
			return o, errVideoConflict
		}
	}
	status := v.Get("status").String()
	output := v.Get("output")
	data := v.Get("data")
	artifacts := output.Get("videos")
	if create && data.IsArray() {
		artifacts = data
	}
	var outputs []VideoOutputSpec
	allowed := map[string]bool{}
	failedOutputs := 0
	if artifacts.Exists() && artifacts.Type != gjson.Null {
		if !artifacts.IsArray() {
			return o, errVideoConflict
		}
		for _, item := range artifacts.Array() {
			u := item.Get("url")
			if !u.Exists() || u.Type == gjson.Null || u.String() == "" {
				if item.Get("status").String() == "failed" || item.Get("status").String() == "cancelled" {
					failedOutputs++
					continue
				}
				return o, errVideoConflict
			}
			if u.Type != gjson.String || !compatibleVideoArtifact(u.String()) || allowed[u.String()] {
				return o, errVideoConflict
			}
			allowed[u.String()] = true
			outputs = append(outputs, compatibleOutputSpec(item, output))
		}
	}
	single := output.Get("video_url")
	if single.Exists() && single.Type != gjson.Null && single.String() != "" {
		if len(outputs) != 0 || !compatibleVideoArtifact(single.String()) {
			return o, errVideoConflict
		}
		allowed[single.String()] = true
		outputs = append(outputs, compatibleOutputSpec(output, gjson.Result{}))
	}
	urls := map[string]bool{}
	collectCompatibleURLs(v, urls)
	for u := range urls {
		if !allowed[u] {
			return o, errVideoConflict
		}
	}
	switch status {
	case "failed", "cancelled", "canceled", "expired":
		if len(outputs) > 0 {
			return o, errVideoConflict
		}
		o.Failed = true
	case "succeeded":
		o.Failed = len(outputs) == 0
	case "":
		if !create || len(outputs) == 0 && failedOutputs == 0 && rawID == "" {
			return o, errVideoConflict
		}
		if failedOutputs > 0 && len(outputs) == 0 {
			o.Failed = true
		}
	case "pending", "running":
		if len(outputs) > 0 {
			return o, errVideoConflict
		}
	default:
		return o, errVideoConflict
	}
	if len(outputs) > math.MaxInt32 {
		return o, errVideoConflict
	}
	sort.Slice(outputs, func(i, j int) bool {
		a, b := outputs[i], outputs[j]
		if a.Resolution != b.Resolution {
			return a.Resolution < b.Resolution
		}
		if a.DurationSeconds != b.DurationSeconds {
			return a.DurationSeconds < b.DurationSeconds
		}
		return !a.InvalidSpec && b.InvalidSpec
	})
	o.Count = len(outputs)
	o.Outputs = outputs
	if len(outputs) > 0 {
		o.Resolution = outputs[0].Resolution
		o.DurationSeconds = outputs[0].DurationSeconds
		for _, item := range outputs {
			if item.Resolution != o.Resolution {
				o.Resolution = ""
			}
			if item.DurationSeconds != o.DurationSeconds {
				o.DurationSeconds = 0
			}
			o.InvalidSpec = o.InvalidSpec || item.InvalidSpec
		}
	}
	return o, nil
}

// Event payloads cannot serve as terminal evidence. Require the authoritative
// status to contain each exposed URL before releasing any result-bearing event.
func validateCompatibleVideoEvents(events, status []byte, o VideoObservation) error {
	v := gjson.ParseBytes(events)
	if !gjson.ValidBytes(events) || !v.IsObject() {
		return errVideoConflict
	}
	items := v.Get("items")
	if !items.Exists() || items.Type != gjson.Null && !items.IsArray() {
		return errVideoConflict
	}
	allowed := map[string]bool{}
	collectCompatibleURLs(gjson.ParseBytes(status).Get("output"), allowed)
	seen := map[string]bool{}
	collectCompatibleURLs(v, seen)
	for u := range seen {
		if o.Count <= 0 || !allowed[u] {
			return errVideoConflict
		}
	}
	return nil
}

func collectCompatibleURLs(v gjson.Result, result map[string]bool) {
	if v.Type == gjson.String && compatibleVideoArtifact(v.String()) {
		result[v.String()] = true
	}
	if v.IsArray() || v.IsObject() {
		v.ForEach(func(key, child gjson.Result) bool {
			if key.String() == "poll_url" {
				return true
			}
			if child.Type == gjson.String && child.String() != "" && (key.String() == "url" || strings.HasSuffix(key.String(), "_url")) {
				result[child.String()] = true
			}
			collectCompatibleURLs(child, result)
			return true
		})
	}
}

// Only site-owned poll URLs leave the relay. This rewrite also applies to
// error envelopes and event snapshots, including nested task identifiers.
func rewriteCompatibleVideoBody(body []byte, raw, public string) ([]byte, error) {
	var value any
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	if err := d.Decode(&value); err != nil {
		return nil, err
	}
	var rewrite func(any) error
	rewrite = func(current any) error {
		switch item := current.(type) {
		case map[string]any:
			for _, key := range compatibleVideoPrivateFields {
				delete(item, key)
			}
			if id, ok := item["task_no"]; ok && id != nil {
				if raw == "" || id != raw {
					return errVideoConflict
				}
				item["task_no"] = public
			}
			if _, ok := item["poll_url"]; ok {
				if public == "" {
					delete(item, "poll_url")
				} else {
					item["poll_url"] = "/v1/tasks/" + public
				}
			}
			for _, child := range item {
				if err := rewrite(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range item {
				if err := rewrite(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := rewrite(value); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *AudioTaskService) DeliverCompatibleVideoCreate(ctx context.Context, c *gin.Context, intent *VideoTask, result *OpenAIForwardResult) error {
	body := result.VideoResponseBody
	raw := compatibleVideoID(body)
	task := intent
	if raw != "" {
		bound, err := s.AcceptVideo(ctx, intent, raw)
		if err != nil {
			s.MarkVideoUnknownAfterError(ctx, intent, raw, err)
			return err
		}
		task = bound
	}
	rewritten, err := rewriteCompatibleVideoBody(body, raw, task.PublicID)
	if err != nil {
		s.MarkVideoUnknownAfterError(ctx, task, raw, err)
		return err
	}
	if result.VideoResponseStatus == http.StatusGatewayTimeout && raw != "" {
		// A task number on an incomplete synchronous wait is an accepted job.
	} else if result.VideoResponseStatus >= 300 {
		if err := s.RejectVideo(ctx, task); err != nil {
			return err
		}
	} else {
		observation, err := compatibleVideoObservation(body, raw, true)
		if err != nil {
			s.MarkVideoUnknown(ctx, task, raw)
			return err
		}
		if err = s.ObserveVideo(ctx, task, observation); err != nil {
			if raw == "" {
				s.MarkVideoUnknownAfterError(ctx, task, raw, err)
			}
			return err
		}
	}
	body = rewritten
	if raw != "" && !gjson.GetBytes(body, "poll_url").Exists() {
		body, err = sjson.SetBytes(body, "poll_url", "/v1/tasks/"+task.PublicID)
		if err != nil {
			return err
		}
	}
	c.Data(result.VideoResponseStatus, "application/json", body)
	return nil
}
