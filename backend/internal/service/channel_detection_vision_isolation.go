package service

import (
	"context"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/xai"
	"golang.org/x/net/idna"
)

func (r channelDetectionVisionReviewer) checkIsolation(ctx context.Context, target detectionVisionTarget, memberships []int64, groups []ChannelDetectionSelection) error {
	if len(groups) == 0 {
		return nil
	}
	if r.accounts == nil {
		return errDetectionVisionConfig
	}
	host := detectionVisionURLHost(target.url)
	if host == "" {
		return errDetectionVisionURL
	}
	list := r.accounts.ListByGroup
	if all, ok := r.accounts.(AccountGroupMembersRepository); ok {
		list = all.ListAllByGroup
	} else if target.accountID == 0 {
		return errDetectionVisionConfig
	}
	for _, group := range groups {
		if slices.Contains(memberships, group.GroupID) {
			return errDetectionVisionIsolation
		}
		candidates, err := list(ctx, group.GroupID)
		if err != nil {
			return errDetectionVisionConfig
		}
		for i := range candidates {
			candidate := &candidates[i]
			if target.accountID != 0 && candidate.ID == target.accountID {
				return errDetectionVisionIsolation
			}
			for _, name := range [...]string{"api_key", "access_token", "refresh_token", "setup_token", "session_token"} {
				if detectionVisionSecretMatches(target.apiKey, strings.TrimSpace(candidate.GetCredential(name))) {
					return errDetectionVisionIsolation
				}
			}
			for _, upstream := range detectionVisionAccountBases(candidate) {
				if detectionVisionURLHost(upstream) == host {
					return errDetectionVisionIsolation
				}
			}
		}
	}
	return nil
}

func normalizedDetectionVisionHost(raw string) string {
	host := strings.TrimRight(strings.ToLower(strings.TrimSpace(raw)), ".")
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	if strings.Contains(host, ":") {
		return ""
	}
	host, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return ""
	}
	return strings.TrimRight(strings.ToLower(host), ".")
}

func detectionVisionURLHost(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return normalizedDetectionVisionHost(parsed.Hostname())
}

func detectionVisionAccountBases(account *Account) []string {
	bases := []string{account.GetCredential("base_url"), account.GetCustomBaseURL()}
	if configured, ok := account.Credentials["api_base_urls"].(map[string]any); ok {
		for _, value := range configured {
			if base, ok := value.(string); ok {
				bases = append(bases, base)
			}
		}
	}
	switch {
	case account.IsOpenAI():
		if account.IsOpenAIOAuthLike() {
			return append(bases, chatgptCodexURL)
		}
		return append(bases, account.GetOpenAIBaseURL())
	case account.IsGrok():
		return append(bases, account.GetGrokBaseURL(), xai.DefaultBaseURL, xai.DefaultCLIBaseURL, xai.DefaultUSEast1BaseURL, xai.DefaultUSWest2BaseURL, xai.DefaultEUWest1BaseURL)
	case account.IsMultiProtocolAPIKey():
		return append(bases, account.GetOpenAIBaseURL(), account.GetAnthropicProtocolBaseURL(),
			account.GetCNProtocolBaseURL(APIProtocolResponses))
	case account.IsVertexServiceAccount():
		return append(bases, "https://"+vertexAPIHost(account.vertexAccountLocation()), "https://"+vertexGlobalHost)
	case account.Type == AccountTypeBedrock:
		return append(bases, BuildBedrockURL(bedrockRuntimeRegion(account), "", false))
	case account.Platform == PlatformGemini:
		return append(bases, account.GetGeminiBaseURL(geminicli.AIStudioBaseURL), geminicli.GeminiCliBaseURL)
	case account.Platform == PlatformAnthropic:
		return append(bases, account.GetBaseURL(), "https://api.anthropic.com")
	case account.Platform == PlatformTypeSafe:
		return append(bases, account.GetTypeSafeBaseURL())
	case account.Platform == PlatformAntigravity:
		return append(bases, antigravity.BaseURLs...)
	default:
		return bases
	}
}
