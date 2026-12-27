package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func wbWire(t *testing.T, e *WorkbenchExecution, files ...WorkbenchFile) (*http.Request, []byte) {
	t.Helper()
	r, err := workbenchRequest(context.Background(), e, files)
	require.NoError(t, err)
	var body []byte
	if r.Body != nil {
		body, err = io.ReadAll(r.Body)
		require.NoError(t, err)
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	require.Empty(t, r.Header.Get("Authorization"))
	require.Empty(t, r.URL.RawQuery)
	return r, body
}

func TestWorkbenchConfiguredTextProtocols(t *testing.T) {
	for _, tc := range []struct{ protocol, path, prompt, max string }{
		{"responses", "/v1/responses", "input.2.content", "max_output_tokens"},
		{"chat", "/v1/chat/completions", "messages.2.content", "max_tokens"},
		{"messages", "/v1/messages", "messages.2.content", "max_tokens"},
		{"gemini", "/v1beta/models/alias:generateContent", "contents.2.parts.0.text", "generationConfig.maxOutputTokens"},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			e := &WorkbenchExecution{Protocol: tc.protocol, WorkbenchJob: WorkbenchJob{Model: "alias", Kind: "text", Operation: "text", Input: WorkbenchCreate{
				Prompt: "下一条", Messages: []WorkbenchMessage{{"user", "hello"}, {"assistant", "hi"}},
				Parameters: map[string]any{"max_tokens": float64(512), "temperature": 0.5, "base_url": "forbidden", "headers": "forbidden"},
			}}}
			r, b := wbWire(t, e)
			require.Equal(t, tc.path, r.URL.Path)
			require.Equal(t, "下一条", gjson.GetBytes(b, tc.prompt).String())
			require.EqualValues(t, 512, gjson.GetBytes(b, tc.max).Int())
			require.NotContains(t, string(b), "forbidden")
			if tc.protocol == "gemini" {
				require.Equal(t, "model", gjson.GetBytes(b, "contents.1.role").String())
			} else {
				require.True(t, gjson.GetBytes(b, "stream").Bool())
				require.Equal(t, e.Model, gjson.GetBytes(b, "model").String())
			}
		})
	}
}

func TestWorkbenchMediaSubmissionFormats(t *testing.T) {
	file := WorkbenchFile{WorkbenchAsset: WorkbenchAsset{ID: "asset", MIME: "image/png", Name: "private.png", Kind: "image"}, Content: []byte("png")}
	e := &WorkbenchExecution{Protocol: "images", WorkbenchJob: WorkbenchJob{Kind: "image", Operation: "edit", Model: "alias", Input: WorkbenchCreate{
		Prompt: "rotate", Parameters: map[string]any{"size": "1024x1024", "quality": "low"},
		Assets: []WorkbenchReference{{"asset", "image"}},
	}}}
	r, body := wbWire(t, e, file)
	require.Equal(t, "/v1/images/edits", r.URL.Path)
	require.NoError(t, r.ParseMultipartForm(1<<20))
	require.Equal(t, "rotate", r.FormValue("prompt"))
	require.Equal(t, "alias", r.FormValue("model"))
	require.Equal(t, "low", r.FormValue("quality"))
	require.Contains(t, string(body), "png")
	require.NotContains(t, string(body), "private.png")
	e.Protocol = "gemini_image"
	_, body = wbWire(t, e, file)
	require.Equal(t, "cG5n", gjson.GetBytes(body, "contents.0.parts.0.inlineData.data").String())
	e.Protocol = "grok_image"
	_, body = wbWire(t, e, file)
	require.Equal(t, "data:image/png;base64,cG5n", gjson.GetBytes(body, "image.url").String())
	e.Kind, e.Operation, e.Protocol = "audio", "audio", "ark_audio"
	e.Input.Assets[0].Role = "reference_video"
	file.MIME, file.Kind = "video/mp4", "video"
	e.Input.Parameters = map[string]any{"duration": float64(8)}
	r, body = wbWire(t, e, file)
	require.Equal(t, "/api/v3/contents/generations", r.URL.Path)
	info, err := ParseSeedanceRequest(body)
	require.NoError(t, err)
	require.True(t, info.AudioReferenceVideo)
	require.Equal(t, "rotate", info.Prompt)
	e.Operation, e.Protocol = "tts", "tts"
	e.Input.Assets = nil
	e.Input.Parameters = map[string]any{"voice": "Ara"}
	r, body = wbWire(t, e)
	require.Equal(t, "/v1/tts", r.URL.Path)
	require.Equal(t, "Ara", gjson.GetBytes(body, "voice_id").String())
	require.Equal(t, "rotate", gjson.GetBytes(body, "text").String())
}

func TestWorkbenchVideoCreationAndPolling(t *testing.T) {
	for _, tc := range []struct{ protocol, create, get, ref string }{
		{"compatible_video", "/v1/video/generations", "/v1/tasks/task-a", "first_frame"},
		{"grok_video", "/v1/videos/generations", "/v1/videos/generations/task-a", "image.url"},
		{"ark_video", "/api/v3/contents/generations/tasks", "/api/v3/contents/generations/tasks/task-a", "content.1.image_url.url"},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			e := &WorkbenchExecution{Protocol: tc.protocol, WorkbenchJob: WorkbenchJob{Kind: "video", Operation: "video", Model: "alias", Input: WorkbenchCreate{
				Prompt: "pan", Parameters: map[string]any{"duration": float64(8), "resolution": "720p", "aspect_ratio": "16:9"},
				Assets: []WorkbenchReference{{"asset", "first_frame"}},
			}}}
			file := WorkbenchFile{WorkbenchAsset: WorkbenchAsset{ID: "asset", MIME: "image/png", Kind: "image"}, Content: []byte("png")}
			r, b := wbWire(t, e, file)
			require.Equal(t, tc.create, r.URL.Path)
			require.Equal(t, "data:image/png;base64,cG5n", gjson.GetBytes(b, tc.ref).String())
			require.EqualValues(t, 8, gjson.GetBytes(b, "duration").Int())
			if tc.protocol == "compatible_video" {
				info, err := ParseCompatibleVideoRequest(r.Header.Get("Content-Type"), b)
				require.NoError(t, err)
				require.Equal(t, "720p", info.Resolution)
				require.Equal(t, 8, info.DurationSeconds)
				require.Len(t, info.InputImageURLs, 1)
			}
			e.Status, e.UpstreamID = "processing", "task-a"
			r, b = wbWire(t, e)
			require.Equal(t, tc.get, r.URL.Path)
			require.Equal(t, http.MethodGet, r.Method)
			require.Empty(t, b)
			for _, id := range []string{"", "..", "a/../b", "id?key=x", "%2e%2e", "http://host/"} {
				e.UpstreamID = id
				_, err := workbenchRequest(context.Background(), e, nil)
				require.Error(t, err)
			}
		})
	}
}
