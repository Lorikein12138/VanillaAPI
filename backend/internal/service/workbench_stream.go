package service

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

const (
	workbenchMaxText  = 512 << 10
	workbenchMaxEvent = 2 << 20
)

// This response sink has no external network connection. It consumes only
// visible assistant content and keeps gateway headers and SSE frames private.
type workbenchWriter struct {
	job                                          *WorkbenchExecution
	headers                                      http.Header
	code                                         int
	gone                                         chan bool
	data                                         bytes.Buffer
	text                                         strings.Builder
	streaming, overflow, done, failed, truncated bool
	progress                                     func(int)
	lastProgress                                 time.Time
}

func newWorkbenchWriter(e *WorkbenchExecution, progress func(int)) *workbenchWriter {
	return &workbenchWriter{job: e, headers: make(http.Header), gone: make(chan bool), progress: progress}
}

func (w *workbenchWriter) Header() http.Header { return w.headers }
func (w *workbenchWriter) Flush() {
	if w.code == 0 {
		w.WriteHeader(http.StatusOK)
	}
}
func (w *workbenchWriter) CloseNotify() <-chan bool { return w.gone }
func (w *workbenchWriter) WriteHeader(status int) {
	if w.code != 0 {
		return
	}
	w.code = status
	w.streaming = w.job.Kind == "text" && status == http.StatusOK && strings.Contains(strings.ToLower(w.headers.Get("Content-Type")), "text/event-stream")
}

func (w *workbenchWriter) Write(p []byte) (int, error) {
	w.Flush()
	n := len(p)
	if w.overflow {
		return n, nil
	}
	// Still drain over-limit responses, allowing the gateway to finish reading
	// and accounting for upstream usage, but never persist an incomplete file.
	if !w.streaming {
		limit := WorkbenchFileLimit*4/3 + 1<<20
		if w.job.Kind == "text" || w.code >= 400 {
			limit = workbenchMaxEvent
		}
		if w.data.Len()+n > limit {
			w.overflow = true
			return n, nil
		}
		return w.data.Write(p)
	}
	for len(p) > 0 {
		line, tail, complete := bytes.Cut(p, []byte{'\n'})
		if w.data.Len()+len(line) > workbenchMaxEvent {
			w.overflow = true
			break
		}
		_, _ = w.data.Write(line)
		if complete {
			w.consumeLine(w.data.Bytes())
			w.data.Reset()
		}
		p = tail
	}
	return n, nil
}

func (w *workbenchWriter) consumeLine(line []byte) {
	value, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:"))
	if !ok {
		return
	}
	value = bytes.TrimSpace(value)
	if bytes.Equal(value, []byte("[DONE]")) {
		w.done = true
		return
	}
	if !gjson.ValidBytes(value) {
		w.failed = true
		return
	}
	v := gjson.ParseBytes(value)
	if err := v.Get("error"); err.Exists() && err.Type != gjson.Null {
		w.failed = true
		return
	}
	delta := ""
	switch v.Get("type").String() {
	case "error", "response.failed":
		w.failed = true
	case "response.output_text.delta", "response.refusal.delta":
		delta = v.Get("delta").String()
	case "response.incomplete", "response.completed":
		w.done = true
		w.truncated = v.Get("type").String() == "response.incomplete"
		if w.text.Len() == 0 {
			delta = workbenchJSONText("responses", v.Get("response"))
		}
	case "content_block_start":
		if v.Get("content_block.type").String() == "text" {
			delta = v.Get("content_block.text").String()
		}
	case "content_block_delta":
		if v.Get("delta.type").String() == "text_delta" {
			delta = v.Get("delta.text").String()
		}
	case "message_delta":
		w.truncated = v.Get("delta.stop_reason").String() == "max_tokens"
	case "message_stop":
		w.done = true
	default:
		if w.job.Protocol == "chat" {
			delta = v.Get("choices.0.delta.content").String()
			if finish := v.Get("choices.0.finish_reason").String(); finish != "" {
				w.done = true
				w.truncated = finish == "length"
			}
		}
	}
	if delta == "" || w.failed {
		return
	}
	if w.text.Len()+len(delta) > workbenchMaxText || strings.ContainsRune(delta, 0) {
		w.overflow = true
		return
	}
	_, _ = w.text.WriteString(delta)
	if w.progress != nil && time.Since(w.lastProgress) >= 750*time.Millisecond {
		w.lastProgress = time.Now()
		w.progress(utf8.RuneCountInString(w.text.String()))
	}
}

func (w *workbenchWriter) outcome(ctx context.Context, fetch *workbenchMediaFetcher) WorkbenchOutcome {
	if w.overflow {
		if w.job.Kind == "text" {
			return WorkbenchOutcome{Status: "failed", ErrorCode: "WORKBENCH_TRUNCATED"}
		}
		return wbFailed("WORKBENCH_MEDIA_UNAVAILABLE", false)
	}
	if !w.streaming {
		return workbenchResult(ctx, fetch, w.job, w.code, w.headers.Get("Content-Type"), w.data.Bytes())
	}
	if w.data.Len() > 0 {
		w.consumeLine(w.data.Bytes())
		w.data.Reset()
	}
	if w.overflow {
		return wbFailed("WORKBENCH_TRUNCATED", false)
	}
	if w.failed {
		return wbFailed("WORKBENCH_GENERATION_FAILED", false)
	}
	if !w.done {
		return wbUnknown()
	}
	return workbenchTextResult(w.text.String(), w.truncated)
}
