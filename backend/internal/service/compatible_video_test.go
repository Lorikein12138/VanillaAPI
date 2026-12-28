//go:build unit

package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCompatibleVideoProtocol(t *testing.T) {
	spec, err := parseVideoQuoteSpec(CompatibleVideoCreate, "application/json", []byte(`{"model":"kling-v9","duration":"20","duration_seconds":20,"size":"768p","resolution":"768p","n":2,"count":2,"reference_videos":["https://example.com/reference"]}`))
	require.NoError(t, err)
	require.Equal(t, "kling-v9", spec.Model)
	require.Equal(t, 20, spec.DurationSeconds)
	require.Equal(t, "768p", spec.Resolution)
	require.Equal(t, 2, spec.Count)
	for _, body := range []string{`{"model":"a","duration":3,"duration_seconds":4}`, `{"model":"a","n":0}`, `{"model":"a","resolution":"720p","size":"768p"}`, `{"model":"a","duration":3.5}`, `{"model":"a","n":1,"n":2}`} {
		_, err = parseVideoQuoteSpec(CompatibleVideoCreate, "application/json", []byte(body))
		require.Error(t, err, body)
	}
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://example.test"}}
	require.False(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations))
	a.Extra = map[string]any{"openai_video_generations_enabled": true}
	require.True(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations))
	require.True(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions))
}

func TestCompatibleVideoResponseEvidence(t *testing.T) {
	for _, raw := range []string{
		`{"task_no":"job","task_no":"other","status":"succeeded","output":{"video_url":"https://example.test/out"}}`,
		`{"task_no":"job","status":"running","extra":{"url":"https://example.test/out"}}`,
		`{"task_no":"job","status":"running","output":{"video_url":"https://example.test/out"}}`,
		`{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://example.test/out"},{"url":"https://example.test/out"}]}}`,
	} {
		body, err := canonicalCompatibleVideoJSON([]byte(raw))
		if err == nil {
			_, err = compatibleVideoObservation(body, "job", false)
		}
		require.Error(t, err, raw)
	}
	observation, err := compatibleVideoObservation([]byte(`{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://example.test/1","duration":"5","resolution":"720p"},{"url":"https://example.test/2","duration_seconds":10,"resolution":"768p"}]}}`), "job", false)
	require.NoError(t, err)
	require.Equal(t, 2, observation.Count)
	require.Zero(t, observation.DurationSeconds)
	require.Empty(t, observation.Resolution)
	q := VideoQuote{Endpoint: CompatibleVideoCreate, Input: VideoPricingInput{DurationSeconds: 10, Resolution: "768p", Count: 2, RateMultiplier: 1.5}, Customer: VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: .2}, CustomerSecondPrices: map[string]float64{"720p": .1, "768p": .2}, CompletedOutputs: observation.Outputs, AccountSelection: &VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: .05}, AccountSecondPrices: map[string]float64{"720p": .04}}
	cost, err := q.CustomerCost(2, "", 0)
	require.NoError(t, err)
	require.InDelta(t, 3.75, cost.ActualCost, 1e-8)
	require.InDelta(t, .7, *q.AccountCost(2, "", 0), 1e-8)
	q.CompletedOutputs[0].DurationSeconds = 0
	require.Nil(t, q.AccountCost(2, "", 0))
	pending, err := compatibleVideoObservation([]byte(`{"task_no":"job","status":"running"}`), "job", false)
	require.NoError(t, err)
	require.NoError(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":null}`), []byte(`{"task_no":"job","status":"running"}`), pending, true))
	require.Error(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"completed","payload":{"video_url":"https://example.test/out"}}]}`), []byte(`{"task_no":"job","status":"running"}`), pending, true))
}

func TestCompatibleVideoConnectionGETOnly(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformGrok} {
		t.Run(platform, func(t *testing.T) {
			account := newCodexModelsAPIKeyTestAccount("https://models.example/v1")
			account.Platform = platform
			account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: true}
			calls := 0
			gateway := newCodexModelsAPIKeyTestService(&codexModelsHTTPUpstreamStub{do: func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
				calls++
				require.Equal(t, http.MethodGet, req.Method)
				require.Equal(t, "/v1/models", req.URL.Path)
				return ordinaryModelsUpstreamResponse(`{"data":[{"id":"model-video"}]}`), nil
			}})
			repo := &stubOpenAIAccountRepo{accounts: []Account{*account}}
			svc := &AccountTestService{accountRepo: repo, openaiGatewayService: gateway}
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/account/test", nil)
			require.NoError(t, svc.TestAccountConnection(c, account.ID, "model-video", "", ""))
			require.Contains(t, recorder.Body.String(), "Video generation endpoint was not probed")
			require.Equal(t, 1, calls)
			svc.ProbeOpenAIAPIKeyResponsesSupport(t.Context(), account.ID)
			require.Equal(t, 1, calls)
			// A stale invalid declaration must not fall through to a paid probe.
			repo.accounts[0].Credentials = map[string]any{"base_url": "ftp://invalid.example", "api_key": "mock"}
			invalidRecorder := httptest.NewRecorder()
			invalidContext, _ := gin.CreateTestContext(invalidRecorder)
			invalidContext.Request = httptest.NewRequest(http.MethodPost, "/account/test", nil)
			require.Error(t, svc.TestAccountConnection(invalidContext, account.ID, "model-video", "", ""))
			require.Contains(t, invalidRecorder.Body.String(), "generation endpoint was not probed")
			svc.ProbeOpenAIAPIKeyResponsesSupport(t.Context(), account.ID)
			require.Equal(t, 1, calls)
		})
	}
}
func TestCompatibleVideoBulkSetting(t *testing.T) {
	input := &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Extra: map[string]any{OpenAIVideoGenerationsEnabledKey: true}}
	settings, err := normalizeBulkOpenAISettings(input)
	require.NoError(t, err)
	require.True(t, settings.compatibleVideo)
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://example.test/v1", "openai_capabilities": []string{"chat_completions", "seedance"}}}
	_, err = validateBulkOpenAISettingsTargets(input, settings, map[int64]*Account{1: a})
	require.NoError(t, err)
	require.True(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilitySeedance))
	require.False(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations))
	a.Platform = PlatformGrok
	_, err = validateBulkOpenAISettingsTargets(input, settings, map[int64]*Account{1: a})
	require.NoError(t, err)
	a.Extra = input.Extra
	require.True(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations))
	a.Platform = PlatformGemini
	_, err = validateBulkOpenAISettingsTargets(input, settings, map[int64]*Account{1: a})
	require.Error(t, err)
	input.Extra[OpenAIVideoGenerationsEnabledKey] = "true"
	_, err = normalizeBulkOpenAISettings(input)
	require.Error(t, err)
	require.ErrorIs(t, validateAPIMode(MonitorProviderOpenAI, string(OpenAIEndpointCapabilityVideoGenerations)), ErrChannelMonitorVideoProbeUnsupported)
}

func TestCompatibleVideoReviewEvidence(t *testing.T) {
	t.Run("child-status", func(t *testing.T) {
		for _, body := range []string{
			`{"data":[{"status":"failed","url":"https://example.test/out"}]}`,
			`{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://example.test/1"},{"status":"running","url":"https://example.test/2"}]}}`,
			`{"task_no":"job","status":"succeeded","output":{"video_url":"https://example.test/1","status":"cancelled"}}`,
		} {
			_, err := compatibleVideoObservation([]byte(body), compatibleVideoID([]byte(body)), true)
			require.Error(t, err, body)
		}
		o, err := compatibleVideoObservation([]byte(`{"status":"succeeded","output":{"videos":[{"status":"succeeded","url":"https://example.test/1"},{"status":"failed"}]}}`), "", true)
		require.NoError(t, err)
		require.Equal(t, 1, o.Count)
	})
	t.Run("async-metadata", func(t *testing.T) {
		body := []byte(`{"task_no":"job","status":"succeeded","model_code":"video"}`)
		o, err := compatibleVideoObservation(body, "job", true)
		require.NoError(t, err)
		require.False(t, o.Failed)
		o, err = compatibleVideoObservation(body, "job", false)
		require.NoError(t, err)
		require.True(t, o.Failed)
		for _, raw := range []string{`{"task_no":"job","status":"succeeded","output":null}`, `{"task_no":"job","status":"succeeded","output":{}}`} {
			o, err = compatibleVideoObservation([]byte(raw), "job", true)
			require.NoError(t, err)
			require.False(t, o.Failed)
		}
	})
	t.Run("event-payload", func(t *testing.T) {
		pending := []byte(`{"task_no":"job","status":"running"}`)
		o, err := compatibleVideoObservation(pending, "job", false)
		require.NoError(t, err)
		require.Error(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"completed","payload":"{\"video_url\":\"https://example.test/out\"}"}]}`), pending, o, true))
		require.Error(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"progress","payload":{"message":"see https://example.test/out"}}]}`), pending, o, true))
		require.NoError(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"progress","payload":{"progress":20,"status":"running"}}]}`), pending, o, true))
		done := []byte(`{"task_no":"job","status":"succeeded","output":{"video_url":"https://example.test/out","duration_seconds":10,"resolution":"768p"}}`)
		o, err = compatibleVideoObservation(done, "job", false)
		require.NoError(t, err)
		require.Error(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"completed","payload":{"video_url":"https://example.test/out","duration":5}}]}`), done, o, true))
		require.Error(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"completed","payload":{"status":"failed","video_url":"https://example.test/out"}}]}`), done, o, true))
		require.NoError(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"completed","payload":{"status":"succeeded","video_url":"https://example.test/out","duration":10,"resolution":"768p"}}]}`), done, o, true))
		require.Error(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"completed","payload":{"status":"running","output":{"video_url":"https://example.test/out"}}}]}`), done, o, true))
		require.Error(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"completed","payload":{"duration":5}}]}`), done, o, true))
		require.NoError(t, validateCompatibleVideoSnapshotEvents([]byte(`{"items":[{"event_type":"created","payload":{"status":"pending","duration":20}},{"event_type":"completed","payload":{"video_url":"https://example.test/out"}}]}`), done, o, true))
		safe, err := compatibleVideoPendingMetadata([]byte(`{"task_no":"job","status":"running","progress":20,"warning":"fallback","payload":{"encoded":"opaque"},"output":{"encoded":"opaque"},"data":{"task_no":"job","payload":"encoded"}}`))
		require.NoError(t, err)
		require.JSONEq(t, `{"task_no":"job","status":"running","progress":20,"warning":"fallback","data":{"task_no":"job"}}`, string(safe))
	})
	t.Run("unquoted-resolution", func(t *testing.T) {
		for _, price := range []float64{.02, 0} {
			q := VideoQuote{Endpoint: CompatibleVideoCreate, Input: VideoPricingInput{Count: 1, DurationSeconds: 20, Resolution: "768p", RateMultiplier: 1}, Customer: VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: price}, AccountSelection: &VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: .01}, CompletedOutputs: []VideoOutputSpec{{Resolution: "720p", DurationSeconds: 25}}}
			cost, err := q.CustomerCost(1, "720p", 25)
			require.NoError(t, err)
			require.InDelta(t, price*25, cost.ActualCost, 1e-8)
			require.Nil(t, q.AccountCost(1, "720p", 25))
			q.AccountSecondPrices = map[string]float64{"720p": .1}
			q.ProfitThreshold = new(.5)
			q.AccountMultiplier = 1
			q.ProfitRevenueFactor = 1
			accountCost := q.AccountCost(1, "720p", 25)
			require.NotNil(t, accountCost)
			require.True(t, q.ProfitDeviation(cost.ActualCost, accountCost))
		}
	})
}

func TestCompatibleVideoReviewAccountUpdate(t *testing.T) {
	account := func() *Account {
		return &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://example.test/v1", "api_key": "mock-key"}, Extra: map[string]any{OpenAIVideoGenerationsEnabledKey: true}}
	}
	t.Run("narrow-base", func(t *testing.T) {
		svc := &adminServiceImpl{accountRepo: &longContextBillingRepoStub{account: account()}}
		_, err := svc.UpdateAccount(t.Context(), 1, &UpdateAccountInput{Credentials: map[string]any{"base_url": "ftp://example.test"}})
		require.Error(t, err)
	})
	t.Run("omitted-base", func(t *testing.T) {
		svc := &adminServiceImpl{accountRepo: &longContextBillingRepoStub{account: account()}}
		_, err := svc.UpdateAccount(t.Context(), 1, &UpdateAccountInput{Credentials: map[string]any{"api_key": "mock-other-key"}})
		require.Error(t, err)
	})
	t.Run("type", func(t *testing.T) {
		svc := &adminServiceImpl{accountRepo: &longContextBillingRepoStub{account: account()}}
		_, err := svc.UpdateAccount(t.Context(), 1, &UpdateAccountInput{Type: AccountTypeOAuth})
		require.Error(t, err)
	})
	t.Run("disable", func(t *testing.T) {
		svc := &adminServiceImpl{accountRepo: &longContextBillingRepoStub{account: account()}}
		a, err := svc.UpdateAccount(t.Context(), 1, &UpdateAccountInput{Type: AccountTypeOAuth, Extra: map[string]any{OpenAIVideoGenerationsEnabledKey: false}})
		require.NoError(t, err)
		require.False(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations))
	})
	t.Run("bulk-narrow-base", func(t *testing.T) {
		input := &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Credentials: map[string]any{"base_url": "ftp://example.test"}}
		settings, err := normalizeBulkOpenAISettings(input)
		require.NoError(t, err)
		_, err = validateBulkOpenAISettingsTargets(input, settings, map[int64]*Account{1: account()})
		require.Error(t, err)
		input.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: false}
		settings, err = normalizeBulkOpenAISettings(input)
		require.NoError(t, err)
		_, err = validateBulkOpenAISettingsTargets(input, settings, map[int64]*Account{1: account()})
		require.NoError(t, err)
	})
}

func TestCompatibleVideoPrincipalFingerprint(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
		"api_key":                 "mock-key",
		"header_override_enabled": true,
		"header_overrides":        map[string]any{"x-tenant": "tenant-one"},
	}}
	original := compatibleVideoPrincipal(a)
	require.Len(t, original, 64)
	require.NotContains(t, original, "mock-key")
	a.Credentials["model_mapping"] = map[string]any{"video": "another-model"}
	a.RateMultiplier = new(2.0)
	require.Equal(t, original, compatibleVideoPrincipal(a))
	a.Credentials["api_key"] = "different-key"
	require.NotEqual(t, original, compatibleVideoPrincipal(a))
	a.Credentials["api_key"] = "mock-key"
	a.Credentials["header_overrides"] = map[string]any{"x-tenant": "tenant-two"}
	require.NotEqual(t, original, compatibleVideoPrincipal(a))
	a.Credentials["header_overrides"] = map[string]any{"x-tenant": "tenant-one"}
	require.Equal(t, original, compatibleVideoPrincipal(a))
}

func TestCompatibleVideoLongDurationAnd4K(t *testing.T) {
	for _, resolution := range []string{"4K", "2160p", "3840x2160", "2160x3840"} {
		input, err := parseCompatibleVideoSpec("application/json", []byte(`{"model":"muse-video","duration":180,"size":"`+resolution+`"}`))
		require.NoError(t, err)
		require.Equal(t, "2160p", input.Resolution)
		require.Equal(t, 180, input.DurationSeconds)
	}
}

func TestCompatibleVideoOmittedResolutionQuote(t *testing.T) {
	billing := &BillingService{}
	rule := VideoRequestPriceTier{MinDurationSeconds: 59, MaxDurationSeconds: new(60), PerRequestPrice: new(.25)}
	group := &Group{Platform: PlatformGrok, ModelPricing: []ChannelModelPricing{{Platform: PlatformGrok, Models: []string{"muse"}, BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{rule}}}}
	input := VideoPricingInput{Model: "muse", DurationSeconds: 60}
	price, err := billing.selectVideoPricingForEndpoint(t.Context(), input, group, nil, CompatibleVideoCreate)
	require.NoError(t, err)
	require.Equal(t, .25, price.UnitPrice)
	require.NotNil(t, price.Tier)
	require.Empty(t, price.Tier.Resolution)
	input.DurationSeconds = 0
	_, err = billing.selectVideoPricingForEndpoint(t.Context(), input, group, nil, CompatibleVideoCreate)
	require.ErrorIs(t, err, ErrVideoPriceNotFound)
	input.DurationSeconds = 60
	group.ModelPricing[0].VideoRequestPriceTiers = append(group.ModelPricing[0].VideoRequestPriceTiers, VideoRequestPriceTier{Resolution: "2160p", MinDurationSeconds: 59, MaxDurationSeconds: new(60), PerRequestPrice: new(.5)})
	_, err = billing.selectVideoPricingForEndpoint(t.Context(), input, group, nil, CompatibleVideoCreate)
	require.ErrorIs(t, err, ErrVideoPriceNotFound)
	input.Resolution = "2160p"
	price, err = billing.selectVideoPricingForEndpoint(t.Context(), input, group, nil, CompatibleVideoCreate)
	require.NoError(t, err)
	require.Equal(t, .5, price.UnitPrice)
}

func TestCompatibleVideoCompositeGrokQuoteUsesMappedPrices(t *testing.T) {
	gid := int64(1)
	const original, mapped, upstream = "public-video", "mapped-video", "muse-video"
	group := &Group{ID: gid, Platform: PlatformComposite, RateMultiplier: 2}
	key := &APIKey{GroupID: &gid, Group: group, User: &User{ID: 1}}
	account := &Account{ID: 25, Platform: PlatformGrok, RateMultiplier: new(1.)}
	rule := func(platform string, price float64) ChannelModelPricing {
		return ChannelModelPricing{Platform: platform, Models: []string{upstream}, BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{{MinDurationSeconds: 59, MaxDurationSeconds: new(60), PerRequestPrice: &price}}}
	}
	channel := Channel{ID: 2, Status: StatusActive, GroupIDs: []int64{gid}, BillingModelSource: BillingModelSourceRequested, ModelPricing: []ChannelModelPricing{rule(PlatformGrok, .25), rule(PlatformOpenAI, 5)}, AccountStatsPricingRules: []AccountStatsPricingRule{{AccountIDs: []int64{account.ID}, Pricing: []ChannelModelPricing{rule(PlatformGrok, .1), rule(PlatformOpenAI, 7)}}}}
	channels := newTestChannelService(makeStandardRepo(channel, map[int64]string{gid: PlatformComposite}))
	billing := &BillingService{}
	svc := &OpenAIGatewayService{billingService: billing, channelService: channels, resolver: NewModelPricingResolver(channels, billing)}
	quote, err := svc.resolveVideoQuote(t.Context(), key, account, CompatibleVideoCreate, original, mapped, upstream, "application/json", []byte(`{"model":"muse-video","duration":60,"count":2}`))
	require.NoError(t, err)
	require.Equal(t, upstream, quote.Input.Model)
	require.Equal(t, VideoPricingUnitPerRequest, quote.Customer.Unit)
	require.Equal(t, .25, quote.Customer.UnitPrice)
	require.InDelta(t, 1, quote.ReservedAmount, 1e-9)
	require.NotNil(t, quote.AccountSelection)
	require.Equal(t, "account_rule", quote.AccountSelection.Source)
	require.InDelta(t, .2, *quote.AccountCost(2, "", 0), 1e-9)
	require.False(t, quote.AccountCostUnknown)
}

func TestCompatibleVideoAdvancedSchedulerUsesExplicitCapability(t *testing.T) {
	scheduler := &defaultOpenAIAccountScheduler{}
	account := &Account{Platform: PlatformGrok, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://example.test/v1", "model_mapping": map[string]any{"muse-video": "muse-video"}}, Extra: map[string]any{OpenAIVideoGenerationsEnabledKey: true}}
	ctx := WithCompositeCandidatePlatforms(t.Context(), []string{PlatformOpenAI, PlatformGrok})
	request := OpenAIAccountScheduleRequest{Platform: PlatformOpenAI, RequestedModel: "muse-video", RequiredCapability: OpenAIEndpointCapabilityVideoGenerations}
	ok, reason := scheduler.isAccountRequestCompatibleReason(ctx, account, request)
	require.True(t, ok, reason)
	account.Credentials["model_mapping"] = map[string]any{"other-video": "other-video"}
	ok, reason = scheduler.isAccountRequestCompatibleReason(ctx, account, request)
	require.False(t, ok)
	require.Equal(t, "model_not_supported", reason)
}

func TestCompatibleVideoPoolSchedulingUsesPlatformMapping(t *testing.T) {
	gid := int64(1)
	channel := Channel{ID: 2, Status: StatusActive, GroupIDs: []int64{gid}, ModelMapping: map[string]map[string]string{
		PlatformGrok: {"public-video": "mapped-video"}, PlatformOpenAI: {"public-video": "other-video"},
	}}
	channels := newTestChannelService(makeStandardRepo(channel, map[int64]string{gid: PlatformComposite}))
	svc := &OpenAIGatewayService{channelService: channels}
	scheduler := &defaultOpenAIAccountScheduler{service: svc}
	account := &Account{Status: StatusActive, Schedulable: true, Platform: PlatformGrok, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://mock.test/v1", "model_mapping": map[string]any{"mapped-video": "muse-video"}},
		Extra:       map[string]any{OpenAIVideoGenerationsEnabledKey: true}}
	ctx := svc.withOpenAIVideoSchedulingChannelContext(WithCompositeCandidatePlatforms(t.Context(), []string{PlatformOpenAI, PlatformGrok}), &gid)
	request := OpenAIAccountScheduleRequest{GroupID: &gid, Platform: PlatformOpenAI, RequestedModel: "public-video", RequiredCapability: OpenAIEndpointCapabilityVideoGenerations}
	ok, reason := scheduler.isAccountRequestCompatibleReason(ctx, account, request)
	require.True(t, ok, reason)
	require.Equal(t, "", openAICompatibleAccountEligibilityFailureReasonBeforeProfit(ctx, account, PlatformOpenAI, "public-video", false, OpenAIEndpointCapabilityVideoGenerations))
}

func TestCompatibleVideoProductionResolutionPrices(t *testing.T) {
	for _, resolution := range []string{"360p", "480p", "608p", "720p", "768p", "896p", "960p", "1080p", "1088p", "1280p", "1440p", "2k", "4k"} {
		input, err := parseCompatibleVideoSpec("application/json", []byte(`{"model":"video","duration":5,"resolution":"`+resolution+`"}`))
		require.NoError(t, err, resolution)
		card := &ChannelModelPricing{Platform: PlatformGrok, BillingMode: BillingModeVideo, Intervals: []PricingInterval{{TierLabel: resolution, PerRequestPrice: new(.2)}}}
		price := SelectVideoCardPricing(card, input, PricingSourceChannel)
		require.True(t, price.Matched, resolution)
		require.Equal(t, .2, price.UnitPrice)
	}
	card := &ChannelModelPricing{BillingMode: BillingModeVideo, Intervals: []PricingInterval{{TierLabel: "1440p", PerRequestPrice: new(.2)}, {TierLabel: "2K", PerRequestPrice: new(.3)}, {TierLabel: "4k", PerRequestPrice: new(.4)}}}
	for resolution, want := range map[string]float64{"1440p": .2, "2k": .3, "2160p": .4, "4K": .4} {
		price := SelectVideoCardPricing(card, VideoPricingInput{Resolution: resolution, DurationSeconds: 5}, PricingSourceChannel)
		require.True(t, price.Matched, resolution)
		require.Equal(t, want, price.UnitPrice)
	}
	// Conflicting prices for equivalent 4K aliases must never choose a
	// cheaper one merely because of interval ordering.
	card.Intervals = append(card.Intervals, PricingInterval{TierLabel: "2160p", PerRequestPrice: new(.5)})
	price := SelectVideoCardPricing(card, VideoPricingInput{Resolution: "2160p", DurationSeconds: 5}, PricingSourceChannel)
	require.False(t, price.Matched)
	require.Error(t, ValidateIntervals(card.Intervals, BillingModeVideo))
}

func TestCompatibleVideoExtendedResolutionDoesNotUseNativeFallback(t *testing.T) {
	billing := &BillingService{}
	group := &Group{Platform: PlatformGrok, VideoPrice480P: new(.2)}
	input := VideoPricingInput{Model: "video", Resolution: "2160p", DurationSeconds: 5, Count: 1}
	price, err := billing.selectVideoPricingForEndpoint(t.Context(), input, group, nil, CompatibleVideoCreate)
	require.True(t, err != nil || !price.Explicit)
	group.VideoModelPrices = map[string]map[string]float64{"video": {"2160p": .7}}
	price, err = billing.selectVideoPricingForEndpoint(t.Context(), input, group, nil, CompatibleVideoCreate)
	require.NoError(t, err)
	require.True(t, price.Explicit)
	require.Equal(t, .7, price.UnitPrice)
}

func TestCompatibleVideoCustomResolution(t *testing.T) {
	for _, fields := range []string{`"resolution":704`, `"resolution":"704P"`, `"size":"1256x704"`, `"size":"704 × 1256"`, `"width":704,"height":"1256","resolution":"704"`} {
		t.Run(fields, func(t *testing.T) {
			input, err := parseCompatibleVideoSpec("application/json", []byte(`{"model":"video",`+fields+`}`))
			require.NoError(t, err)
			require.Equal(t, "704p", input.Resolution)
			o, err := compatibleVideoObservation([]byte(`{"status":"succeeded","output":{"video_url":"https://result.test/file",`+fields+`}}`), "", false)
			require.NoError(t, err)
			require.False(t, o.InvalidSpec)
			require.Equal(t, "704p", o.Resolution)
			o, err = compatibleVideoObservation([]byte(`{"status":"succeeded","output":{"video_url":"https://result.test/file"},`+fields+`}`), "", false)
			require.NoError(t, err)
			require.False(t, o.InvalidSpec)
			require.Equal(t, "704p", o.Resolution)
		})
	}
	for _, fields := range []string{`"resolution":0`, `"resolution":1.2`, `"resolution":704.0`, `"resolution":1e3`, `"resolution":"0704p"`, `"resolution":"-1"`, `"resolution":"10pp"`, `"resolution":1000000000`, `"width":704`, `"height":"704p","width":1256`, `"size":"704x0"`, `"resolution":704,"width":928,"height":1536`} {
		_, err := parseCompatibleVideoSpec("application/json", []byte(`{"model":"video",`+fields+`}`))
		require.Error(t, err, fields)
	}
	for _, value := range []string{"704p", "1280x720"} {
		_, ok := lookupNativeVideoBillingResolution(value)
		require.False(t, ok)
	}
	for _, field := range []string{"resolution", "size", "width", "height"} {
		duplicate := `"` + field + `":704,"` + field + `":928`
		_, err := parseCompatibleVideoSpec("application/json", []byte(`{"model":"video",`+duplicate+`}`))
		require.ErrorContains(t, err, "duplicate video field")
		_, err = canonicalCompatibleVideoJSON([]byte(`{"status":"succeeded","output":{"videos":[{"url":"https://result.test/file",` + duplicate + `}]}}`))
		require.Error(t, err)
	}
}

func TestCompatibleVideoCustomPricing(t *testing.T) {
	billing := &BillingService{}
	card := &ChannelModelPricing{BillingMode: BillingModeVideo, PerRequestPrice: new(.01), VideoRequestPriceTiers: []VideoRequestPriceTier{{PerRequestPrice: new(.02), MaxDurationSeconds: new(2)}}}
	for _, resolution := range []string{"672", "704", "928", "1536", "999999999"} {
		card.Intervals = append(card.Intervals, PricingInterval{TierLabel: resolution, PerRequestPrice: new(.3)})
		card.VideoRequestPriceTiers = append(card.VideoRequestPriceTiers, VideoRequestPriceTier{Resolution: resolution + "P", MinDurationSeconds: 2, MaxDurationSeconds: new(5), PerRequestPrice: new(.9)})
	}
	prices := videoSecondPrices(card, "704p")
	for _, resolution := range []string{"672p", "704p", "928p", "1536p", "999999999p"} {
		require.Equal(t, .3, prices[resolution])
		for duration, unit := range map[int]string{2: VideoPricingUnitPerSecond, 3: VideoPricingUnitPerRequest, 5: VideoPricingUnitPerRequest, 6: VideoPricingUnitPerSecond} {
			selection := SelectVideoCardPricing(card, VideoPricingInput{Resolution: resolution, DurationSeconds: duration}, PricingSourceChannel)
			require.True(t, selection.Matched)
			require.Equal(t, unit, selection.Unit)
			require.Greater(t, selection.UnitPrice, .02)
		}
	}
	g := &Group{VideoPrice480P: new(.001)}
	for _, duration := range []int{1, 4, 10} {
		selection, err := billing.selectVideoPricingForEndpoint(t.Context(), VideoPricingInput{Resolution: "888p", Model: "video", DurationSeconds: duration}, g, card, CompatibleVideoCreate)
		require.True(t, err != nil || !selection.Explicit)
	}
	out, _, _ := billing.plazaVideoPricing(t.Context(), g, []videoPricingCandidate{{model: "video", channel: card}}, CompatibleVideoCreate)
	for _, res := range []string{"672p", "704p", "928p", "1536p"} {
		require.Equal(t, .3, videoSecondPrices(out, res)[res])
		require.Equal(t, &VideoRequestPriceTier{Resolution: res, MinDurationSeconds: 2, MaxDurationSeconds: new(5), PerRequestPrice: new(.9)}, matchVideoRequestPriceTier(out.VideoRequestPriceTiers, res, 5))
	}
	_, err := normalizeVideoRequestPriceTiers(BillingModeVideo, []VideoRequestPriceTier{{Resolution: "704p", PerRequestPrice: new(.1)}, {Resolution: "1256x704", PerRequestPrice: new(.1)}})
	require.ErrorContains(t, err, "overlapping")
	require.Error(t, ValidateIntervals([]PricingInterval{{TierLabel: "704", PerRequestPrice: new(.1)}, {TierLabel: "704p", PerRequestPrice: new(.2)}}, BillingModeVideo))
}

func TestCompatibleVideoCustomOmittedResolution(t *testing.T) {
	billing := &BillingService{}
	card := &ChannelModelPricing{BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{
		{PerRequestPrice: new(.1)}, {Resolution: "928p", PerRequestPrice: new(.4)},
	}}
	input := VideoPricingInput{Model: "alias", DurationSeconds: 5}
	_, err := billing.selectVideoPricingForEndpoint(t.Context(), input, nil, card, CompatibleVideoCreate)
	require.ErrorIs(t, err, ErrVideoPriceNotFound)
	card.VideoRequestPriceTiers = card.VideoRequestPriceTiers[:1]
	group := &Group{VideoModelPrices: map[string]map[string]float64{"alias": {"704p": .2}, "other": {"672p": .3}}}
	_, err = billing.selectVideoPricingForEndpoint(t.Context(), input, group, card, CompatibleVideoCreate)
	require.ErrorIs(t, err, ErrVideoPriceNotFound)
	out, _, _ := billing.plazaVideoPricing(t.Context(), group, []videoPricingCandidate{{model: "alias", channel: card}}, CompatibleVideoCreate)
	require.Equal(t, []PricingInterval{{TierLabel: "704p", PerRequestPrice: new(.2)}}, out.Intervals)
}

func TestCompatibleVideoCustomFrozenPrices(t *testing.T) {
	gid := int64(1)
	group := &Group{ID: gid, Platform: PlatformOpenAI, RateMultiplier: 2}
	key := &APIKey{GroupID: &gid, Group: group, User: &User{ID: 1}}
	account := &Account{ID: 25, Platform: PlatformOpenAI, RateMultiplier: new(1.)}
	card := func(price float64) ChannelModelPricing {
		return ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"provider"}, BillingMode: BillingModeVideo, PerRequestPrice: new(.001), Intervals: []PricingInterval{
			{TierLabel: "1256x704", PerRequestPrice: &price}, {TierLabel: "1536", PerRequestPrice: new(price * 2)},
		}}
	}
	channel := Channel{ID: 2, Status: StatusActive, GroupIDs: []int64{gid}, ModelPricing: []ChannelModelPricing{card(.2)}, AccountStatsPricingRules: []AccountStatsPricingRule{{AccountIDs: []int64{account.ID}, Pricing: []ChannelModelPricing{card(.05)}}}}
	channels := newTestChannelService(makeStandardRepo(channel, map[int64]string{gid: PlatformOpenAI}))
	billing := &BillingService{}
	svc := &OpenAIGatewayService{billingService: billing, channelService: channels, resolver: NewModelPricingResolver(channels, billing)}
	q, err := svc.resolveVideoQuote(t.Context(), key, account, CompatibleVideoCreate, "alias", "mapped", "provider", "application/json", []byte(`{"model":"provider","resolution":704,"duration":5}`))
	require.NoError(t, err)
	require.InDelta(t, 2, q.ReservedAmount, 1e-9)
	b, err := json.Marshal(q)
	require.NoError(t, err)
	var restored VideoQuote
	require.NoError(t, json.Unmarshal(b, &restored))
	require.True(t, restored.StrictResolution)
	require.Equal(t, map[string]float64{"704p": .2, "1536p": .4}, restored.CustomerSecondPrices)
	require.Equal(t, map[string]float64{"704p": .05, "1536p": .1}, restored.AccountSecondPrices)
	for _, actual := range []string{"928p", "480p"} {
		_, err = restored.CustomerCost(1, actual, 5)
		require.ErrorIs(t, err, ErrVideoPriceNotFound)
		require.Nil(t, restored.AccountCost(1, actual, 5))
	}
	restored.CompletedOutputs = []VideoOutputSpec{{Resolution: "704p", DurationSeconds: 5}, {Resolution: "1536p", DurationSeconds: 10}}
	for range 8 {
		t.Run("reader", func(t *testing.T) {
			t.Parallel()
			cost, err := restored.CustomerCost(2, "", 0)
			require.NoError(t, err)
			require.InDelta(t, 10, cost.ActualCost, 1e-9)
			accountCost := restored.AccountCost(2, "", 0)
			require.NotNil(t, accountCost)
			require.InDelta(t, 1.25, *accountCost, 1e-9)
		})
	}
}
