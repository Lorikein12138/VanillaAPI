package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type detectionTestVisionEncryptor struct{}

func (detectionTestVisionEncryptor) Encrypt(value string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(value)), nil
}

func (detectionTestVisionEncryptor) Decrypt(value string) (string, error) {
	plain, err := base64.StdEncoding.DecodeString(value)
	return string(plain), err
}

type detectionTestVisionAccounts struct {
	detectionQualityTestAccounts
}

func (r detectionTestVisionAccounts) ListAllByGroup(ctx context.Context, id int64) ([]Account, error) {
	return r.ListByGroup(ctx, id)
}

type detectionTestVisionBudget func(context.Context) (func(), error)

func (b detectionTestVisionBudget) Acquire(ctx context.Context, _ time.Duration, _ int, _ time.Time) (func(), error) {
	return b(ctx)
}

func TestChannelDetectionCustomVisionSecretLifecycle(t *testing.T) {
	ctx := t.Context()
	s := newDetectionFixture(t)
	s.vision = channelDetectionVisionReviewer{encryptor: detectionTestVisionEncryptor{}, accounts: detectionTestVisionAccounts{}}
	input := s.cfg
	input.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8:443/v1/chat/completions", Model: "vision"}
	input.VisionAPIKey = "fixture-vision-secret"
	require.NoError(t, s.Save(ctx, input))
	first := s.storage.values[SettingKeyChannelDetectionConfig]
	require.NotContains(t, first, input.VisionAPIKey)
	decoded, err := decodeChannelDetectionConfig(first)
	require.NoError(t, err)
	require.NotEmpty(t, decoded.VisionKeyCiphertext)

	view, err := s.Config(ctx)
	require.NoError(t, err)
	viewJSON, err := json.Marshal(view)
	require.NoError(t, err)
	require.NotContains(t, string(viewJSON), input.VisionAPIKey)
	require.NotContains(t, string(viewJSON), decoded.VisionKeyCiphertext)
	require.Equal(t, &ChannelDetectionVisionConfig{
		BaseURL: "https://8.8.8.8/v1", Model: "vision", Protocol: detectionVisionOpenAI, HasAPIKey: true,
	}, view.VisionReviewer)

	input.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8/", Model: "vision"}
	require.NoError(t, s.Save(ctx, input))
	require.Equal(t, first, s.storage.values[SettingKeyChannelDetectionConfig])
	input.VisionAPIKey = ""
	input.VisionReviewer.BaseURL = "https://1.1.1.1/"
	require.ErrorIs(t, s.Save(ctx, input), errDetectionVisionKey)
	input.VisionReviewer.BaseURL = "https://8.8.8.8/"
	input.VisionReviewer.Protocol = detectionVisionGemini
	require.ErrorIs(t, s.Save(ctx, input), errDetectionVisionKey)
	input.VisionReviewer = nil
	input.IntervalMinutes = 120
	require.NoError(t, s.Save(ctx, input))
	view, err = s.Config(ctx)
	require.NoError(t, err)
	require.True(t, view.VisionReviewer.HasAPIKey)
	input.VisionReviewer = new(ChannelDetectionVisionConfig)
	require.NoError(t, s.Save(ctx, input))
	require.NotContains(t, s.storage.values[SettingKeyChannelDetectionConfig], "vision_key_ciphertext")
}

func TestChannelDetectionCustomVisionRevalidatesWhenEnabled(t *testing.T) {
	ctx := t.Context()
	s := newDetectionFixture(t)
	routes := map[int64][]Account{
		1: {{ID: 10, Credentials: map[string]any{"base_url": "https://1.1.1.1"}}},
	}
	s.vision = channelDetectionVisionReviewer{
		encryptor: detectionTestVisionEncryptor{},
		accounts:  detectionTestVisionAccounts{detectionQualityTestAccounts{groups: routes}},
	}
	input := s.cfg
	input.Enabled = false
	input.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Model: "vision"}
	input.VisionAPIKey = "fixture-vision-secret"
	require.NoError(t, s.Save(ctx, input))

	input.VisionReviewer, input.VisionAPIKey = nil, ""
	input.Enabled = true
	routes[1][0].Credentials["base_url"] = "https://8.8.8.8:9443"
	require.ErrorIs(t, s.Save(ctx, input), errDetectionVisionIsolation)
	after, err := s.Config(ctx)
	require.NoError(t, err)
	require.False(t, after.Enabled)

	routes[1][0].Credentials["base_url"] = "https://1.1.1.1"
	require.NoError(t, s.Save(ctx, input))
	routes[1][0].Credentials["base_url"] = "https://8.8.8.8:9443"
	input.IntervalMinutes = 120
	require.ErrorIs(t, s.Save(ctx, input), errDetectionVisionIsolation)
	input.Enabled = false
	require.NoError(t, s.Save(ctx, input))
	after, err = s.Config(ctx)
	require.NoError(t, err)
	require.False(t, after.Enabled)
	require.True(t, after.VisionReviewer.HasAPIKey)
}

func TestChannelDetectionCustomVisionRejectsKeyInPublicFields(t *testing.T) {
	r := channelDetectionVisionReviewer{encryptor: detectionTestVisionEncryptor{}}
	for _, tc := range []struct {
		baseURL, model, key string
		want                error
	}{
		{"https://8.8.8.8/v1", "fixture-vision-secret", "fixture-vision-secret", errDetectionVisionConfig},
		{"https://8.8.8.8/v1", "prefix-fixture-vision-secret", "fixture-vision-secret", errDetectionVisionConfig},
		{"https://8.8.8.8/path/fixture-key%3Ftail/v1", "vision", "fixture-key?tail", errDetectionVisionURL},
	} {
		_, _, err := r.customTarget(t.Context(), ChannelDetectionVisionConfig{BaseURL: tc.baseURL, Model: tc.model}, tc.key,
			channelDetectionConfigRecord{}, nil)
		require.ErrorIs(t, err, tc.want)
	}
}

func TestChannelDetectionCustomVisionProtocols(t *testing.T) {
	for _, tc := range []struct {
		protocol string
		endpoint string
		path     string
		header   string
		image    string
		reply    string
	}{
		{detectionVisionOpenAI, "https://EXAMPLE.net.:443/relay/v4/chat/completions", "/relay/v4/chat/completions", "Authorization", "messages.0.content.1.image_url.url",
			`{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"}}]}`},
		{detectionVisionOpenAI, "https://example.net/chat/completions", "/chat/completions", "Authorization", "messages.0.content.1.image_url.url",
			`{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"}}]}`},
		{detectionVisionGemini, "https://example.net/relay/v1beta/models/vision:generateContent", "/relay/v1beta/models/vision:generateContent", "x-goog-api-key", "contents.0.parts.1.inlineData.data",
			`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"thought":true,"text":"draft"},{"text":"coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"}]}}]}`},
		{detectionVisionGemini, "https://example.net/v1", "/v1/models/vision:generateContent", "x-goog-api-key", "contents.0.parts.1.inlineData.data",
			`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"}]}}]}`},
		{detectionVisionAnthropic, "https://example.net/relay/v1/messages", "/relay/v1/messages", "x-api-key", "messages.0.content.1.source.data",
			`{"type":"message","stop_reason":"end_turn","content":[{"type":"text","text":"coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"}]}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			selection, _, err := detectionVisionEndpoint(nil, ChannelDetectionVisionConfig{BaseURL: tc.endpoint, Protocol: tc.protocol, Model: "vision"})
			require.NoError(t, err)
			image, _, err := renderDetectionPNG(t.Context(), detectionQualityReviewSVG)
			require.NoError(t, err)
			const apiKey = "fixture-vision-secret"
			encryptor := detectionTestVisionEncryptor{}
			ciphertext, err := encryptor.Encrypt(apiKey)
			require.NoError(t, err)
			r := channelDetectionVisionReviewer{encryptor: encryptor, accounts: detectionTestVisionAccounts{}, upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, tc.path, req.URL.Path)
				require.Equal(t, "example.net", req.URL.Host)
				require.Empty(t, req.URL.RawQuery)
				require.Nil(t, req.GetBody)
				require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
				require.Equal(t, HTTPUpstreamProfilePublicDirect, HTTPUpstreamProfileFromContext(req.Context()))
				require.Equal(t, apiKey, strings.TrimPrefix(req.Header.Get(tc.header), "Bearer "))
				body, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				rawPNG, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(gjson.GetBytes(body, tc.image).String(), "data:image/png;base64,"))
				require.NoError(t, err)
				require.Equal(t, image, rawPNG)
				if tc.protocol == detectionVisionGemini {
					require.Equal(t, "image/png", gjson.GetBytes(body, "contents.0.parts.1.inlineData.mimeType").String())
				}
				if tc.protocol == detectionVisionAnthropic {
					require.Equal(t, "image/png", gjson.GetBytes(body, "messages.0.content.1.source.media_type").String())
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.reply))}, nil
			})}
			result, failure := r.reviewConfigured(t.Context(), selection, ciphertext, nil, detectionQualityReviewSVG, detectionTestCurrent)
			require.Empty(t, failure)
			require.Equal(t, detectionQualityNormal, result.final)
			require.Equal(t, detectionReviewVision, result.source)
			require.NotNil(t, result.score)
			require.Equal(t, 30, result.score.FinalScore)
		})
	}
}

func TestChannelDetectionVisionRequestBudgets(t *testing.T) {
	for _, test := range []struct {
		name, protocol, model, prompt, tokenField string
		maxTokens                                 int
		thinkingLevel                             string
	}{
		{"gemini 4 scoring", detectionVisionGemini, "gemini-4-neon", detectionVisionPrompt, "generationConfig.maxOutputTokens", 8192, "LOW"},
		{"gemini 4 self-test", detectionVisionGemini, "gemini-4-neon", "color challenge", "generationConfig.maxOutputTokens", 1024, ""},
		{"older gemini scoring", detectionVisionGemini, "gemini-3-pro", detectionVisionPrompt, "generationConfig.maxOutputTokens", 8192, ""},
		{"alias pelican", detectionVisionGemini, "gemini-helium", detectionVisionPrompt, "generationConfig.maxOutputTokens", 8192, ""},
		{"alias crocodile", detectionVisionGemini, "gemini-helium", detectionCrocodileVisionPrompt, "generationConfig.maxOutputTokens", 8192, ""},
		{"alias self-test", detectionVisionGemini, "gemini-helium", detectionVisionChallengePrompt, "generationConfig.maxOutputTokens", 1024, ""},
		{"openai compatible scoring", detectionVisionOpenAI, "gemini-4-neon", detectionVisionPrompt, "max_completion_tokens", 256, ""},
		{"anthropic scoring", detectionVisionAnthropic, "gemini-4-neon", detectionVisionPrompt, "max_tokens", 256, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(detectionVisionPayload(detectionVisionTarget{protocol: test.protocol, model: test.model}, []byte("fixture PNG"), test.prompt))
			require.NoError(t, err)
			require.EqualValues(t, test.maxTokens, gjson.GetBytes(body, test.tokenField).Int())
			thinking := gjson.GetBytes(body, "generationConfig.thinkingConfig.thinkingLevel")
			if test.thinkingLevel == "" {
				require.False(t, gjson.GetBytes(body, "generationConfig.thinkingConfig").Exists())
			} else {
				require.Equal(t, test.thinkingLevel, thinking.String())
			}
		})
	}
}

func TestChannelDetectionVisionRejectsAbnormalFinishWithValidObservations(t *testing.T) {
	const observations = "coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"
	for _, test := range []struct {
		protocol, format string
		reasons          []string
	}{
		{detectionVisionOpenAI, `{"choices":[{"finish_reason":"%s","message":{"content":"%s"}}]}`, []string{"length", "content_filter", "tool_calls", ""}},
		{detectionVisionGemini, `{"candidates":[{"finishReason":"%s","content":{"parts":[{"text":"%s"}]}}]}`, []string{"SAFETY", "RECITATION", ""}},
		{detectionVisionAnthropic, `{"type":"message","stop_reason":"%s","content":[{"type":"text","text":"%s"}]}`, []string{"max_tokens", "refusal", "tool_use", ""}},
	} {
		for _, reason := range test.reasons {
			t.Run(test.protocol+"/"+reason, func(t *testing.T) {
				reply := fmt.Sprintf(test.format, reason, observations)
				reviewer := channelDetectionVisionReviewer{upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply))}, nil
				})}
				score, err := reviewer.request(t.Context(), detectionVisionTarget{
					url: "https://example.net", protocol: test.protocol,
				}, []byte("fixture PNG"))
				require.ErrorIs(t, err, errDetectionVisionResponse)
				require.Zero(t, score)
			})
		}
	}
}

func TestChannelDetectionGeminiScoringAndDiagnostics(t *testing.T) {
	const pelican = "coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"
	const crocodile = "coherent,long,tail,pair,joined,pedal,seen,mounted,both,grip"
	reply := func(reason, answer string) string {
		return fmt.Sprintf(`{"candidates":[{"finishReason":%q,"content":{"parts":[{"thought":true,"text":"private-draft"},{"text":%q}]}}]}`, reason, answer)
	}
	for _, tc := range []struct {
		name, body, subject, stage string
	}{
		{"complete stop", reply("STOP", crocodile), detectionCrocodileSubject, ""},
		{"complete limit", reply("MAX_TOKENS", crocodile), detectionCrocodileSubject, ""},
		{"complete legacy", reply("MAX_TOKENS", pelican), "", ""},
		{"partial field", reply("MAX_TOKENS", strings.TrimSuffix(crocodile, "ip")), detectionCrocodileSubject, "unexpected_verdict"},
		{"missing fields", reply("MAX_TOKENS", "coherent,long"), detectionCrocodileSubject, "unexpected_verdict"},
		{"extra field", reply("MAX_TOKENS", crocodile+",private-text"), detectionCrocodileSubject, "unexpected_verdict"},
		{"wrong subject", reply("MAX_TOKENS", pelican), detectionCrocodileSubject, "unexpected_verdict"},
		{"error", `{"error":{"message":"private-error"}}`, "", "provider_error"},
		{"blocked", `{"promptFeedback":{"blockReason":"private-reason"}}`, "", "prompt_blocked"},
		{"no candidate", `{"candidates":[]}`, "", "unexpected_candidates"},
		{"bad reason", reply("private-reason", pelican), "", "unexpected_finish_reason"},
		{"thought only", reply("STOP", " "), "", "no_visible_text"},
		{"limit without text", reply("MAX_TOKENS", ""), "", "max_tokens_no_text"},
		{"non-text", `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"functionCall":{"name":"private-tool"}}]}}]}`, "", "unexpected_part"},
		{"invalid JSON", `{"private":`, "", "invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			original := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			defer slog.SetDefault(original)
			reviewer := channelDetectionVisionReviewer{upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			target := detectionVisionTarget{url: "https://example.net", protocol: detectionVisionGemini, model: "gemini-helium", apiKey: "private-key"}
			score, err := reviewer.request(t.Context(), target, []byte("fixture PNG"), tc.subject)
			if tc.stage == "" {
				require.NoError(t, err)
				require.Equal(t, 30, score.FinalScore)
				require.Empty(t, logs.String())
				return
			}
			require.ErrorIs(t, err, errDetectionVisionResponse)
			require.Zero(t, score)
			var entry map[string]any
			require.NoError(t, json.Unmarshal(logs.Bytes(), &entry))
			require.Equal(t, tc.stage, entry["stage"])
			require.Equal(t, detectionVisionGemini, entry["protocol"])
			require.Equal(t, "channel_detection.invalid_vision_response", entry["msg"])
			require.Len(t, entry, 5) // time, level, msg, protocol and stage only.
			require.NotContains(t, logs.String(), "private")
		})
	}
}

func TestChannelDetectionGeminiChallengeRejectsTokenLimit(t *testing.T) {
	reviewer := channelDetectionVisionReviewer{upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) {
		body := `{"candidates":[{"finishReason":"MAX_TOKENS","content":{"parts":[{"text":"red,blue,green"}]}}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	answer, err := reviewer.requestText(t.Context(), detectionVisionTarget{url: "https://example.net", protocol: detectionVisionGemini}, []byte("fixture PNG"), detectionVisionChallengePrompt)
	require.ErrorIs(t, err, errDetectionVisionResponse)
	require.Empty(t, answer)
}

func TestChannelDetectionCustomVisionRejectsUnsafeURLsAndSharedRoutes(t *testing.T) {
	for _, endpoint := range []string{
		"http://example.net", "https://private-key@example.net", "https://example.net?key=secret",
		"https://example.net/base#secret", "https://127.0.0.1.", "https://100.100.100.200",
		"https://metadata.google.internal", "https://[::ffff:127.0.0.1]", "https://example.net/a/%2F/b",
		"https://example.net/api/../v1",
	} {
		t.Run(endpoint, func(t *testing.T) {
			_, _, err := detectionVisionEndpoint(nil, ChannelDetectionVisionConfig{BaseURL: endpoint, Model: "vision"})
			require.ErrorIs(t, err, errDetectionVisionURL)
		})
	}
	draft := []ChannelDetectionSelection{{GroupID: 1, Model: "under-test"}}
	for _, tt := range []struct {
		name     string
		row      Account
		endpoint string
	}{
		{"same host with a different port", Account{ID: 1, Status: StatusDisabled, Credentials: map[string]any{"base_url": "https://RELAY.example.net.:8443/other"}}, "https://relay.example.net"},
		{"shared credential", Account{ID: 1, Credentials: map[string]any{"access_token": "fixture-vision-secret"}}, "https://relay.example.net"},
		{"default ChatGPT OAuth", Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}, "https://CHATGPT.COM."},
		{"Grok CLI default", Account{ID: 1, Platform: PlatformGrok, Type: AccountTypeOAuth}, "https://cli-chat-proxy.grok.com"},
		{"Bedrock region", Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeBedrock, Credentials: map[string]any{"aws_region": "eu-west-1"}}, "https://bedrock-runtime.eu-west-1.amazonaws.com"},
		{"Vertex region", Account{ID: 1, Platform: PlatformGemini, Type: AccountTypeServiceAccount}, "https://us-central1-aiplatform.googleapis.com"},
		{"alternate protocol", Account{ID: 1, Credentials: map[string]any{"api_base_urls": map[string]any{"anthropic": "https://relay.example.net"}}}, "https://relay.example.net"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := channelDetectionVisionReviewer{
				encryptor: detectionTestVisionEncryptor{},
				accounts:  detectionTestVisionAccounts{detectionQualityTestAccounts{groups: map[int64][]Account{1: {tt.row}}}},
			}
			_, _, err := r.customTarget(t.Context(), ChannelDetectionVisionConfig{BaseURL: tt.endpoint, Model: "vision"},
				"fixture-vision-secret", channelDetectionConfigRecord{}, draft)
			require.ErrorIs(t, err, errDetectionVisionIsolation)
		})
	}
}

func TestChannelDetectionCustomVisionTestReadsPixelsAndRespectsBudget(t *testing.T) {
	s := newDetectionFixture(t)
	var released int
	replyMode := "correct"
	s.vision = channelDetectionVisionReviewer{
		encryptor: detectionTestVisionEncryptor{}, accounts: detectionTestVisionAccounts{},
		customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) {
			if replyMode == "busy" {
				return nil, ErrDetectionVisionBusy
			}
			return func() { released++ }, nil
		}),
		upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			require.NotEqual(t, "busy", replyMode)
			body, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			raw, err := base64.StdEncoding.DecodeString(gjson.GetBytes(body, "contents.0.parts.1.inlineData.data").String())
			require.NoError(t, err)
			image, err := png.Decode(bytes.NewReader(raw))
			require.NoError(t, err)
			palette := map[color.RGBA]string{
				{R: 237, G: 30, B: 38, A: 255}: "red", {R: 24, G: 87, B: 225, A: 255}: "blue",
				{R: 0, G: 168, B: 57, A: 255}: "green", {R: 248, G: 218, B: 19, A: 255}: "yellow",
			}
			answer := make([]string, 8)
			for i := range answer {
				rgba, ok := color.RGBAModel.Convert(image.At(30+60*i, 30)).(color.RGBA)
				require.True(t, ok)
				answer[i] = palette[rgba]
				require.NotEmpty(t, answer[i])
			}
			text := strings.Join(answer, ",")
			if replyMode == "blind" {
				text = "normal"
			}
			reply := `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"` + text + `"}]}}]}`
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply))}, nil
		}),
	}
	input := ChannelDetectionVisionTestInput{
		VisionReviewer: ChannelDetectionVisionInput{
			ChannelDetectionVisionConfig: ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Protocol: detectionVisionGemini, Model: "gemini-4-neon"},
			APIKey:                       "fixture-vision-secret",
		},
		Groups: s.cfg.Groups,
	}
	result, err := s.TestVision(t.Context(), input)
	require.NoError(t, err)
	require.True(t, result.Passed)
	replyMode = "blind"
	result, err = s.TestVision(t.Context(), input)
	require.NoError(t, err)
	require.Equal(t, ChannelDetectionVisionTestResult{Failure: "challenge_mismatch"}, result)
	replyMode = "busy"
	result, err = s.TestVision(t.Context(), input)
	require.NoError(t, err)
	require.Equal(t, ChannelDetectionVisionTestResult{Failure: detectionVisionBusy}, result)
	require.Equal(t, 2, released)
}
