package service

import (
	"context"
	"strings"
)

// Keep the model picker and the request on the same target. Gemini OAuth and
// OpenAI passthrough use the requested ID verbatim.
func accountTestTargetModel(account *Account, requested string) string {
	if account == nil || account.IsOpenAIPassthroughEnabled() {
		return requested
	}
	if account.IsGemini() {
		if account.Type == AccountTypeAPIKey || account.Type == AccountTypeServiceAccount {
			return account.GetMappedModel(requested)
		}
		return requested
	}
	if mapped := strings.TrimSpace(account.GetMappedModel(requested)); mapped != "" {
		return mapped
	}
	return requested
}

// AccountTestImageCapability resolves the image output capability of the model
// that will actually receive the test request. Channel pricing provides a
// fallback for custom aliases whose upstream catalog does not declare outputs.
func (s *AccountTestService) AccountTestImageCapability(ctx context.Context, account *Account, model string) bool {
	return s.accountTestImageCapability(ctx, account, model, accountTestTargetModel(account, model))
}

func (s *AccountTestService) accountTestImageCapability(ctx context.Context, account *Account, model, mapped string) bool {
	if account == nil {
		return false
	}
	for _, id := range []string{mapped, model} {
		if metadata, ok := account.GetUpstreamModelMetadata(id); ok && len(metadata.OutputModalities) > 0 {
			for _, modality := range metadata.OutputModalities {
				if strings.EqualFold(strings.TrimSpace(modality), "image") {
					return true
				}
			}
			return false
		}
	}
	if s != nil && s.openaiGatewayService != nil && s.openaiGatewayService.channelService != nil {
		channels := s.openaiGatewayService.channelService
		groups := append([]int64(nil), account.GroupIDs...)
		for _, group := range account.AccountGroups {
			groups = append(groups, group.GroupID)
		}
		for _, gid := range groups {
			channelMapped := channels.ResolveChannelMapping(ctx, gid, model).MappedModel
			for _, id := range []string{model, mapped, channelMapped} {
				if p := channels.GetChannelModelPricing(ctx, gid, id); p != nil && p.BillingMode == BillingModeImage {
					return true
				}
			}
		}
	}
	switch account.Platform {
	case PlatformGemini, PlatformAntigravity:
		return isImageGenerationModel(mapped)
	default:
		// Responses-routed providers also use the OpenAI account tester.
		return isOpenAIImageModel(mapped)
	}
}
