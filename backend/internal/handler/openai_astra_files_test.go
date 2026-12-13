//go:build unit

package handler

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAstraMediaResponses(t *testing.T) {
	for _, video := range []bool{false, true} {
		t.Run(fmt.Sprint("video=", video), func(t *testing.T) {
			accounts := solToolsTestAccounts(false, true)
			for i := range accounts {
				accounts[i].Credentials["model_mapping"] = map[string]any{"public-alias": "gpt-6.3-astra"}
			}
			data := "ID3abc"
			upstream := newAstraProCapturedUpstream(astra200())
			if video {
				data = "\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42"
				upstream = newAstraProCapturedUpstream(&http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"file-remote"}`))}, astra200())
			}
			h, _ := newSolToolsFailoverHandler(t, accounts, upstream)
			var form bytes.Buffer
			w := multipart.NewWriter(&form)
			part, err := w.CreateFormFile("file", "private-name")
			require.NoError(t, err)
			_, err = io.WriteString(part, data)
			require.NoError(t, err)
			require.NoError(t, w.WriteField("purpose", "user_data"))
			require.NoError(t, w.Close())
			c, rec := newAstraProFailoverContext(t, "")
			k, _ := middleware.GetAPIKeyFromContext(c)
			k.UserID = 100
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/files", &form)
			c.Request.Header.Set("Content-Type", w.FormDataContentType())
			h.AstraMediaFile(c)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			id := gjson.Get(rec.Body.String(), "id").String()
			require.NotEmpty(t, id)
			require.NotContains(t, rec.Body.String(), "private-name")
			content := `{"type":"input_audio","file_id":"` + id + `"}`
			if video {
				content = `{"type":"input_video_reference","execution":"server","file_id":"` + id + `"}`
			}
			body := `{"model":"public-alias","input":[{"role":"user","content":[{"type":"input_text","text":"Describe this"},` + content + `]}]}`
			c, rec = newAstraProFailoverContext(t, body)
			k, _ = middleware.GetAPIKeyFromContext(c)
			k.UserID = 100
			h.Responses(c)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			urls, ids, bodies := upstream.snapshot()
			require.NotEmpty(t, bodies)
			got := gjson.GetBytes(bodies[len(bodies)-1], "input.0.content.1")
			if video {
				require.Equal(t, []int64{2, 2}, ids)
				require.Equal(t, "https://upstream.example/v1/files", urls[0])
				require.Equal(t, "file-remote", got.Get("file_id").String())
			} else {
				require.Equal(t, []int64{2}, ids)
				require.Equal(t, "data:audio/mpeg;base64,"+base64.StdEncoding.EncodeToString([]byte(data)), got.Get("audio_url").String())
			}
			c, rec = newAstraProFailoverContext(t, "")
			k, _ = middleware.GetAPIKeyFromContext(c)
			k.UserID = 100
			c.Request.Method = http.MethodDelete
			c.AddParam("file_id", id)
			h.AstraMediaFile(c)
			require.True(t, gjson.Get(rec.Body.String(), "deleted").Bool())
		})
	}
}
