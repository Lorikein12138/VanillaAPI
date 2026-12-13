//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAstraMediaFiles(t *testing.T) {
	up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"file-remote"}`))}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
	group := int64(5)
	key := &APIKey{ID: 12, UserID: 1, GroupID: &group}
	c, _ := gin.CreateTestContext(nil)
	c.Set("api_key", key)
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://relay.example/v1", "api_key": "dummy"}}
	stage := func(data string) string {
		f, err := svc.StageAstraFile(key, strings.NewReader(data))
		require.NoError(t, err)
		t.Cleanup(func() { svc.RemoveAstraFile(key, f.ID) })
		return f.ID
	}
	id := stage("ID3audio")
	raw := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_audio","file_id":"` + id + `"}]}]}`)
	key.ID++
	_, err := svc.resolveAstraFiles(t.Context(), c, a, "", raw)
	require.Error(t, err)
	key.ID--
	group++
	_, err = svc.resolveAstraFiles(t.Context(), c, a, "", raw)
	require.Error(t, err)
	group--
	got, err := svc.resolveAstraFiles(t.Context(), c, a, "", raw)
	require.NoError(t, err)
	require.Equal(t, "data:audio/mpeg;base64,SUQzYXVkaW8=", gjson.GetBytes(got, "input.0.content.0.audio_url").String())
	require.False(t, gjson.GetBytes(got, "input.0.content.0.file_id").Exists())
	require.Empty(t, up.requests)
	escaped := bytes.Replace(raw, []byte("file-va-"), []byte(`file\u002dva-`), 1)
	a.Credentials["model_mapping"] = map[string]any{"gpt-6.3-astra": "gpt-4o"}
	converted, err := svc.resolveAstraFiles(t.Context(), c, a, "", escaped)
	require.NoError(t, err)
	require.JSONEq(t, string(got), string(converted))
	delete(a.Credentials, "model_mapping")
	require.True(t, svc.RemoveAstraFile(key, id))
	_, err = svc.resolveAstraFiles(t.Context(), c, a, "", raw)
	require.Error(t, err)
	_, err = svc.StageAstraFile(key, bytes.NewBufferString("text"))
	require.Error(t, err)
	vid := stage("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42")
	raw = []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_video_reference","execution":"server","file_id":"` + vid + `"}]}]}`)
	a.Extra = map[string]any{astraAudioModeKey: "disabled"}
	for _, audio := range []string{`"audio_url":"data:audio/mpeg;base64,YWJj"`, `"file_id":"` + stage("ID3abc") + `"`} {
		mixed := strings.Replace(string(raw), `}]}]}`, `},{"type":"input_audio",`+audio+`}]}]}`, 1)
		_, err = svc.resolveAstraFiles(t.Context(), c, a, "", []byte(mixed))
		require.Error(t, err)
		require.Empty(t, up.requests)
	}
	_, err = svc.resolveAstraFiles(t.Context(), c, a, "", []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/mpeg;base64,YWJj"}]}]}`))
	require.Error(t, err)
	a.Extra = nil
	for range 2 {
		got, err = svc.resolveAstraFiles(t.Context(), c, a, "", raw)
		require.NoError(t, err)
		require.Equal(t, "file-remote", gjson.GetBytes(got, "input.0.content.0.file_id").String())
	}
	require.Len(t, up.requests, 1)
	require.Equal(t, "https://relay.example/v1/files", up.requests[0].URL.String())
	require.Contains(t, string(up.bodies[0]), "ftypisom")
	require.NotContains(t, string(up.bodies[0]), vid)
	for _, change := range []func(){func() { a.ID++ }, func() { a.Credentials["api_key"] = "rotated" }} {
		change()
		up.resp = &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"file-next"}`))}
		got, err := svc.resolveAstraFiles(t.Context(), c, a, "", raw)
		require.NoError(t, err)
		require.Equal(t, "file-next", gjson.GetBytes(got, "input.0.content.0.file_id").String())
	}
	require.Len(t, up.requests, 3)
	svc.astraFiles.files[vid].ExpiresAt = time.Now().Add(-time.Second).Unix()
	_, err = svc.resolveAstraFiles(t.Context(), c, a, "", raw)
	require.Error(t, err)
	require.Len(t, up.requests, 3)
}

func TestAstraMediaCreateValidation(t *testing.T) {
	for _, tc := range []struct {
		platform, kind string
		mode           any
	}{
		{PlatformOpenAI, AccountTypeAPIKey, "bad"},
		{PlatformAnthropic, AccountTypeAPIKey, "enabled"},
		{PlatformOpenAI, AccountTypeOAuth, "disabled"},
		{PlatformOpenAI, AccountTypeAPIKey, []any{"enabled"}},
	} {
		extra := map[string]any{astraAudioModeKey: tc.mode}
		_, err := (&adminServiceImpl{}).CreateAccount(t.Context(), &CreateAccountInput{Platform: tc.platform, Type: tc.kind, Extra: extra})
		require.ErrorContains(t, err, "ASTRA_AUDIO")
	}
	for _, mode := range []any{"enabled", "disabled", "auto", nil} {
		input := &BulkUpdateAccountsInput{Extra: map[string]any{astraAudioModeKey: mode}}
		settings, err := normalizeBulkOpenAISettings(input)
		require.NoError(t, err)
		require.True(t, settings.astraAudio)
	}
}

func TestAstraMediaLimitsAndConcurrency(t *testing.T) {
	svc := &OpenAIGatewayService{}
	group := int64(7)
	key := &APIKey{ID: 5, UserID: 7, GroupID: &group}
	c, _ := gin.CreateTestContext(nil)
	c.Set("api_key", key)
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	var id string
	for range 12 {
		f, err := svc.StageAstraFile(key, strings.NewReader("ID3abc"))
		require.NoError(t, err)
		t.Cleanup(func() { svc.RemoveAstraFile(key, f.ID) })
		id = f.ID
	}
	_, err := svc.StageAstraFile(key, strings.NewReader("ID3abc"))
	require.ErrorIs(t, err, ErrAstraFileFull)
	raw := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_audio","file_id":"` + id + `"},{"type":"input_audio","file_id":"` + id + `"}]}]}`)
	svc.astraFiles.expanding = 96 << 20
	_, err = svc.resolveAstraFiles(t.Context(), c, a, "", raw)
	require.ErrorIs(t, err, ErrAstraFileFull)
	svc.astraFiles.expanding = 0
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			b, e := svc.resolveAstraFiles(t.Context(), c, a, "", raw)
			if e != nil || !gjson.ValidBytes(b) || bytes.Count(b, []byte("audio_url")) != 2 {
				t.Errorf("concurrent expansion: %v", e)
			}
		})
	}
	wg.Wait()
	require.Zero(t, svc.astraFiles.expanding)
}

func TestAstraVideoCanceledWaitReleasesBudget(t *testing.T) {
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	body := &codexModelsBlockingBody{
		ctx: t.Context(), readStarted: make(chan struct{}), startedOnce: &sync.Once{},
		release: release, body: strings.NewReader(`{"id":"file-remote"}`),
	}
	up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK, Body: body}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
	group := int64(5)
	key := &APIKey{ID: 12, UserID: 1, GroupID: &group}
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://relay.example/v1", "api_key": "dummy"}}
	f, err := svc.StageAstraFile(key, strings.NewReader("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42"))
	require.NoError(t, err)
	defer svc.RemoveAstraFile(key, f.ID)
	raw := []byte(`{"model":"gpt-6.3-astra","input":[{"type":"input_video_reference","execution":"server","file_id":"` + f.ID + `"}]}`)
	resolve := func(ctx context.Context) <-chan error {
		result := make(chan error, 1)
		c, _ := gin.CreateTestContext(nil)
		c.Set("api_key", key)
		go func() {
			_, err := svc.resolveAstraFiles(ctx, c, a, "", raw)
			result <- err
		}()
		return result
	}
	first := resolve(t.Context())
	select {
	case <-body.readStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first upload did not reach the upstream")
	}
	reserved := func() int {
		svc.astraFiles.Lock()
		defer svc.astraFiles.Unlock()
		return svc.astraFiles.expanding
	}
	one := reserved()
	require.Positive(t, one)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	waiter := resolve(ctx)
	require.Eventually(t, func() bool { return reserved() == 2*one }, 2*time.Second, time.Millisecond)
	cancel()
	select {
	case err := <-waiter:
		require.ErrorIs(t, err, errMediaUpload)
	case <-time.After(2 * time.Second):
		t.Fatal("canceled waiter held upload budget until the first upload completed")
	}
	require.Equal(t, one, reserved())
	unblock()
	require.NoError(t, <-first)
	require.NoError(t, <-resolve(t.Context()))
	require.Len(t, up.requests, 1)
	require.Zero(t, reserved())
}
