//go:build unit

package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"net/url"
	"testing"
)

func TestWorkbenchDeliveryOnlyExtendsExactValidatedOrigin(t *testing.T) {
	for _, tc := range []struct {
		base, raw string
		ok        bool
	}{
		{"https://example.net:8443/v1", "https://example.net:8443/clip.mp4?sig=abc", true},
		{"https://example.net:8443/v1", "https://example.net:8444/clip.mp4", false},
		{"https://example.net:8443/v1", "https://other.net:8443/clip.mp4", false},
		{"https://example.net", "http://example.net/clip.mp4", false},
		{"http://example.net", "http://example.net/clip.mp4", true},
		{"http://example.net", "http://other.net/clip.mp4", false},
		{"http://example.net", "http://name@example.net/clip.mp4", false},
		{"http://127.0.0.1:8000", "http://127.0.0.1:8000/x", false},
		{"http://10.0.0.1", "http://10.0.0.1/x", false},
		{"https://cdn.local:8080", "https://cdn.local:8080/x", false},
		{"https://example.net:8443", "https://example.net:8443/x#fragment", false},
		{"https://example.net:8443", "https://other.net/video.mp4", true},
	} {
		ctx := withWorkbenchMediaOrigin(context.Background())
		setWorkbenchMediaOrigin(ctx, tc.base)
		u, err := url.Parse(tc.raw)
		require.NoError(t, err)
		require.Equal(t, tc.ok, workbenchArtifactURL(ctx, u), tc.raw)
		require.Equal(t, workbenchMediaURL(u), workbenchArtifactURL(context.Background(), u))
	}
}
