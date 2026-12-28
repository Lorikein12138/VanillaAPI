package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// A malformed output may still carry an unambiguous pollable identity. Never
// recover the actual result, any duplicate task number, or a duplicate parent.
type duplicateVideoSpecError struct {
	taskID     string
	completed  bool
	failed     bool
	incomplete bool
}

func (*duplicateVideoSpecError) Error() string { return "duplicate video specification" }

func videoSpecPending(id string) gin.H {
	return gin.H{"task_no": id, "poll_url": "/v1/tasks/" + id, "status": "pending", "warning": "video_output_spec_pending_verification"}
}

var errVideoSpecPending = errors.New("video output specification pending verification")

func videoSpecFailed(c *gin.Context, id string) (*OpenAIForwardResult, error) {
	if c != nil {
		c.JSON(http.StatusOK, gin.H{"task_no": id, "status": "failed", "error_code": "video_output_spec_unverified"})
	}
	return &OpenAIForwardResult{}, nil
}

// A confirmed but unpriceable result may be corrected by the next GET.
// Only fresh conflicting evidence on a pending task can expire the hold.
// Ordinary pending responses and transport errors use the existing recovery path.
func (s *AudioTaskService) handleVideoSpecConflict(ctx context.Context, c *gin.Context, t *VideoTask) (*OpenAIForwardResult, error) {
	if t.State != audioPending {
		return nil, errVideoConflict
	}
	if GrokVideoE2EDuration(t.Snapshot.Quote.CreatedAt, time.Now()) >= 24*time.Hour {
		if err := s.ObserveVideo(ctx, t, VideoObservation{Failed: true, InvalidSpec: true}); err != nil {
			return nil, err
		}
		return videoSpecFailed(c, t.PublicID)
	}
	if c == nil {
		return nil, errVideoSpecPending
	}
	c.JSON(http.StatusAccepted, videoSpecPending(t.PublicID))
	return &OpenAIForwardResult{}, nil
}

// Reject duplicate object members before interpreting or relaying a result, so
// all consumers use exactly the same task IDs, status and artifacts.
func canonicalCompatibleVideoJSON(body []byte) ([]byte, error) {
	if !json.Valid(body) {
		return nil, errVideoConflict
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	duplicateSpec := false
	var taskID string
	ambiguousID := false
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
					switch key {
					case "resolution", "size", "width", "height", "duration", "duration_seconds":
						duplicateSpec = true
					default:
						return nil, errVideoConflict
					}
				}
				value, err := read(depth + 1)
				if err != nil {
					return nil, err
				}
				if key == "task_no" && value != nil {
					id, valid := value.(string)
					if !valid || !isSafeUpstreamPathSegment(id) || taskID != "" && id != taskID {
						ambiguousID = true
					}
					taskID = id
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
	if duplicateSpec {
		id := compatibleVideoID(body)
		if ambiguousID || taskID != id {
			return nil, errVideoConflict
		}
		status := gjson.GetBytes(body, "status").String()
		duplicate := &duplicateVideoSpecError{taskID: id, completed: status == "succeeded", incomplete: compatibleVideoIncomplete(body)}
		if compatibleVideoFailureStatus(status) {
			// Only definitive, artifact-free failure can release a hold.
			empty, obsErr := compatibleVideoObservation(body, id, false)
			duplicate.failed = obsErr == nil && empty.Failed
		}
		return nil, duplicate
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

// Old snapshots must reproduce the original observation exactly, including
// unknown tiers and the absence of separate width/height fields.
func legacyCompatibleResolution(raw string) (string, bool) {
	if strings.Contains(raw, "×") {
		return "", false
	}
	if width, height, ok := strings.Cut(strings.ToLower(strings.TrimSpace(raw)), "x"); ok {
		w, e1 := strconv.Atoi(width)
		h, e2 := strconv.Atoi(height)
		if e1 != nil || e2 != nil || w <= 0 || h <= 0 {
			return "", false
		}
		raw = strconv.Itoa(min(w, h))
	}
	res, ok := LookupVideoBillingResolution(raw)
	return res, ok && !customVideoResolution(res)
}

func compatibleOutputSpec(strict bool, root gjson.Result, nodes ...gjson.Result) VideoOutputSpec {
	var spec VideoOutputSpec
	for _, node := range nodes {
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
		if strict {
			continue
		}
		for _, name := range []string{"resolution", "size"} {
			if value := node.Get(name); value.Exists() {
				r, ok := legacyCompatibleResolution(value.String())
				if !ok || spec.Resolution != "" && spec.Resolution != r {
					spec.InvalidSpec = true
					spec.Resolution = ""
					return spec
				}
				spec.Resolution = r
			}
		}
	}
	if !strict {
		return spec
	}
	for _, node := range append(nodes, root) {
		size := compatibleVideoSize{resolution: spec.Resolution}
		for _, name := range []string{"resolution", "size", "width", "height"} {
			value := node.Get(name)
			if value.Exists() && !size.add(name, value) {
				spec.InvalidSpec = true
				spec.Resolution = ""
				return spec
			}
		}
		var ok bool
		if spec.Resolution, ok = size.resolve(); !ok {
			spec.InvalidSpec = true
			return spec
		}
	}
	return spec
}

func compatibleVideoFailureStatus(status string) bool {
	switch status {
	case "failed", "cancelled", "canceled", "expired":
		return true
	}
	return false
}

func compatibleVideoSuccessfulOutput(v gjson.Result) bool {
	status := v.Get("status")
	return !status.Exists() || status.Type == gjson.String && status.String() == "succeeded"
}

func compatibleVideoObservation(body []byte, rawID string, create bool) (VideoObservation, error) {
	return compatibleVideoObservationForSnapshot(body, rawID, create, true)
}

func compatibleVideoObservationForSnapshot(body []byte, rawID string, create, strict bool) (VideoObservation, error) {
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
				if compatibleVideoFailureStatus(item.Get("status").String()) {
					failedOutputs++
					continue
				}
				return o, errVideoConflict
			}
			if !compatibleVideoSuccessfulOutput(item) || u.Type != gjson.String || !compatibleVideoArtifact(u.String()) || allowed[u.String()] {
				return o, errVideoConflict
			}
			allowed[u.String()] = true
			outputs = append(outputs, compatibleOutputSpec(strict, v, item, output))
		}
	}
	single := output.Get("video_url")
	if single.Exists() && single.Type != gjson.Null && single.String() != "" {
		if !compatibleVideoSuccessfulOutput(output) || len(outputs) != 0 || single.Type != gjson.String || !compatibleVideoArtifact(single.String()) {
			return o, errVideoConflict
		}
		allowed[single.String()] = true
		outputs = append(outputs, compatibleOutputSpec(strict, v, output))
	}
	if len(outputs) > 0 && !compatibleVideoSuccessfulOutput(output) {
		return o, errVideoConflict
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
		// An immediate async metadata response need not include the result.
		// Only an explicit empty result or an authoritative GET establishes absence.
		o.Failed = len(outputs) == 0 && (!create || rawID == "" || failedOutputs > 0)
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

// Event payload is untrusted. Admit only the documented structured snapshot
// fields and validate result-bearing fields against the settled status.
func validateCompatibleVideoEvents(events, status []byte, o VideoObservation) error {
	return validateCompatibleVideoSnapshotEvents(events, status, o, true)
}

func validateCompatibleVideoSnapshotEvents(events, status []byte, o VideoObservation, strict bool) error {
	v := gjson.ParseBytes(events)
	if !gjson.ValidBytes(events) || !v.IsObject() {
		return errVideoConflict
	}
	items := v.Get("items")
	if !items.Exists() || items.Type != gjson.Null && !items.IsArray() {
		return errVideoConflict
	}
	authoritative := gjson.ParseBytes(status)
	output := authoritative.Get("output")
	allowed := map[string]VideoOutputSpec{}
	if u := output.Get("video_url").String(); u != "" {
		allowed[u] = compatibleOutputSpec(strict, authoritative, output)
	}
	for _, item := range output.Get("videos").Array() {
		if u := item.Get("url").String(); u != "" {
			allowed[u] = compatibleOutputSpec(strict, authoritative, item, output)
		}
	}
	validator := compatibleVideoEventValidator{observation: o, outputs: allowed, status: authoritative.Get("status").String(), strict: strict}
	_, err := validator.validate(v, false)
	return err
}

type compatibleVideoEventValidator struct {
	strict      bool
	observation VideoObservation
	outputs     map[string]VideoOutputSpec
	status      string
}

// A status snapshot may contain historical pending/running events. A terminal
// event or embedded artifact is accepted only with matching terminal evidence.
// Opaque strings and unknown fields are rejected rather than relayed.
func (v compatibleVideoEventValidator) validate(node gjson.Result, terminal bool) (bool, error) {
	if !node.IsObject() {
		return false, errVideoConflict
	}
	eventType := node.Get("event_type").String()
	terminal = terminal || eventType == "completed" || eventType == "succeeded" || node.Get("status").String() == "succeeded"
	spec := compatibleOutputSpec(v.strict, gjson.Result{}, node)
	if spec.InvalidSpec {
		return false, errVideoConflict
	}
	expected := VideoOutputSpec{Resolution: v.observation.Resolution, DurationSeconds: v.observation.DurationSeconds}
	artifact := ""
	for _, name := range []string{"url", "video_url"} {
		if value := node.Get(name); value.Exists() && value.Type != gjson.Null {
			actual, ok := v.outputs[value.String()]
			if value.Type != gjson.String || v.observation.Count <= 0 || !ok || artifact != "" && artifact != value.String() || !compatibleVideoSuccessfulOutput(node) {
				return false, errVideoConflict
			}
			expected = actual
			artifact = value.String()
		}
	}
	hasResult := artifact != ""
	valid := true
	check := func(key, value gjson.Result) bool {
		switch key.String() {
		case "items", "videos":
			if value.Type == gjson.Null {
				return true
			}
			if !value.IsArray() {
				return false
			}
			for _, item := range value.Array() {
				child, err := v.validate(item, terminal && key.String() == "videos")
				if err != nil {
					return false
				}
				hasResult = hasResult || child
			}
			return true
		case "payload", "output":
			if value.Type == gjson.Null {
				return true
			}
			child, err := v.validate(value, terminal)
			hasResult = hasResult || child
			return err == nil
		case "width", "height":
			return v.strict
		case "url", "video_url", "duration", "duration_seconds", "resolution", "size":
			return true // validated above, including presence and types
		case "status":
			return value.Type == gjson.String && v.statusCompatible(value.String()) && (!terminal || value.String() != "pending" && value.String() != "running")
		case "event_type":
			if value.Type != gjson.String || !compatibleVideoEventToken(value.String()) {
				return false
			}
			switch value.String() {
			case "completed", "succeeded":
				return v.observation.Count > 0
			case "failed", "cancelled", "canceled", "expired":
				return v.observation.Failed && v.statusCompatible(value.String())
			}
			return true
		case "task_no":
			return value.Type == gjson.String && isSafeUpstreamPathSegment(value.String())
		case "poll_url":
			return value.Type == gjson.String || value.Type == gjson.Null // always rewritten
		case "created_at", "updated_at", "completed_at", "model_code", "type", "error_code":
			return value.Type == gjson.Null || value.Type == gjson.Number || value.Type == gjson.String && compatibleVideoEventToken(value.String())
		case "progress", "count", "total", "page", "page_size":
			return value.Type == gjson.Null || value.Type == gjson.Number
		default:
			return false
		}
	}
	node.ForEach(func(key, value gjson.Result) bool {
		valid = check(key, value)
		return valid
	})
	if !valid {
		return false, errVideoConflict
	}
	if hasResult {
		if !compatibleVideoSuccessfulOutput(node) || eventType == "progress" || eventType == "created" {
			return false, errVideoConflict
		}
	}
	if (hasResult || terminal) && (spec.DurationSeconds > 0 && spec.DurationSeconds != expected.DurationSeconds || spec.Resolution != "" && spec.Resolution != expected.Resolution) {
		return false, errVideoConflict
	}
	return hasResult, nil
}

func (v compatibleVideoEventValidator) statusCompatible(status string) bool {
	switch status {
	case "pending", "running":
		return true // historical progress events
	case "succeeded":
		return v.status == "succeeded" && v.observation.Count > 0
	case "failed", "expired":
		return v.observation.Failed && status == v.status
	case "cancelled", "canceled":
		return v.observation.Failed && (v.status == "cancelled" || v.status == "canceled")
	}
	return false
}
func compatibleVideoEventToken(s string) bool {
	if len(s) == 0 || len(s) > 256 {
		return false
	}
	for _, r := range s {
		isASCIIAlnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !isASCIIAlnum && !strings.ContainsRune("_-:.+ ", r) {
			return false
		}
	}
	return true
}
func collectCompatibleURLs(v gjson.Result, result map[string]bool) {
	if v.Type == gjson.String {
		value := strings.ToLower(strings.ReplaceAll(v.String(), "\\/", "/"))
		if strings.Contains(value, "http://") || strings.Contains(value, "https://") || strings.Contains(value, "data:video/") || strings.Contains(value, "data:application/") {
			result[v.String()] = true
		}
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

// An accepted but unfinished task may expose only protocol metadata. Unknown
// payload containers are deliberately omitted, including opaque strings that
// cannot establish whether they carry an artifact.
func compatibleVideoPendingMetadata(body []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	for name, raw := range fields {
		switch name {
		case "task_no", "poll_url", "status", "type", "model_code", "model", "warning", "created_at", "updated_at", "progress", "error_code", "error_message", "code", "message":
			value := gjson.ParseBytes(raw)
			if value.IsObject() || value.IsArray() {
				delete(fields, name)
				continue
			}
			if value.Type == gjson.String {
				text := strings.TrimSpace(value.String())
				if strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
					delete(fields, name)
				}
			}
		case "data", "error":
			if gjson.ParseBytes(raw).IsObject() {
				safe, err := compatibleVideoPendingMetadata(raw)
				if err != nil {
					return nil, err
				}
				fields[name] = safe
			} else {
				delete(fields, name)
			}
		default:
			delete(fields, name)
		}
	}
	return json.Marshal(fields)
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
		rewritten, err = compatibleVideoPendingMetadata(rewritten)
		if err != nil {
			return err
		}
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
		if observation.Count == 0 && !observation.Failed {
			rewritten, err = compatibleVideoPendingMetadata(rewritten)
			if err != nil {
				return err
			}
		}
		if err = s.ObserveVideo(ctx, task, observation); err != nil {
			if raw != "" && err == errVideoSpecPending {
				c.JSON(http.StatusOK, videoSpecPending(task.PublicID))
				return nil
			}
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
