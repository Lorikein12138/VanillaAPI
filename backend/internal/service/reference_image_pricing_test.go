//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSeedreamReferenceImageSurcharge(t *testing.T) {
	price := &ChannelModelPricing{FreeReferenceImages: new(1), ExcessImagePrice: new(0.05)}
	for count, want := range []float64{0, 0, 0.05, 0.10} {
		require.InDelta(t, want, referenceImageSurcharge(price, count), 1e-12, "reference count %d", count)
	}
	require.Zero(t, referenceImageSurcharge(nil, 3))
	require.Zero(t, referenceImageSurcharge(&ChannelModelPricing{}, 3))
	require.NoError(t, validateCompatibleImagesModel("seedream-5.0-pro"))
	require.Error(t, validateOpenAIImagesModel("seedream-5.0-pro"))
	require.Equal(t, OpenAIImagesCapabilityAPIKey, (&OpenAIImagesRequest{}).RequiredCapabilityForModel("seedream-5.0-pro"))
}

func TestSeedreamReferenceImageUsageWithOutputTiersAndMapping(t *testing.T) {
	const model = "seedream-5.0-pro"
	const alias = "studio-image"
	groupID := int64(551)
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	billingRepo := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	svc.resolver = newOpenAIImageChannelPricingResolverForTest(t, groupID, model, 0.40)
	svc.channelService = svc.resolver.channelService
	cache := svc.channelService.cache.Load().(*channelCache)
	cache.mappingByGroupModel[channelModelKey{groupID: groupID, model: alias}] = model
	pricing := cache.pricingByGroupModel[channelModelKey{groupID: groupID, model: model}]
	pricing.FreeReferenceImages = new(1)
	pricing.ExcessImagePrice = new(0.05)
	pricing.Intervals = []PricingInterval{{TierLabel: "2K", PerRequestPrice: new(0.80)}}

	for _, tt := range []struct {
		name    string
		model   string
		size    string
		count   int
		extra   float64
		charged float64
	}{
		{"no reference", model, "1K", 0, 0, 0.40},
		{"one free reference", model, "1K", 1, 0, 0.40},
		{"two references and two outputs", model, "1K", 2, 0.05, 0.45},
		{"mapped model and 2K tier", alias, "2K", 3, 0.10, 0.90},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			images := make([]string, tt.count)
			for i := range images {
				images[i] = fmt.Sprintf("%q", fmt.Sprintf("https://example.test/ref-%d.png", i))
			}
			references := ""
			if len(images) > 0 {
				references = fmt.Sprintf(`,"images":[%s]`, strings.Join(images, ","))
			}
			body := fmt.Sprintf(`{"model":%q,"prompt":"draw","n":2,"size":%q%s}`, tt.model, tt.size, references)
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"api_key": "fixture", "base_url": "https://compatible.example/v1",
			}}
			for _, status := range []int{http.StatusServiceUnavailable, http.StatusOK} {
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, openAIImagesGenerationsEndpoint, strings.NewReader(body))
				c.Request.Header.Set("Content-Type", "application/json")
				parsed, err := svc.ParseOpenAIImagesRequest(c, []byte(body), &groupID)
				require.NoError(t, err)
				require.Equal(t, OpenAIImagesCapabilityAPIKey, parsed.RequiredCapability)
				upstream := &httpUpstreamRecorder{resp: &http.Response{
					StatusCode: status,
					Header:     http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"seedream-reference-" + tt.model + tt.size}},
					Body:       io.NopCloser(strings.NewReader(`{"data":[{"url":"https://example.test/out-1.png"},{"url":"https://example.test/out-2.png"}]}`)),
				}}
				svc.httpUpstream = upstream
				mapping, _ := svc.ResolveChannelMappingAndRestrict(ctx, &groupID, tt.model)
				result, err := svc.ForwardImages(ctx, c, account, []byte(body), parsed, mapping.MappedModel)
				if status != http.StatusOK {
					require.Error(t, err)
					require.Nil(t, result)
					continue
				}
				require.NoError(t, err)
				require.Equal(t, model, gjson.GetBytes(upstream.lastBody, "model").String())
				require.Len(t, gjson.GetBytes(upstream.lastBody, "images").Array(), tt.count)
				require.Equal(t, new(tt.count), result.ReferenceImageCount)
				require.Equal(t, 2, result.ImageCount)
				before := billingRepo.calls
				require.NoError(t, svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
					Result:  result,
					APIKey:  &APIKey{ID: 1, GroupID: &groupID, Group: &Group{ID: groupID, RateMultiplier: 0.5}},
					User:    &User{ID: 1},
					Account: account,
					ChannelUsageFields: ChannelUsageFields{
						OriginalModel: tt.model, ChannelMappedModel: mapping.MappedModel, BillingModelSource: BillingModelSourceChannelMapped,
					},
				}))
				require.Equal(t, before+1, billingRepo.calls)
				require.Equal(t, new(tt.count), usageRepo.lastLog.ReferenceImageCount)
				require.InDelta(t, tt.extra, usageRepo.lastLog.ReferenceImageCost, 1e-12)
				require.InDelta(t, tt.charged, usageRepo.lastLog.ActualCost, 1e-12)
				require.InDelta(t, tt.charged, billingRepo.lastCmd.BalanceCost, 1e-12)
			}
		})
	}
}

func TestReferenceImageCountIgnoresAuxiliaryInputs(t *testing.T) {
	parsed := &OpenAIImagesRequest{}
	require.NoError(t, parseOpenAIImagesJSONRequest([]byte(`{"images":[{"image_url":"https://example.test/a.png"},{"url":"data:image/png;base64,AAAA"}],"image":"https://example.test/b.png","mask":{"url":"https://example.test/mask.png"},"markup":{"url":"https://example.test/markup.png"}}`), parsed))
	require.Equal(t, 3, parsed.referenceImageCount())
}

func TestReferenceImageBillingFailureLeavesRequestIDAvailableForReplay(t *testing.T) {
	const model = "seedream-5.0-pro"
	groupID := int64(552)
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	bill := &openAIRecordUsageBillingRepoStub{err: errors.New("transient write failure")}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bill, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	svc.resolver = newOpenAIImageChannelPricingResolverForTest(t, groupID, model, 0.4)
	svc.channelService = svc.resolver.channelService
	pricing := svc.channelService.cache.Load().(*channelCache).pricingByGroupModel[channelModelKey{groupID: groupID, model: model}]
	pricing.FreeReferenceImages, pricing.ExcessImagePrice = new(1), new(0.05)
	input := &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{RequestID: "reference-billing-replay", Model: "studio-unpriced-alias", BillingModel: model, ImageCount: 1, ReferenceImageCount: new(2)},
		APIKey: &APIKey{ID: 1, GroupID: &groupID, Group: &Group{ID: groupID, RateMultiplier: 1}},
		User:   &User{ID: 1}, Account: &Account{ID: 1},
	}
	require.ErrorContains(t, svc.RecordUsage(context.Background(), input), "transient write failure")
	require.Zero(t, logs.calls)

	bill.err = nil
	bill.result = &UsageBillingApplyResult{Applied: true}
	require.NoError(t, svc.RecordUsage(context.Background(), input))
	require.Equal(t, 1, logs.calls)
	require.Equal(t, 2, bill.calls)
	require.InDelta(t, 0.45, bill.lastCmd.BalanceCost, 1e-12)
	require.InDelta(t, 0.05, logs.lastLog.ReferenceImageCost, 1e-12)
	require.InDelta(t, 0.45, logs.lastLog.TotalCost, 1e-12)
	require.NotNil(t, logs.lastLog.AccountStatsCost)
	require.InDelta(t, 0.40, *logs.lastLog.AccountStatsCost, 1e-12)
}

func TestOpenAIReferenceImageUsagePreservesZeroAndNormalizesModelTag(t *testing.T) {
	groupID := int64(553)
	model := "seedream-5.0-pro"
	resolver := newOpenAIImageChannelPricingResolverForTest(t, groupID, model, 0.4)
	svc := &OpenAIGatewayService{resolver: resolver}
	apiKey := &APIKey{GroupID: &groupID}
	count, fee := svc.openAIReferenceImageUsage(context.Background(), &OpenAIForwardResult{ImageCount: 1, ReferenceImageCount: new(0)}, apiKey, model)
	require.Equal(t, new(0), count)
	require.Zero(t, fee)
	pricing := resolver.channelService.cache.Load().(*channelCache).pricingByGroupModel[channelModelKey{groupID: groupID, model: model}]
	pricing.ExcessImagePrice = new(0.05)
	count, fee = svc.openAIReferenceImageUsage(context.Background(), &OpenAIForwardResult{ImageCount: 1, ReferenceImageCount: new(2)}, apiKey, model+":tag")
	require.Equal(t, new(2), count)
	require.InDelta(t, 0.10, fee, 1e-12)
}

func TestGrokReferenceImageCountKeepsExplicitRepeatedPositions(t *testing.T) {
	body := []byte(`{"image":{"url":"https://example.test/ref.png"},"images":[{"url":"https://example.test/ref.png"},{"url":"https://example.test/ref.png"}]}`)
	info := ParseGrokMediaRequest("application/json", body)
	require.Equal(t, 3, grokMediaReferenceImageCount(body, info, false))
	require.Equal(t, 2, grokMediaReferenceImageCount(body, info, true))
}
