package websearch

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// hostStatusClient answers every request with the status and body configured for its host.
func hostStatusClient(byHost map[string]struct {
	status int
	body   string
}) *http.Client {
	return &http.Client{Transport: exaRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		reply := byHost[r.URL.Host]
		return &http.Response{
			StatusCode: reply.status,
			Body:       io.NopCloser(strings.NewReader(reply.body)),
			Header:     make(http.Header),
		}, nil
	})}
}

func TestManager_TestSearch_ReportsEveryProviderFailure(t *testing.T) {
	m := NewManager([]ProviderConfig{
		{Type: ProviderTypeTavily, APIKey: "tvly-bad"},
		{Type: ProviderTypeExa, APIKey: "exa-bad"},
		{Type: ProviderTypeBrave, APIKey: "brave-bad"},
	}, nil)
	m.clientCache[""] = hostStatusClient(map[string]struct {
		status int
		body   string
	}{
		"api.tavily.com":       {http.StatusUnauthorized, `{"detail":"Bearer tvly-bad contained in upstream body"}`},
		"api.exa.ai":           {http.StatusPaymentRequired, `{"error":"exa-bad contained in upstream body"}`},
		"api.search.brave.com": {http.StatusTooManyRequests, `{"error":"brave-bad contained in upstream body"}`},
	})

	_, _, err := m.TestSearch(context.Background(), SearchRequest{Query: "golang"})

	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, "all providers failed")
	require.Contains(t, msg, "tavily: status 401")
	require.Contains(t, msg, "authentication rejected")
	require.Contains(t, msg, "exa: status 402")
	require.Contains(t, msg, "credits exhausted")
	require.Contains(t, msg, "brave: status 429: rate limited")
	for _, secret := range []string{"tvly-bad", "exa-bad", "brave-bad", "upstream body"} {
		require.NotContains(t, msg, secret)
	}
}

func TestManager_ProviderAndProxyFailuresDoNotLeakIntoLogs(t *testing.T) {
	var logs strings.Builder
	oldLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(oldLogger) })

	const proxy = "http://test-user:fake-proxy-secret@example.com"
	m := NewManager([]ProviderConfig{{Type: ProviderTypeTavily, APIKey: "fake-provider-secret"}}, nil)
	m.clientCache[proxy] = &http.Client{Transport: exaRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("proxy rejected fake-proxy-secret and fake-provider-secret")
	})}
	_, _, err := m.TestSearch(context.Background(), SearchRequest{Query: "test", ProxyURL: proxy})
	require.ErrorContains(t, err, "tavily: request failed")
	require.NotContains(t, err.Error(), "fake-")
	_, _, err = m.SearchWithBestProvider(context.Background(), SearchRequest{Query: "test", ProxyURL: proxy})
	require.ErrorIs(t, err, ErrProxyUnavailable)
	require.NotContains(t, err.Error(), "fake-")
	require.Contains(t, logs.String(), "tavily: request failed")
	require.NotContains(t, logs.String(), "fake-")
}

func TestManager_TestSearch_FallsThroughToWorkingProvider(t *testing.T) {
	m := NewManager([]ProviderConfig{
		{Type: ProviderTypeTavily, APIKey: "tvly-bad"},
		{Type: ProviderTypeExa, APIKey: "exa-good"},
	}, nil)
	m.clientCache[""] = hostStatusClient(map[string]struct {
		status int
		body   string
	}{
		"api.tavily.com": {http.StatusUnauthorized, `{"detail":{"error":"Unauthorized"}}`},
		"api.exa.ai":     {http.StatusOK, `{"results":[{"url":"https://go.dev","title":"Go","highlights":["Go"]}]}`},
	})

	resp, provider, err := m.TestSearch(context.Background(), SearchRequest{Query: "golang"})

	require.NoError(t, err)
	require.Equal(t, ProviderTypeExa, provider)
	require.Len(t, resp.Results, 1)
}

func TestManager_TestSearch_NoUsableProviderKeepsMessage(t *testing.T) {
	m := NewManager([]ProviderConfig{{Type: ProviderTypeTavily, APIKey: ""}}, nil)

	_, _, err := m.TestSearch(context.Background(), SearchRequest{Query: "golang"})

	require.EqualError(t, err, "websearch: no available provider")
}
