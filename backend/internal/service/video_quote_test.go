//go:build unit

package service

import (
	"bytes"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/xai"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVideoQuoteStrictRequestSpec(t *testing.T) {
	for _, tc := range []struct {
		body       string
		duration   int
		resolution string
		invalid    bool
	}{
		{`{"model":"grok-imagine-video"}`, 8, "480p", false},
		{`{"duration":5,"resolution":"720p","n":1}`, 5, "720p", false},
		{`{"duration":0}`, 0, "", true},
		{`{"duration":-1}`, 0, "", true},
		{`{"duration":5.5}`, 0, "", true},
		{`{"duration":"5"}`, 0, "", true},
		{`{"duration":16}`, 0, "", true},
		{`{"resolution":"crazy"}`, 0, "", true},
		{`{"duration":5,"resolution":"4k"}`, 0, "", true},
		{`{"duration":5,"resolution":"2k"}`, 0, "", true},
		{`{"duration":5,"resolution":"1088p"}`, 0, "", true},
		{`{"duration":5,"duration":10}`, 0, "", true},
		{`{"n":2}`, 0, "", true},
	} {
		spec, err := parseVideoQuoteSpec(GrokMediaEndpointVideosGenerations, "application/json", []byte(tc.body))
		if tc.invalid {
			require.Error(t, err, tc.body)
			continue
		}
		require.NoError(t, err, tc.body)
		require.Equal(t, tc.duration, spec.DurationSeconds)
		require.Equal(t, tc.resolution, spec.Resolution)
	}
	_, err := parseVideoQuoteSpec(SeedanceEndpointCreate, "application/json", []byte(`{"model":"seedance"}`))
	require.Error(t, err)
}

func TestVideoQuoteFrozenCost(t *testing.T) {
	q := VideoQuote{Input: VideoPricingInput{Count: 1, DurationSeconds: 8, Resolution: "720p", RateMultiplier: 2},
		Customer: VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerRequest, UnitPrice: .25, HasRequestTiers: true},
	}
	cost, err := q.CustomerCost(1, "480p", 3)
	require.NoError(t, err)
	require.Equal(t, .25, cost.TotalCost)
	require.Equal(t, .5, cost.ActualCost)
	q.Customer.Unit = VideoPricingUnitPerSecond
	cost, err = q.CustomerCost(1, "480p", 3)
	require.NoError(t, err)
	require.Equal(t, .75, cost.TotalCost)
}

func TestVideoQuoteMultipartRequestSpec(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	require.NoError(t, writer.WriteField("duration", "6"))
	require.NoError(t, writer.WriteField("resolution", "720p"))
	require.NoError(t, writer.Close())
	spec, err := parseVideoQuoteSpec(GrokMediaEndpointVideosEdits, writer.FormDataContentType(), body.Bytes())
	require.NoError(t, err)
	require.Equal(t, 6, spec.DurationSeconds)
	require.Equal(t, "720p", spec.Resolution)
}

func TestVideoQuoteMappedForwardAdmission(t *testing.T) {
	t.Setenv(xai.EnvAllowUnsafeURLOverrides, "true")
	groupID := int64(12)
	group := &Group{ID: groupID, Platform: PlatformGrok, RateMultiplier: 2}
	channel := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{groupID}, BillingModelSource: BillingModelSourceUpstream, ModelMapping: map[string]map[string]string{PlatformGrok: {"grok-imagine-video": "channel-v"}}, ModelPricing: []ChannelModelPricing{
		videoResolverCard(PlatformGrok, "mapping-a", .5, nil),
		videoResolverCard(PlatformGrok, "mapping-b", .8, nil),
	}}
	channelService := newTestChannelService(makeStandardRepo(channel, map[int64]string{groupID: PlatformGrok}))
	billing := &BillingService{}
	svc := &OpenAIGatewayService{billingService: billing, channelService: channelService, resolver: NewModelPricingResolver(channelService, billing)}
	body := []byte(`{"model":"grok-imagine-video","duration":5,"resolution":"720p"}`)
	for _, tc := range []struct {
		model string
		price float64
		deny  bool
	}{
		{"mapping-a", .5, false}, {"mapping-b", .8, true},
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/generations", bytes.NewReader(body))
		c.Set("api_key", &APIKey{GroupID: &groupID, Group: group})
		account := &Account{ID: 10, Platform: PlatformGrok, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "test", "base_url": "https://xai.test/v1", "model_mapping": map[string]any{"channel-v": tc.model}}}
		upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"request_id":"video-1"}`))}}
		svc.httpUpstream = upstream
		var accepted *VideoQuote
		denied := errors.New("balance gate")
		ctx := WithVideoQuoteAdmission(t.Context(), func(q *VideoQuote) error {
			require.NotNil(t, q)
			require.Equal(t, tc.model, q.UpstreamModel)
			require.Equal(t, "channel-v", q.ChannelMappedModel)
			require.Equal(t, tc.model, q.Input.Model)
			require.Equal(t, tc.price, q.Customer.UnitPrice)
			require.Equal(t, tc.price*2, q.ReservedAmount)
			require.Nil(t, upstream.lastReq)
			accepted = q
			if tc.deny {
				return denied
			}
			return nil
		})
		result, err := svc.ForwardGrokMedia(ctx, c, account, GrokMediaEndpointVideosGenerations, "", body, "application/json")
		if tc.deny {
			require.ErrorIs(t, err, denied)
			require.Nil(t, upstream.lastReq)
			continue
		}
		require.NoError(t, err)
		require.Same(t, accepted, result.VideoQuote)
		require.Equal(t, 200, result.VideoResponseStatus)
		require.False(t, c.Writer.Written())
		require.Contains(t, string(upstream.lastBody), tc.model)
	}
}

func TestVideoQuoteAccountProfit(t *testing.T) {
	group := &Group{ProfitMinMargin: .2}
	q := &VideoQuote{Input: VideoPricingInput{DurationSeconds: 5, Count: 1, Resolution: "720p"}, AccountMultiplier: 2, QuotedAmount: 1, ReservedAmount: 1, OutputBounds: videoOutputBounds(GrokMediaEndpointVideosGenerations), AccountSelection: &VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerRequest, UnitPrice: .4}}
	account := &Account{RateMultiplier: new(2.)}
	require.NoError(t, q.checkProfit(group, account))
	q.AccountSelection.UnitPrice = .4001
	require.ErrorAs(t, q.checkProfit(group, account), new(*VideoProfitVetoError))
	q.AccountSelection = nil
	require.ErrorAs(t, q.checkProfit(group, account), new(*VideoProfitVetoError))
	q.AccountSelection = &VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: .025}
	q.AccountSecondPrices = map[string]float64{}
	for _, r := range videoQuoteResolutions {
		q.AccountSecondPrices[r] = .025
	}
	require.NoError(t, q.checkProfit(group, account))
	require.InDelta(t, .5, *q.AccountCost(1, "1080p", 20), 1e-10)
	q.AccountSecondPrices["1080p"] = .03
	require.ErrorAs(t, q.checkProfit(group, account), new(*VideoProfitVetoError))
}

func TestVideoQuoteInflightEstimate(t *testing.T) {
	gid := int64(1)
	group := &Group{ID: gid, Platform: PlatformGrok, RateMultiplier: 8, VideoRateIndependent: true, VideoRateMultiplier: 2}
	key := &APIKey{Group: group, GroupID: &gid, User: &User{ID: 1}}
	d := inflightEstimateDeps{billing: &BillingService{}}
	req := InflightEstimateRequest{Model: "test-video", Kind: InflightEstimateVideo, Units: 1, VideoDurationSeconds: 6, VideoResolution: "720p"}
	group.ModelPricing = []ChannelModelPricing{{Platform: PlatformGrok, Models: []string{"test-video"}, BillingMode: BillingModeVideo, PerRequestPrice: new(.25)}}
	cost, ok := d.estimate(t.Context(), key, req)
	require.True(t, ok)
	require.Equal(t, 3., cost)
	group.ModelPricing = []ChannelModelPricing{videoResolverCard(PlatformGrok, "test-video", .25, nil)}
	cost, ok = d.estimate(t.Context(), key, req)
	require.True(t, ok)
	require.Equal(t, .5, cost)
	group.ModelPricing[0].VideoRequestPriceTiers[0].PerRequestPrice = new(0.)
	cost, ok = d.estimate(t.Context(), key, req)
	require.True(t, ok)
	require.Zero(t, cost)
	group.ModelPricing = nil
	channel := Channel{ID: 2, Status: StatusActive, GroupIDs: []int64{gid}, ModelPricing: []ChannelModelPricing{{Platform: PlatformGrok, Models: []string{"test-video"}, BillingMode: BillingModePerRequest, PerRequestPrice: new(.25)}}}
	d.resolver = NewModelPricingResolver(newTestChannelService(makeStandardRepo(channel, map[int64]string{gid: PlatformGrok})), d.billing)
	cost, ok = d.estimate(t.Context(), key, req)
	require.True(t, ok)
	require.Equal(t, .5, cost)
}

func TestVideoQuoteAccountRulePrecedence(t *testing.T) {
	gid := int64(1)
	group := &Group{ID: gid, Platform: PlatformGrok, RateMultiplier: 2, ModelPricing: []ChannelModelPricing{{Platform: PlatformGrok, Models: []string{"v"}, BillingMode: BillingModeVideo, PerRequestPrice: new(.15)}}}
	key := &APIKey{GroupID: &gid, Group: group, User: &User{ID: 1}}
	account := &Account{ID: 25, Platform: PlatformGrok, RateMultiplier: new(1.)}
	channel := Channel{ID: 2, Status: StatusActive, GroupIDs: []int64{gid}, BillingModelSource: BillingModelSourceRequested, ModelPricing: []ChannelModelPricing{videoResolverCard(PlatformGrok, "actual-v", .3, nil)}, AccountStatsPricingRules: []AccountStatsPricingRule{
		{SortOrder: 20, AccountIDs: []int64{account.ID}, Pricing: []ChannelModelPricing{videoResolverCard(PlatformGrok, "actual-v", .2, nil)}},
		{SortOrder: 10, GroupIDs: []int64{gid}, Pricing: []ChannelModelPricing{videoResolverCard(PlatformGrok, "actual-v", 0, nil)}},
	}}
	channels := newTestChannelService(makeStandardRepo(channel, map[int64]string{gid: PlatformGrok}))
	billing := &BillingService{}
	s := &OpenAIGatewayService{billingService: billing, channelService: channels, resolver: NewModelPricingResolver(channels, billing)}
	quote, err := s.resolveVideoQuote(t.Context(), key, account, GrokMediaEndpointVideosGenerations, "v", "v", "actual-v", "application/json", []byte(`{"duration":6,"resolution":"720p","model":"actual-v"}`))
	require.NoError(t, err)
	require.NotNil(t, quote)
	require.Nil(t, quote.Customer.Tier)
	require.Equal(t, VideoPricingUnitPerSecond, quote.Customer.Unit)
	require.Equal(t, "account_rule", quote.AccountSelection.Source)
	require.Zero(t, *quote.AccountCost(1, "1080p", 18))
	require.InDelta(t, 1.8, quote.QuotedAmount, 1e-10)
	require.InDelta(t, 4.5, quote.ReservedAmount, 1e-10)
	require.False(t, quote.AccountCostUnknown)
}

func TestVideoQuoteSeedanceForwardAdmission(t *testing.T) {
	body := []byte(`{"model":"video","content":[{"type":"text","text":"waves"}],"duration":5,"resolution":"720p","generate_audio":true}`)
	groupID := int64(19)
	group := &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{videoResolverCard(PlatformOpenAI, "ep-seedance", .6, nil)}}
	key := &APIKey{GroupID: &groupID, Group: group}
	account := seedanceTestAccount()
	billing := &BillingService{}
	svc := &OpenAIGatewayService{billingService: billing, resolver: NewModelPricingResolver(nil, billing)}
	upstream := &grokMediaContentUpstreamStub{response: grokMediaContentStatusResponse(`{"id":"task-1"}`)}
	svc.httpUpstream = upstream
	c, w := grokMediaContentTestContext(http.MethodPost, "/api/v3/contents/generations/tasks", nil)
	c.Set("api_key", key)
	ctx := WithVideoQuoteAdmission(t.Context(), func(q *VideoQuote) error {
		require.NotNil(t, q)
		require.Equal(t, "ep-seedance", q.Input.Model)
		require.Equal(t, .6, q.ReservedAmount)
		require.Nil(t, upstream.request)
		return nil
	})
	result, err := svc.ForwardSeedance(ctx, c, account, SeedanceEndpointCreate, "", body)
	require.NoError(t, err)
	require.NotNil(t, result.VideoQuote)
	require.False(t, result.AudioGeneration)
	require.True(t, result.VideoQuote.AccountCostUnknown)
	require.Equal(t, "seedance:task-1", result.ResponseID)
	require.Empty(t, w.Body.String())
	require.JSONEq(t, `{"id":"task-1"}`, string(result.VideoResponseBody))
	forwarded, err := io.ReadAll(upstream.request.Body)
	require.NoError(t, err)
	require.Contains(t, string(forwarded), `"ep-seedance"`)
	require.Contains(t, string(forwarded), `"generate_audio":true`)
}

func TestVideoQuoteLegacyWireModelCannotBypassTier(t *testing.T) {
	t.Setenv(xai.EnvAllowUnsafeURLOverrides, "true")
	gid := int64(12)
	group := &Group{ID: gid, Platform: PlatformGrok, RateMultiplier: 2, ModelPricing: []ChannelModelPricing{videoResolverCard(PlatformGrok, "wire-a", 0, new(5))}}
	channel := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{gid}, BillingModelSource: BillingModelSourceUpstream, ModelMapping: map[string]map[string]string{PlatformGrok: {"requested": "mapped-b"}}}
	channels := newTestChannelService(makeStandardRepo(channel, map[int64]string{gid: PlatformGrok}))
	billing := &BillingService{}
	svc := &OpenAIGatewayService{billingService: billing, channelService: channels, resolver: NewModelPricingResolver(channels, billing)}
	account := &Account{ID: 1, Platform: PlatformGrok, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "test", "base_url": "https://xai.test/v1", "model_mapping": map[string]any{"requested": "wire-a", "mapped-b": "mapped-b"}}}
	for _, duration := range []string{"5", "6"} {
		body := []byte(`{"model":"requested","duration":` + duration + `,"resolution":"720p"}`)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/generations", bytes.NewReader(body))
		c.Set("api_key", &APIKey{GroupID: &gid, Group: group})
		upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"request_id":"video-task"}`))}}
		svc.httpUpstream = upstream
		ctx := WithVideoQuoteAdmission(t.Context(), func(q *VideoQuote) error {
			require.NotNil(t, q)
			require.Equal(t, "wire-a", q.UpstreamModel)
			require.Equal(t, "wire-a", q.Input.Model)
			require.Zero(t, q.ReservedAmount)
			return nil
		})
		result, err := svc.ForwardGrokMedia(ctx, c, account, GrokMediaEndpointVideosGenerations, "", body, "application/json")
		if duration == "6" {
			require.ErrorIs(t, err, ErrVideoPriceNotFound)
			require.Nil(t, upstream.lastReq)
		} else {
			require.NoError(t, err)
			require.NotNil(t, result.VideoQuote)
			require.Contains(t, string(upstream.lastBody), `"wire-a"`)
		}
	}
}

func TestVideoQuotePerSecondReservationAndProfitDeviation(t *testing.T) {
	q := &VideoQuote{
		Input:                VideoPricingInput{Resolution: "720p", DurationSeconds: 5, Count: 1, RateMultiplier: 1},
		Customer:             VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: .1},
		CustomerSecondPrices: map[string]float64{"720p": .1, "1080p": .2},
		OutputBounds:         VideoOutputBounds{MaxDurationSeconds: 15, Resolutions: []string{"720p", "1080p"}},
		AccountSelection:     &VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerRequest, UnitPrice: .35},
		AccountMultiplier:    1,
	}
	require.NoError(t, q.freezeCustomerAmounts())
	require.InDelta(t, .5, q.QuotedAmount, 1e-10)
	require.InDelta(t, 3., q.ReservedAmount, 1e-10)
	require.NoError(t, q.checkProfit(&Group{ProfitMinMargin: .2}, &Account{RateMultiplier: new(1.)}))
	require.InDelta(t, .4, *q.ProfitThreshold, 1e-10)
	short, err := q.CustomerCost(1, "720p", 2)
	require.NoError(t, err)
	require.True(t, q.ProfitDeviation(short.ActualCost, q.AccountCost(1, "720p", 2)))
	full, err := q.CustomerCost(1, "1080p", 15)
	require.NoError(t, err)
	require.Zero(t, q.AdditionalReservationAmount(full.ActualCost))
	over, err := q.CustomerCost(1, "1080p", 20)
	require.NoError(t, err)
	require.InDelta(t, 1., q.AdditionalReservationAmount(over.ActualCost), 1e-10)
	require.False(t, q.ProfitDeviation(full.ActualCost, q.AccountCost(1, "1080p", 15)))
	q.OutputBounds = VideoOutputBounds{}
	require.Error(t, q.freezeCustomerAmounts())
	q.Customer.Unit = VideoPricingUnitPerRequest
	require.NoError(t, q.freezeCustomerAmounts())
	require.Equal(t, q.QuotedAmount, q.ReservedAmount)
	q.Customer.UnitPrice = 0
	require.NoError(t, q.freezeCustomerAmounts())
	require.Zero(t, q.ReservedAmount)
	// The shared reservation logic accepts larger bounds from future protocols.
	q.Customer.Unit = VideoPricingUnitPerSecond
	q.Customer.UnitPrice = .10
	q.OutputBounds = VideoOutputBounds{MaxDurationSeconds: 40, Resolutions: []string{"720p", "1080p"}}
	q.Input.Count = 2
	require.NoError(t, q.freezeCustomerAmounts())
	require.InDelta(t, 16., q.ReservedAmount, 1e-10)
}

func TestVideoQuoteBoundedReservationScopes(t *testing.T) {
	q := VideoQuote{Input: VideoPricingInput{Resolution: "720p", DurationSeconds: 5, Count: 1, RateMultiplier: 1},
		Customer:     VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: .3},
		OutputBounds: videoOutputBounds(GrokMediaEndpointVideosGenerations)}
	require.NoError(t, q.freezeCustomerAmounts())
	require.Equal(t, 1.5, q.QuotedAmount)
	require.Equal(t, 4.5, q.ReservedAmount)
	for _, scope := range []string{"balance", "subscription", "apikey", "window"} {
		t.Run(scope, func(t *testing.T) {
			cache := &fixedChargeCacheStub{balance: 100}
			user := &User{ID: 1, Balance: 100}
			svc := newInflightSvc(t, cache, 60)
			svc.userRepo = &mockUserRepo{getByIDUser: user}
			key := &APIKey{ID: 2}
			group := &Group{ID: 3}
			var sub *UserSubscription
			var want error
			switch scope {
			case "balance":
				cache.balance, user.Balance, want = 6, 6, ErrInsufficientBalance
			case "subscription":
				group.SubscriptionType = SubscriptionTypeSubscription
				group.DailyLimitUSD = new(6.)
				sub = &UserSubscription{ID: 4, Status: SubscriptionStatusActive}
				svc.subRepo = &fixedChargeSubscriptionRepoStub{sub: sub}
				want = ErrDailyLimitExceeded
			case "apikey":
				key.Quota = 6
				svc.apiKeyRateLimitLoader = &fixedChargeAPIKeyRepoStub{data: &APIKeyRateLimitData{}}
				want = ErrAPIKeyQuotaExhausted
			case "window":
				key.RateLimit1d = 6
				svc.apiKeyRateLimitLoader = &fixedChargeAPIKeyRepoStub{data: &APIKeyRateLimitData{}}
				want = ErrAPIKeyRateLimit1dExceeded
			}
			reserve := func() (*InflightReservation, error) {
				return svc.ReserveMediaCharge(t.Context(), user, key, group, sub, q.ReservedAmount)
			}
			first, err := reserve()
			require.NoError(t, err)
			second, err := reserve()
			require.ErrorIs(t, err, want)
			require.Nil(t, second)
			first.Release()
			second, err = reserve()
			require.NoError(t, err)
			second.Release()
			for _, scope := range cache.reserved {
				require.Empty(t, scope)
			}
		})
	}
}

func TestVideoQuoteUserGroupAndReasoningMultiplier(t *testing.T) {
	gid := int64(1)
	group := &Group{ID: gid, Platform: PlatformGrok, RateMultiplier: 8, ModelPricing: []ChannelModelPricing{videoResolverCard(PlatformGrok, "grok-imagine-video", .25, nil)}}
	group.ModelPricing[0].ReasoningEffortMultipliers = map[string]float64{"high": 2}
	billing := &BillingService{}
	s := &OpenAIGatewayService{billingService: billing, resolver: NewModelPricingResolver(nil, billing), userGroupRateResolver: newUserGroupRateResolver(&openAIUserGroupRateRepoStub{rate: new(3.)}, nil, 0, nil, "video-test")}
	key := &APIKey{GroupID: &gid, Group: group, UserID: 1, User: &User{ID: 1}}
	account := &Account{ID: 2, Platform: PlatformGrok}
	q, err := s.resolveVideoQuote(t.Context(), key, account, GrokMediaEndpointVideosGenerations, "grok-imagine-video", "grok-imagine-video", "grok-imagine-video", "application/json", []byte(`{"model":"grok-imagine-video","duration":5,"resolution":"720p","reasoning_effort":"high"}`))
	require.NoError(t, err)
	require.NotNil(t, q)
	require.Equal(t, 3., q.Input.RateMultiplier)
	require.Equal(t, 2., q.Customer.ReasoningMultiplier)
	require.Equal(t, 1.5, q.ReservedAmount)
	// Subsequent catalog edits cannot modify the admitted quote.
	*group.ModelPricing[0].VideoRequestPriceTiers[0].PerRequestPrice = 10
	group.ModelPricing[0].ReasoningEffortMultipliers["high"] = 10
	cost, err := q.CustomerCost(1, "720p", 5)
	require.NoError(t, err)
	require.Equal(t, 1.5, cost.ActualCost)
}

type videoQuoteUpstreamFunc struct {
	HTTPUpstream
	send func(*http.Request) (*http.Response, error)
}

func (u videoQuoteUpstreamFunc) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.send(req)
}

func TestVideoQuoteSeedanceUnknownCreateOutcome(t *testing.T) {
	body := []byte(`{"model":"video","content":[{"type":"text","text":"waves"}],"duration":5,"resolution":"720p"}`)
	groupID := int64(19)
	group := &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{videoResolverCard(PlatformOpenAI, "ep-seedance", .6, nil)}}
	key := &APIKey{GroupID: &groupID, Group: group}
	account := seedanceTestAccount()
	billing := &BillingService{}
	svc := &OpenAIGatewayService{billingService: billing, resolver: NewModelPricingResolver(nil, billing)}
	for _, tc := range []struct {
		name     string
		status   int
		body, id string
		err      error
	}{
		{"transport", 0, "", "", &UpstreamFailoverError{StatusCode: 502}},
		{"accepted_error", 429, `{"id":"accepted","error":{"message":"rate limited"}}`, "accepted", nil},
		{"accepted_error_200", 200, `{"id":"accepted","error":{"message":"unconfirmed"}}`, "accepted", nil},
		{"missing_task", 200, `{"status":"queued"}`, "", nil},
		{"unsafe_task", 200, `{"id":"../unsafe"}`, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			svc.httpUpstream = videoQuoteUpstreamFunc{send: func(req *http.Request) (*http.Response, error) {
				calls++
				require.Nil(t, req.GetBody)
				if tc.err != nil {
					return nil, tc.err
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"X-Request-Id": []string{"correlation"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			}}
			c, w := grokMediaContentTestContext(http.MethodPost, "/api/v3/contents/generations/tasks", nil)
			c.Set("api_key", key)
			var accepted *VideoQuote
			ctx := WithVideoQuoteAdmission(t.Context(), func(q *VideoQuote) error { accepted = q; return nil })
			_, err := svc.ForwardSeedance(ctx, c, account, SeedanceEndpointCreate, "", body)
			var unknown *VideoCreateOutcomeUnknownError
			require.ErrorAs(t, err, &unknown)
			require.Same(t, accepted, unknown.Quote)
			require.Equal(t, tc.status, unknown.StatusCode)
			require.Equal(t, tc.id, unknown.UpstreamTaskID)
			if tc.err == nil {
				require.Equal(t, "correlation", unknown.UpstreamRequestID)
			}
			require.False(t, errors.As(err, new(*UpstreamFailoverError)))
			require.Empty(t, w.Body.String())
			require.Equal(t, 1, calls)
		})
	}
}

func TestVideoQuoteSeedancePinnedWireModelCannotBypassTier(t *testing.T) {
	for _, tc := range []struct {
		name       string
		source     string
		tierModel  string
		duration   string
		wantWire   string
		wantMapped string
		wantQuote  bool
		wantError  bool
	}{
		{"pinned_wire_zero", BillingModelSourceUpstream, "wire-a", "5", "wire-a", "mapped-a", true, false},
		{"pinned_wire_missing_tier", BillingModelSourceUpstream, "wire-a", "6", "", "", false, true},
		{"pinned_channel_alias", BillingModelSourceChannelMapped, "mapped-a", "5", "wire-a", "mapped-a", true, false},
		{"refreshed_wire_tier", BillingModelSourceUpstream, "wire-b", "5", "wire-b", "mapped-b", true, false},
		{"legacy_pinned_wire", BillingModelSourceUpstream, "", "-1", "wire-a", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gid := int64(19)
			group := &Group{ID: gid, Platform: PlatformOpenAI, RateMultiplier: 1}
			if tc.tierModel != "" {
				group.ModelPricing = []ChannelModelPricing{videoResolverCard(PlatformOpenAI, tc.tierModel, 0, new(5))}
			}
			key := &APIKey{GroupID: &gid, Group: group}
			channel := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{gid}, BillingModelSource: tc.source, ModelMapping: map[string]map[string]string{PlatformOpenAI: {"video": "mapped-b"}}}
			channels := newTestChannelService(makeStandardRepo(channel, map[int64]string{gid: PlatformOpenAI}))
			billing := &BillingService{}
			upstream := &grokMediaContentUpstreamStub{response: grokMediaContentStatusResponse(`{"id":"task-1"}`)}
			svc := &OpenAIGatewayService{httpUpstream: upstream, channelService: channels, billingService: billing, resolver: NewModelPricingResolver(channels, billing)}
			account := seedanceTestAccount()
			account.Credentials["model_mapping"] = map[string]any{"mapped-a": "wire-a", "mapped-b": "wire-b"}
			body := []byte(`{"model":"video","content":[{"type":"text","text":"waves"}],"duration":` + tc.duration + `,"resolution":"720p","generate_audio":true}`)
			info, err := ParseSeedanceRequest(body)
			require.NoError(t, err)
			ctx := WithSeedanceChannelMapping(t.Context(), "video", ChannelMappingResult{Mapped: true, ChannelID: 1, MappedModel: "mapped-a", BillingModelSource: tc.source})
			pinned, billingModel, audioQuote, err := svc.ResolveSeedanceAudioQuote(ctx, key, account, info)
			require.NoError(t, err)
			require.Equal(t, "wire-a", pinned)
			require.Nil(t, audioQuote)
			ctx = WithSeedanceAudioQuote(ctx, pinned, billingModel, audioQuote)
			var admitted *VideoQuote
			admissions := 0
			ctx = WithVideoQuoteAdmission(ctx, func(q *VideoQuote) error {
				require.Nil(t, upstream.request)
				admissions++
				admitted = q
				return nil
			})
			c, w := grokMediaContentTestContext(http.MethodPost, "/api/v3/contents/generations/tasks", nil)
			c.Set("api_key", key)
			result, err := svc.ForwardSeedance(ctx, c, account, SeedanceEndpointCreate, "", body)
			if tc.wantError {
				require.ErrorIs(t, err, ErrVideoPriceNotFound)
				require.Nil(t, upstream.request)
				require.Zero(t, admissions)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, admissions)
			require.Same(t, admitted, result.VideoQuote)
			require.NotNil(t, upstream.request)
			forwarded, err := io.ReadAll(upstream.request.Body)
			require.NoError(t, err)
			require.JSONEq(t, strings.Replace(string(body), `"model":"video"`, `"model":"`+tc.wantWire+`"`, 1), string(forwarded))
			require.Equal(t, tc.wantWire, result.UpstreamModel)
			if tc.wantQuote {
				require.NotNil(t, admitted)
				require.Equal(t, tc.wantWire, admitted.UpstreamModel)
				require.Equal(t, tc.wantMapped, admitted.ChannelMappedModel)
				require.Equal(t, tc.tierModel, admitted.Input.Model)
				require.NotNil(t, admitted.Customer.Tier)
				require.Zero(t, admitted.ReservedAmount)
				require.Empty(t, w.Body.String())
			} else {
				require.Nil(t, admitted)
				require.JSONEq(t, `{"id":"task-1"}`, w.Body.String())
			}
		})
	}
}
