//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMediaRejectsFalseArtifacts(t *testing.T) {
	for _, mode := range []BillingMode{BillingModePerRequest, BillingModeAudio} {
		for _, typ := range []string{"audio/mpeg", "audio/pcm", "application/octet-stream"} {
			for _, invalid := range []string{"upstream error", "Service unavailable\n", "错误", "", "RIFF....WAVE"} {
				r, _ := parseMediaReceipt([]byte(invalid), http.Header{"Content-Type": {typ}, "X-Billable-Seconds": {"2"}}, mode)
				require.Empty(t, r.Binary, typ+" "+invalid)
			}
		}
		for typ, raw := range map[string]string{"audio/wav": string(minimalSilentWAV()), "audio/pcm": strings.Repeat("\x00", 4096), "application/octet-stream": "OggS\x00\x01more"} {
			r, err := parseMediaReceipt([]byte(raw), http.Header{"Content-Type": {typ}, "X-Billable-Seconds": {"2"}}, mode)
			require.NoError(t, err)
			require.Equal(t, []byte(raw), r.Binary)
			b64 := base64.StdEncoding.EncodeToString([]byte(raw))
			r, err = parseMediaReceipt([]byte(`{"billable_seconds":2,"output":{"mime_type":"`+typ+`","b64_json":"`+b64+`"}}`), nil, mode)
			require.NoError(t, err)
			require.Len(t, r.Files, 1)
		}
	}
	for _, invalid := range [][]byte{minimalSilentWAV()[:44], []byte("RIFF....WAVEpayload"), []byte("OggService failed")} {
		r, _ := parseMediaReceipt(invalid, http.Header{"Content-Type": {"application/octet-stream"}}, BillingModePerRequest)
		require.Empty(t, r.Binary)
	}
	for _, mode := range []BillingMode{BillingModePerRequest, BillingModeAudio, BillingModeImage} {
		for _, id := range []string{"", `"task_no":"id",`} {
			r, err := parseMediaReceipt([]byte(`{`+id+`"billable_seconds":2,"data":[{"url":"https://a.example/error","error":"bad"},{"b64_json":"ZXJyb3I="},{"b64_json":"\n"},{"url":"https://a.example/valid"},{"url":"https://a.example/invalid","state":"failed"}]}`), nil, mode)
			require.NoError(t, err)
			require.Equal(t, []mediaFile{{URL: "https://a.example/valid"}}, r.Files)
		}
	}
}

func TestMediaContainerStatesOverrideNestedArtifacts(t *testing.T) {
	for _, tc := range []struct {
		body, id string
		failed   bool
	}{
		{`{"output":{"status":"failed","error":{"message":"failed"},"images":[{"url":"https://files.example/error"}]}}`, "", true},
		{`{"data":{"job":{"id":"j","error":{"message":"failed"}},"outputs":[{"url":"https://files.example/error"}]}}`, "j", true},
		{`{"task":{"id":"t","error":{"message":"failed"}},"output":{"url":"https://files.example/error"}}`, "t", true},
		{`{"result":{"error":"failed"},"data":[{"url":"https://files.example/error"}]}`, "", true},
		{`{"outputs":{"state":"running","audios":[{"url":"https://files.example/error"}]},"task_no":"x"}`, "x", false},
		{`{"data":{"output":{"task_no":"x","status":"queued","images":[{"url":"https://files.example/error"}]}}}`, "x", false},
		{`{"data":{"outputs":{"status":"failed","error":{"code":"task_incomplete","task_no":"x"},"images":[{"url":"https://files.example/error"}]}}}`, "x", false},
		{`{"job":{"id":"j","output":{"state":"processing","outputs":[{"url":"https://files.example/error"}]}}}`, "j", false},
		{`{"status":"succeeded","job":{"id":"j","output":{"state":"failed","data":[{"url":"https://files.example/error"}]}}}`, "j", true},
	} {
		for _, mode := range []BillingMode{BillingModeAudio, BillingModePerRequest, BillingModeImage} {
			r, err := parseMediaReceipt([]byte(tc.body), http.Header{"X-Billable-Seconds": {"1"}}, mode)
			require.NoError(t, err, tc.body)
			require.Empty(t, r.Files, tc.body)
			require.Equal(t, tc.id, r.ID, tc.body)
			require.Equal(t, tc.failed, r.Failed, tc.body)
			require.False(t, r.Unusable, tc.body)
			require.False(t, IsSynchronousImageResult(200, []byte(tc.body)), tc.body)
		}
	}
	for _, body := range []string{
		`{"output":{"status":"completed","images":[{"state":"failed","url":"https://files.example/error"},{"url":"https://files.example/ok"}]}}`,
		`{"data":{"job":{"id":"j","state":"ready"},"outputs":[{"error":{"message":"failed"},"url":"https://files.example/error"},{"url":"https://files.example/ok"}]}}`,
	} {
		r, err := parseMediaReceipt([]byte(body), nil, BillingModeImage)
		require.NoError(t, err)
		require.Equal(t, []mediaFile{{URL: "https://files.example/ok"}}, r.Files)
	}
	for _, body := range []string{`{"task_no":"x","output":{"error":{"code":"task_incomplete","task_no":"y"}}}`, `{"data":{"outputs":{"error":{"task_no":"../x"}}}}`} {
		_, err := parseMediaReceipt([]byte(body), nil, BillingModeImage)
		require.Error(t, err)
	}
}

func TestMediaLegacyImageCannotBillTaskStates(t *testing.T) {
	for _, raw := range []string{`{"status":"running"}`, `{"data":{"state":"queued"}}`, `{"status":"failed","data":[{"url":"https://files.example/error"}]}`, `{"error":{"message":"bad"}}`, `{"task_no":"abc"}`} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}
		_, count, _, err := (&OpenAIGatewayService{}).handleOpenAIImagesNonStreamingResponse(t.Context(), resp, c, &Account{}, &OpenAIImagesRequest{N: 1})
		require.Error(t, err, raw)
		require.Zero(t, count)
		require.Empty(t, rec.Body.String())
	}
}

func TestMediaImageScheduleIsolation(t *testing.T) {
	raw := []byte(`{"model":"custom","prompt":"a"}`)
	g := Group{ID: 1, Platform: PlatformOpenAI, ModelPricing: []ChannelModelPricing{{Models: []string{"custom"}, Platform: PlatformOpenAI, BillingMode: BillingModeImage, PerRequestPrice: new(.4)}}}
	cs := newChannelServiceWithPricings(g.ID, []ChannelModelPricing{{Models: []string{"custom"}, Platform: PlatformOpenAI, BillingMode: BillingModeToken}})
	gw := &OpenAIGatewayService{channelService: cs, resolver: NewModelPricingResolver(cs, newTestBillingServiceForResolver())}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	key := &APIKey{Group: &g, GroupID: &g.ID}
	c.Set("api_key", key)
	native := newOpenAIImageSizeTestAccount(101, 0, "4K")
	native.Extra[openAIImageTasksEnabledKey] = true
	native.Credentials = map[string]any{"api_key": "test", "base_url": "https://files.example"}
	for _, origin := range []string{"stream", "workbench", "custom"} {
		t.Run(origin, func(t *testing.T) {
			key.WorkbenchJobID = ""
			body := raw
			if origin == "stream" {
				body = []byte(`{"model":"gpt-image-1","stream":true}`)
			} else if origin == "workbench" {
				key.WorkbenchJobID = "job"
				body = []byte(`{"model":"gpt-image-1"}`)
			}
			req, err := gw.ParseOpenAIImagesRequest(c, body, &g.ID)
			require.NoError(t, err)
			capability := req.RequiredCapabilityForModel(req.Model)
			require.Equal(t, origin == "custom", native.SupportsOpenAIImageCapability(capability))
			for _, mode := range openAIImageSizeSchedulerModes {
				var accounts []Account
				want := int64(102)
				if origin == "custom" {
					for i := range 12 {
						accounts = append(accounts, newOpenAIImageSizeTestAccount(int64(i+1), 1, "4K"))
					}
					badSize := newOpenAIImageSizeTestAccount(100, 0, "1K")
					badSize.Extra[openAIImageTasksEnabledKey] = true
					badSize.Credentials = native.Credentials
					accounts = append(accounts, badSize)
					want = native.ID
				} else {
					accounts = []Account{native}
				}
				selectAccount := func() (*AccountSelectionResult, error) {
					svc := newOpenAIImageSizeSchedulerTestService(mode, accounts, nil, schedulerTestConcurrencyCache{})
					sel, _, err := svc.SelectAccountWithSchedulerForImages(WithOpenAIImageSizeRouting(t.Context(), "3840x2160"), &g.ID, "", req.Model, nil, capability)
					return sel, err
				}
				_, err = selectAccount()
				require.Error(t, err, mode.name)
				if origin == "custom" {
					account := native
					account.Priority = 10
					accounts = append(accounts, account)
				} else {
					accounts = append(accounts, newOpenAIImageSizeTestAccount(102, 10, "4K"))
				}
				sel, err := selectAccount()
				require.NoError(t, err, mode.name)
				require.Equal(t, want, sel.Account.ID, mode.name)
			}
		})
	}
}

func TestMediaImageGroupInvalidModeOverridesChannel(t *testing.T) {
	g := Group{ID: 1, Platform: PlatformOpenAI, ModelPricing: []ChannelModelPricing{{Models: []string{"custom"}, BillingMode: BillingModeToken}}}
	cs := newChannelServiceWithPricings(g.ID, []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{"custom"}, BillingMode: BillingModeImage, PerRequestPrice: new(.4)}})
	gw := &OpenAIGatewayService{channelService: cs, resolver: NewModelPricingResolver(cs, newTestBillingServiceForResolver())}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	c.Set("api_key", &APIKey{Group: &g, GroupID: &g.ID})
	_, err := gw.ParseOpenAIImagesRequest(c, []byte(`{"model":"custom","prompt":"a"}`), &g.ID)
	require.Error(t, err)
}

func TestMediaImageGroupCardForMappedTokenModel(t *testing.T) {
	groupPrice := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"advertised"}, BillingMode: BillingModeImage, PerRequestPrice: new(.27)}
	g := Group{ID: 10, Platform: PlatformOpenAI, ModelType: "image", AllowImageGeneration: true, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{groupPrice}}
	channelPrice := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"advertised"}, BillingMode: BillingModeToken, InputPrice: new(.01)}
	ch := Channel{ID: 9, Status: StatusActive, GroupIDs: []int64{10}, ModelMapping: map[string]map[string]string{PlatformOpenAI: {"alias": "advertised"}}, ModelPricing: []ChannelModelPricing{channelPrice}, RestrictModels: true, BillingModelSource: BillingModelSourceChannelMapped}
	a := newOpenAIImageSizeTestAccount(11, 1)
	a.Extra[openAIImageTasksEnabledKey] = true
	a.Credentials = map[string]any{"api_key": "test", "has_api_key": true, "base_url": "https://images.example", "model_mapping": map[string]any{"advertised": "wire"}}
	plaza := newPlazaServiceWithBilling([]Channel{ch}, []Group{g}, map[int64]string{10: PlatformOpenAI}, nil)
	plaza.accountRepo = mediaPlazaRepo{&modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {a}}}}
	gw := &OpenAIGatewayService{channelService: plaza.resolver.channelService, resolver: plaza.resolver, billingService: plaza.billingService}
	key := &APIKey{Group: &g, GroupID: &g.ID, UserID: 1}
	for _, name := range []string{"alias", "advertised"} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
		c.Set("api_key", key)
		req, err := gw.ParseOpenAIImagesRequest(c, []byte(`{"model":"`+name+`","prompt":"a"}`), &g.ID)
		require.NoError(t, err)
		require.True(t, req.RequiresImageTasks)
		q, err := gw.QuoteMedia(t.Context(), key, &a, name, req, 0)
		require.NoError(t, err)
		require.Equal(t, .27, q.ReservedAmount)
		require.Equal(t, "wire", q.UpstreamModel)
	}
	groups, err := plaza.ListGroups(t.Context(), false)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.ElementsMatch(t, []string{"alias", "advertised"}, plazaModelNames(groups[0].Models))
	for _, model := range groups[0].Models {
		require.Equal(t, BillingModeImage, model.Pricing.BillingMode)
		require.Equal(t, .27, *model.Pricing.PerRequestPrice)
	}
}

func TestMediaWorkbenchOnlyShowsSynchronousImageRoutes(t *testing.T) {
	g := wbGroup("image", PlatformOpenAI)
	native := wbAccount(PlatformOpenAI)
	native.Extra[openAIImageTasksEnabledKey] = true
	m := PlazaModel{Name: "alias", Platform: PlatformOpenAI}
	require.Empty(t, workbenchProtocol(t.Context(), g, m, "alias", []Account{native}))
	require.Equal(t, "images", workbenchProtocol(t.Context(), g, m, "alias", []Account{native, wbAccount(PlatformOpenAI)}))
}

func TestMediaExplicitCapabilities(t *testing.T) {
	for _, kind := range []string{"audio_speech", "image_tasks"} {
		a := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://one.example/v1", "api_key": "local-test", "openai_capabilities": []string{"chat_completions"}}, Extra: map[string]any{}}
		capability := OpenAIEndpointCapability(kind)
		require.False(t, a.SupportsOpenAIEndpointCapability(capability))
		a.Extra["openai_"+kind+"_enabled"] = true
		require.True(t, a.SupportsOpenAIEndpointCapability(capability))
		a.Type = AccountTypeOAuth
		require.False(t, a.SupportsOpenAIEndpointCapability(capability))
	}
}

func TestMediaChargeUsesFrozenEvidence(t *testing.T) {
	q := VideoQuote{Input: VideoPricingInput{Count: 4, RateMultiplier: 0.5}, Media: &MediaPriceSnapshot{Version: 1, Mode: BillingModeImage, UnitPrice: 2, ReferenceFee: 0.3}}
	actual, err := q.mediaCost(2, 0)
	require.NoError(t, err)
	require.Equal(t, 2.3, actual.ActualCost)
	_, err = q.mediaCost(0, 0)
	require.Error(t, err)
	q.Media.Mode = BillingModeAudio
	q.Media.ReferenceFee = 0
	_, err = q.mediaCost(1, 0)
	require.Error(t, err)
	actual, err = q.mediaCost(1, 1250)
	require.NoError(t, err)
	require.Equal(t, 1.25, actual.ActualCost)
	q.Media.Mode = BillingModePerRequest
	actual, err = q.mediaCost(2, 0)
	require.NoError(t, err)
	require.Equal(t, 1.0, actual.ActualCost)
}

func TestMediaReceipts(t *testing.T) {
	for _, tc := range []struct {
		body   string
		mode   BillingMode
		id     string
		count  int
		ms     int64
		failed bool
	}{
		{`{"task_no":"abc","status":"succeeded","output":{"images":[]}}`, BillingModeImage, "abc", 0, 0, false},
		{`{"error":{"task_no":"foo","code":"task_incomplete"}}`, BillingModeImage, "foo", 0, 0, false},
		{`{"task_no":"z","status":"failed","output":{"image_url":"https://a.example/img"}}`, BillingModeImage, "z", 0, 0, true},
		{`{"data":{"job":{"id":"x"},"outputs":[{"url":"https://files.example/music"}]}}`, BillingModePerRequest, "x", 1, 0, false},
		{`{"status":"completed","usage":{"billable_seconds":3600},"output":{"audio_url":"https://a.example/artifact"}}`, BillingModeAudio, "", 1, 3600000, false},
		{`{"data":[{"url":"https://a.example/a"}],"duration":60,"estimated_cost":32}`, BillingModeAudio, "", 0, 0, false},
		{`{"usage":{"billable_seconds":"3.125"},"data":[{"url":"https://a.example/a"}]}`, BillingModeAudio, "", 1, 3125, false},
		{`{"output":{"image_url":"https://b.example/1","images":[{"url":"https://b.example/1"},{"url":"https://b.example/2"}],"layers":[{"url":"https://b.example/3"}],"preview_url":"https://b.example/4"}}`, BillingModeImage, "", 2, 0, false},
	} {
		r, err := parseMediaReceipt([]byte(tc.body), http.Header{}, tc.mode)
		require.NoError(t, err, tc.body)
		require.Equal(t, tc.id, r.ID, tc.body)
		require.Equal(t, tc.count, len(r.Files), tc.body)
		require.Equal(t, tc.ms, r.DurationMS, tc.body)
		require.Equal(t, tc.failed, r.Failed, tc.body)
	}
	for _, body := range []string{`{"task_no":"../x"}`, `{"task_no":"a","job":{"id":"b"}}`, `{"task_no":"a","task_no":"b"}`, `{"usage":{"billable_seconds":1.1234}}`, `{"usage":{"billable_seconds":2,"billable_duration_ms":1}}`} {
		_, err := parseMediaReceipt([]byte(body), nil, BillingModeAudio)
		require.Error(t, err, body)
	}
}

func TestMediaImageReferenceURLs(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/images/edits", nil)
	req, err := (&OpenAIGatewayService{}).ParseOpenAIImagesRequest(c, []byte(`{"model":"gpt-image-1","prompt":"light","reference_images":["https://files.example/x.png",{"image_url":"https://files.example/y.png"}]}`))
	require.NoError(t, err)
	require.Equal(t, 2, req.referenceImageCount())
	require.Contains(t, string(req.ModerationBody()), "https://files.example/y.png")
}

func TestMediaRejectsControlFields(t *testing.T) {
	s := &OpenAIGatewayService{}
	for _, field := range []string{"billable_seconds", "billable_duration_ms", "usage", "billing", "task_no", "task_id", "job", "webhook_url", "poll_url"} {
		_, _, _, err := s.ResolveSpeechInput([]byte(`{"model":"demo","input":"hello","options":[{"` + field + `":2}]}`))
		require.Error(t, err, field)
	}
	_, _, _, err := s.ResolveSpeechInput([]byte(`{"model":"demo","lyrics":"song","styles":["jazz"],"options":{"tempo":120},"wait":true,"format":"wav","response_format":"sync"}`))
	require.NoError(t, err)
}

func TestMediaExcludesErrorPagesAndPreviews(t *testing.T) {
	_, err := parseMediaReceipt([]byte("<html>unavailable</html>"), http.Header{"Content-Type": {"audio/mpeg"}}, BillingModePerRequest)
	require.Error(t, err)
	r, err := parseMediaReceipt([]byte(`{"output":{"svg_url":"https://files.example/vector","preview_image_url":"https://files.example/preview"}}`), nil, BillingModeImage)
	require.NoError(t, err)
	require.Equal(t, []mediaFile{{URL: "https://files.example/vector"}}, r.Files)
}

func TestMediaBulkSettings(t *testing.T) {
	input := &BulkUpdateAccountsInput{AccountIDs: []int64{8}, Extra: map[string]any{"openai_audio_speech_enabled": true, "openai_image_tasks_enabled": true}}
	settings, err := normalizeBulkOpenAISettings(input)
	require.NoError(t, err)
	require.True(t, settings.any())
	a := &Account{ID: 8, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Credentials: map[string]any{"base_url": "https://files.example/v1"}}
	accounts := map[int64]*Account{8: a}
	_, err = validateBulkOpenAISettingsTargets(input, settings, accounts)
	require.NoError(t, err)
	a.Type = AccountTypeOAuth
	_, err = validateBulkOpenAISettingsTargets(input, settings, accounts)
	require.Error(t, err)
	a.Type = AccountTypeAPIKey
	a.Credentials["base_url"] = "https://files.example/?key=bad"
	_, err = validateBulkOpenAISettingsTargets(input, settings, accounts)
	require.Error(t, err)
	input.Extra["openai_audio_speech_enabled"] = "enabled"
	_, err = normalizeBulkOpenAISettings(input)
	require.Error(t, err)
}

func TestMediaMappingParity(t *testing.T) {
	for _, mode := range []BillingMode{BillingModeAudio, BillingModeImage, BillingModePerRequest} {
		for _, source := range []string{BillingModelSourceChannelMapped, BillingModelSourceRequested, BillingModelSourceUpstream} {
			target := "advertised"
			if source == BillingModelSourceRequested {
				target = "alias"
			}
			if source == BillingModelSourceUpstream {
				target = "wire"
			}
			a := Account{ID: 1, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Platform: PlatformOpenAI, Credentials: map[string]any{"base_url": "https://a.example", "api_key": "test", "has_api_key": true, "model_mapping": map[string]any{"advertised": "wire"}}, Extra: map[string]any{"openai_audio_speech_enabled": true, "openai_image_tasks_enabled": true}}
			g := Group{ID: 10, Platform: PlatformOpenAI, RateMultiplier: 1, AllowImageGeneration: true, ModelType: "audio"}
			var img *OpenAIImagesRequest
			if mode == BillingModeImage {
				g.ModelType = "image"
				img = &OpenAIImagesRequest{N: 1}
			}
			price := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{target}, BillingMode: mode, AudioSecondPrice: new(0.5), PerRequestPrice: new(0.5)}
			ch := Channel{ID: 9, Status: StatusActive, GroupIDs: []int64{10}, ModelMapping: map[string]map[string]string{"openai": {"alias": "advertised"}}, ModelPricing: []ChannelModelPricing{price}, RestrictModels: true, BillingModelSource: source}
			plaza := newPlazaServiceWithBilling([]Channel{ch}, []Group{g}, map[int64]string{10: PlatformOpenAI}, nil)
			gateway := &OpenAIGatewayService{resolver: plaza.resolver, channelService: plaza.resolver.channelService, billingService: plaza.billingService}
			ctx := context.Background()
			key := &APIKey{ID: 2, GroupID: &g.ID, Group: &g, UserID: 1}
			q, err := gateway.QuoteMedia(ctx, key, &a, "alias", img, 5000)
			require.NoError(t, err, "%s %s", mode, source)
			require.Equal(t, target, q.Input.Model)
			require.Equal(t, "wire", q.UpstreamModel)
			require.Equal(t, "alias", q.OriginalModel)
			require.Equal(t, "advertised", q.ChannelMappedModel)
			members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {a}}}
			plaza.accountRepo = mediaPlazaRepo{members}
			groups, err := plaza.ListGroups(ctx, false)
			require.NoError(t, err)
			require.Len(t, groups, 1, "%s %s", mode, source)
			require.Contains(t, plazaModelNames(groups[0].Models), "alias")
			if source == BillingModelSourceChannelMapped {
				require.Contains(t, plazaModelNames(groups[0].Models), "advertised")
			}
			for _, bad := range []string{"disabled", "unsupported"} {
				b := a
				if bad == "disabled" {
					b.Schedulable = false
				} else {
					b.Extra = nil
				}
				members.accountsByGroup[10] = []Account{b}
				groups, err = plaza.ListGroups(ctx, false)
				require.NoError(t, err)
				require.Empty(t, groups, bad)
			}
		}
	}
}

type mediaPlazaRepo struct{ *modelPlazaMembersRepoStub }

func (r mediaPlazaRepo) ListPlazaModelMembers(ctx context.Context, ids []int64) (map[int64][]Account, error) {
	return r.accountsByGroup, nil
}

func TestMediaImageInputControlInjection(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	for _, body := range []string{`{"model":"gpt-image-1","options":{"job":{"id":"other"}}}`, `{"model":"gpt-image-1","model":"untrusted"}`, `{"model":"gpt-image-1","task_no":"another"}`} {
		_, err := (&OpenAIGatewayService{}).ParseOpenAIImagesRequest(c, []byte(body))
		require.Error(t, err)
	}
}

func TestMediaPricingWithoutVideoReference(t *testing.T) {
	p := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"voice"}, BillingMode: BillingModeAudio, AudioSecondPrice: new(.12)}
	require.NoError(t, validatePricingBillingMode([]ChannelModelPricing{p}))
	_, err := calculateAudioDurationCost(&p, 1000, true, 1)
	require.Error(t, err)
}
func TestMediaImageGroupOverrideAndProfit(t *testing.T) {
	p := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"art"}, BillingMode: BillingModeImage, PerRequestPrice: new(.4), Intervals: []PricingInterval{{TierLabel: "4K", PerRequestPrice: new(.65)}}, FreeReferenceImages: new(1), ExcessImagePrice: new(.05)}
	g := Group{ID: 1, Platform: PlatformOpenAI, RateMultiplier: 1, AllowImageGeneration: true, ImagePrice4K: new(.5)}
	a := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, RateMultiplier: new(.8), Credentials: map[string]any{"api_key": "test", "base_url": "https://image.example"}, Extra: map[string]any{"openai_image_tasks_enabled": true}}
	key := &APIKey{Group: &g, GroupID: &g.ID, UserID: 1}
	cs := newChannelServiceWithPricings(g.ID, []ChannelModelPricing{p})
	bs := newTestBillingServiceForResolver()
	gateway := &OpenAIGatewayService{channelService: cs, resolver: NewModelPricingResolver(cs, bs), billingService: bs}
	input := &OpenAIImagesRequest{N: 2, SizeTier: "4K", InputImageURLs: []string{"u1", "u2"}}
	q, err := gateway.QuoteMedia(t.Context(), key, a, "art", input, 0)
	require.NoError(t, err)
	require.InDelta(t, 1.05, q.ReservedAmount, 1e-8)
	require.InDelta(t, .65, q.Media.StatsUnitPrice, 1e-8)
	g.ProfitControlEnabled = true
	_, err = gateway.QuoteMedia(t.Context(), key, a, "art", input, 0)
	require.Error(t, err)
}

func TestMediaPlazaRejectsUnfundedRoutes(t *testing.T) {
	price := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"speech"}, BillingMode: BillingModeAudio, AudioSecondPrice: new(.2)}
	g := Group{ID: 3, Platform: PlatformOpenAI, ModelType: "audio", RateMultiplier: .1, ProfitControlEnabled: true, ProfitMinMargin: .2}
	a := Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, RateMultiplier: new(.2), Credentials: map[string]any{"base_url": "https://files.example/v1", "has_api_key": true}, Extra: map[string]any{"openai_audio_speech_enabled": true}}
	svc := newPlazaServiceWithBilling([]Channel{{ID: 2, Status: StatusActive, GroupIDs: []int64{3}, ModelPricing: []ChannelModelPricing{price}}}, []Group{g}, map[int64]string{3: PlatformOpenAI}, nil)
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{3: {a}}}
	svc.accountRepo = mediaPlazaRepo{members}
	models, err := svc.ListGroups(t.Context(), false)
	require.NoError(t, err)
	require.Empty(t, models)
	models, err = svc.ListGroupsWithRates(t.Context(), false, map[int64]float64{3: .3})
	require.NoError(t, err)
	require.Len(t, models, 1)
	*a.RateMultiplier = .05
	models, err = svc.ListGroups(t.Context(), false)
	require.NoError(t, err)
	require.Len(t, models, 1)
	a.Credentials["has_api_key"] = false
	models, err = svc.ListGroups(t.Context(), false)
	require.NoError(t, err)
	require.Empty(t, models)
}
