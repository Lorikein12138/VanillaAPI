//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func wbPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestWorkbenchReservationDisclosesGatewayCeiling(t *testing.T) {
	o := wbOption("ark_audio", "audio", &ChannelModelPricing{BillingMode: BillingModeAudio, AudioSecondPrice: wbPrice(.1), AudioReferenceVideoSecondPrice: wbPrice(.2)})
	in, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "sound", Assets: []WorkbenchReference{{ID: uuid.NewString(), Role: "reference_video"}}})
	require.NoError(t, err)
	q, err := o.quote([]byte("secret"), 5, 10, in, time.Now())
	require.NoError(t, err)
	require.InDelta(t, 3.0, q.EstimatedCost, 1e-8)
	require.InDelta(t, 108.0, q.ReservationCost, 1e-8)
	require.False(t, q.Affordable)
	o = wbOption("grok_video", "video", &ChannelModelPricing{BillingMode: BillingModeVideo, PerRequestPrice: wbPrice(.2)})
	in, err = o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "fly"})
	require.NoError(t, err)
	q, err = o.quote([]byte("secret"), 5, 3, in, time.Now())
	require.NoError(t, err)
	require.InDelta(t, 1.5, q.EstimatedCost, 1e-8)
	require.InDelta(t, 4.5, q.ReservationCost, 1e-8)
	require.False(t, q.Affordable)
}

func TestWorkbenchFileValidation(t *testing.T) {
	data := wbPNG(t)
	f, err := newWorkbenchFile("..\\..\\private.jpg", data, true)
	require.NoError(t, err)
	require.Equal(t, "image", f.Kind)
	require.Equal(t, "image/png", f.MIME)
	require.Equal(t, "private.png", f.Name)
	require.Equal(t, int64(len(data)), f.Size)
	for _, bad := range [][]byte{nil, []byte("<svg onload=bad></svg>"), []byte("<html>"), data[:12], []byte("1234ftypaaaa"), []byte("ID3invalid")} {
		_, err = newWorkbenchFile("a.png", bad, true)
		require.Error(t, err)
	}
	for _, raw := range []string{"http://cdn.example/a", "https://localhost/", "https://127.0.0.1/a", "https://[::1]/a", "https://192.168.0.1/a", "https://metadata.google.internal/a", "https://someone@cdn.example/a", "https://example.org:8080/", "https://100.64.0.1/a", "https://[::ffff:10.0.0.1]/a", "https://[64:ff9b::7f00:1]/a", "https://198.18.0.1/a", "file:///example", "data:text/html;base64,AA=="} {
		u, err := url.Parse(raw)
		require.NoError(t, err)
		require.False(t, workbenchMediaURL(u), raw)
	}
	u, _ := url.Parse("https://media.example.com/file.png?signature=private")
	require.True(t, workbenchMediaURL(u))
}

func TestWorkbenchResponseOnlyPublishesValidatedMedia(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(wbPNG(t))
	for _, body := range []string{`{"data":[{"b64_json":"` + pngData + `"}]}`,
		`{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"` + pngData + `"}}]}}]}`} {
		e := &WorkbenchExecution{Protocol: "images", WorkbenchJob: WorkbenchJob{Kind: "image"}}
		if body[2] == 'c' {
			e.Protocol = "gemini_image"
		}
		out := workbenchResult(context.Background(), nil, e, http.StatusOK, "application/json", []byte(body))
		require.Equal(t, "succeeded", out.Status)
		require.Len(t, out.Files, 1)
		require.Equal(t, "image/png", out.Files[0].MIME)
	}
	e := &WorkbenchExecution{Protocol: "compatible_video", WorkbenchJob: WorkbenchJob{Kind: "video"}}
	for _, body := range []string{`{"status":"failed","error":{"message":"private"}}`, `{"task_no":"../bad","status":"running"}`, `{"status":"succeeded","output":{"video_url":"https://127.0.0.1/private"}}`, `{"status":"succeeded","output":{"video_url":"data:text/plain;base64,YXNk"}}`} {
		out := workbenchResult(context.Background(), nil, e, http.StatusOK, "application/json", []byte(body))
		require.NotEqual(t, "succeeded", out.Status)
		require.NotEqual(t, "processing", out.Status)
		require.Empty(t, out.Files)
		b, err := json.Marshal(out)
		require.NoError(t, err)
		require.NotContains(t, string(b), "private")
	}
	for _, tc := range []struct{ p, body string }{
		{"compatible_video", `{"task_no":"task-id","status":"running"}`},
		{"ark_video", `{"id":"task-id","status":"queued"}`},
		{"ark_audio", `{"id":"task-id","status":"pending"}`},
		{"grok_video", `{"request_id":"task-id"}`},
	} {
		e.Protocol = tc.p
		out := workbenchResult(context.Background(), nil, e, http.StatusAccepted, "application/json", []byte(tc.body))
		require.Equal(t, "processing", out.Status, tc.p)
		require.Equal(t, "task-id", out.UpstreamID)
		e.Status, e.UpstreamID = "processing", "different"
		out = workbenchResult(context.Background(), nil, e, http.StatusOK, "application/json", []byte(tc.body))
		require.NotEqual(t, "succeeded", out.Status)
		require.NotEqual(t, "task-id", out.UpstreamID)
		e.Status, e.UpstreamID = "running", ""
	}
}
