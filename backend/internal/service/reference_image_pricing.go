package service

import (
	"context"
	"strings"

	"github.com/tidwall/gjson"
)

func isSeedreamCompatibleImageModel(model string) bool {
	return strings.EqualFold(strings.TrimSpace(model), "seedream-5.0-pro")
}

func (s *OpenAIGatewayService) isMappedSeedreamImagesModel(ctx context.Context, model string, groupIDs []*int64) bool {
	if len(groupIDs) == 0 || groupIDs[0] == nil {
		return false
	}
	mapping, _ := s.ResolveChannelMappingAndRestrict(ctx, groupIDs[0], model)
	return isSeedreamCompatibleImageModel(mapping.MappedModel)
}

func (r *OpenAIImagesRequest) referenceImageCount() int {
	return len(r.InputImageURLs) + len(r.Uploads)
}

func (r *OpenAIImagesRequest) successfulReferenceImageCount(imageCount int) *int {
	if imageCount <= 0 {
		return nil
	}
	return new(r.referenceImageCount())
}

func responsesReferenceImageCount(body []byte) *int {
	return countResponsesReferenceImages(gjson.GetBytes(body, "input"))
}

func countResponsesReferenceImages(input gjson.Result) *int {
	count := 0
	for _, item := range input.Array() {
		if isResponsesReferenceImage(item) {
			count++
		}
		for _, part := range item.Get("content").Array() {
			if isResponsesReferenceImage(part) {
				count++
			}
		}
	}
	return &count
}

func isResponsesReferenceImage(item gjson.Result) bool {
	if item.Get("type").String() != "input_image" {
		return false
	}
	imageURL := item.Get("image_url")
	if imageURL.IsObject() {
		imageURL = imageURL.Get("url")
	}
	fileID := item.Get("file_id")
	return (imageURL.Type == gjson.String && strings.TrimSpace(imageURL.String()) != "") ||
		(fileID.Type == gjson.String && strings.TrimSpace(fileID.String()) != "")
}

func referenceImageSurcharge(pricing *ChannelModelPricing, imageCount int) float64 {
	if pricing == nil || pricing.ExcessImagePrice == nil || *pricing.ExcessImagePrice <= 0 {
		return 0
	}
	freeCount := 0
	if pricing.FreeReferenceImages != nil {
		freeCount = *pricing.FreeReferenceImages
	}
	return float64(max(0, imageCount-freeCount)) * *pricing.ExcessImagePrice
}

func (s *OpenAIGatewayService) openAIReferenceImageUsage(ctx context.Context, result *OpenAIForwardResult, apiKey *APIKey, billingModel string) (*int, float64) {
	if result.ImageCount <= 0 || result.ReferenceImageCount == nil {
		return nil, 0
	}
	var pricing *ChannelModelPricing
	if apiKey.GroupID != nil && s.resolver != nil {
		pricing = s.resolver.lookupChannelPricingNormalized(ctx, *apiKey.GroupID, billingModel)
	}
	return result.ReferenceImageCount, referenceImageSurcharge(pricing, *result.ReferenceImageCount)
}
