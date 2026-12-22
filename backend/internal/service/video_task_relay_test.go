//go:build unit

package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestVideoTaskRelayConfiguredBase(t *testing.T) {
	s := &AudioTaskService{gateway: &OpenAIGatewayService{cfg: &config.Config{}}}
	task := &VideoTask{UpstreamID: "job", Snapshot: AudioTaskSnapshot{Video: &VideoTaskSnapshot{Protocol: VideoProtocolGrok}}}
	for _, base := range []string{"https://relay.example:8443/v1", "https://relay.example/prefix/api/v1", "https://relay.example:8443/prefix/api/v1"} {
		a := &Account{Type: AccountTypeAPIKey, Platform: PlatformGrok, Credentials: map[string]any{"base_url": base}}
		target, err := buildGrokMediaURL(a, s.gateway.cfg, GrokMediaEndpointVideoContent, "job")
		require.NoError(t, err)
		require.True(t, s.validNativeVideoURL(task, a, target), target)
		for _, bad := range []string{base + "/videos/other/content", base + "/x/videos/job/content", "https://wrong.test:8443/v1/videos/job/content", "https://relay.example:8444/v1/videos/job/content", "https://relay.example/v1/videos/job/content"} {
			require.False(t, s.validNativeVideoURL(task, a, bad), bad)
		}
	}
}
