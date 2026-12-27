package service

import (
	"fmt"
	"strconv"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
)

const astraAudioModeKey = "openai_astra_audio_mode"

func validateAstraAudioMode(platform, accountType string, extra map[string]any) error {
	if v, ok := extra[astraAudioModeKey]; ok {
		if platform != PlatformOpenAI || accountType != AccountTypeAPIKey {
			return infraerrors.BadRequest("ASTRA_AUDIO_ACCOUNT_INVALID", "Astra audio settings require an OpenAI API-key account")
		}
		switch v {
		case nil, "auto", "enabled", "disabled":
		default:
			return infraerrors.BadRequest("ASTRA_AUDIO_MODE_INVALID", "openai_astra_audio_mode must be auto, enabled, disabled, or null")
		}
	}
	return nil
}

const (
	openAISpeechEnabledKey     = "openai_audio_speech_enabled"
	openAIImageTasksEnabledKey = "openai_image_tasks_enabled"
)

func hasTaskEndpoint(extra map[string]any) bool {
	return extra[openAISpeechEnabledKey] == true || extra[openAIImageTasksEnabledKey] == true || extra[OpenAIVideoGenerationsEnabledKey] == true
}
func updatesTaskEndpoint(extra map[string]any) bool {
	for _, key := range []string{openAISpeechEnabledKey, openAIImageTasksEnabledKey, OpenAIVideoGenerationsEnabledKey} {
		if _, exists := extra[key]; exists {
			return true
		}
	}
	return false
}
func validateCompatibleVideoExtra(platform, accountType string, extra map[string]any) error {
	for _, key := range []string{openAISpeechEnabledKey, openAIImageTasksEnabledKey} {
		if v := extra[key]; v != nil {
			if _, ok := v.(bool); !ok {
				return infraerrors.BadRequest("OPENAI_TASK_CAPABILITY_INVALID", key+" must be boolean or null")
			}
			if v == true && (platform != PlatformOpenAI || accountType != AccountTypeAPIKey) {
				return infraerrors.BadRequest("OPENAI_TASK_ACCOUNT_INVALID", "Speech and image tasks require an OpenAI API-key account")
			}
		}
	}
	v, exists := extra[OpenAIVideoGenerationsEnabledKey]
	if !exists {
		return nil
	}
	if v == true && (!IsCompatibleVideoPlatform(platform) || accountType != AccountTypeAPIKey) {
		return infraerrors.BadRequest("OPENAI_VIDEO_ACCOUNT_INVALID", "video generations requires an OpenAI or Grok API-key account")
	}
	if v != nil {
		if _, ok := v.(bool); !ok {
			return infraerrors.BadRequest("OPENAI_VIDEO_CAPABILITY_INVALID", "openai_video_generations_enabled must be boolean or null")
		}
	}
	return nil
}

type bulkOpenAISettings struct {
	compatibleVideo                   bool
	astraAudio                        bool
	longContextBilling                bool
	ignoreDefaultServiceTierDowngrade bool
	endpointCapabilities              bool
	responsesMode                     bool
	capabilitiesIncludeChat           bool
	forcedResponsesMode               bool
}

func (s bulkOpenAISettings) any() bool {
	return s.longContextBilling || s.ignoreDefaultServiceTierDowngrade || s.endpointCapabilities || s.responsesMode || s.astraAudio || s.compatibleVideo
}

func normalizeBulkOpenAISettings(input *BulkUpdateAccountsInput) (bulkOpenAISettings, error) {
	var settings bulkOpenAISettings
	if input == nil {
		return settings, nil
	}

	if _, exists := input.Extra[openAILongContextBillingEnabledKey]; exists {
		settings.longContextBilling = true
		if err := ValidateOpenAILongContextBillingExtra(PlatformOpenAI, input.Extra); err != nil {
			return settings, err
		}
	}

	if _, exists := input.Extra[OpenAIIgnoreDefaultServiceTierDowngradeExtraKey]; exists {
		settings.ignoreDefaultServiceTierDowngrade = true
		if err := ValidateOpenAIIgnoreDefaultServiceTierDowngradeExtra(PlatformOpenAI, input.Extra); err != nil {
			return settings, err
		}
	}

	if raw, exists := input.Credentials[openAIEndpointCapabilitiesCredentialKey]; exists {
		settings.endpointCapabilities = true
		capabilities, includeChat, err := normalizeBulkOpenAIEndpointCapabilities(raw)
		if err != nil {
			return settings, err
		}
		settings.capabilitiesIncludeChat = includeChat
		input.Credentials[openAIEndpointCapabilitiesCredentialKey] = capabilities
	}

	if settings.compatibleVideo = updatesTaskEndpoint(input.Extra); settings.compatibleVideo {
		if err := validateCompatibleVideoExtra(PlatformOpenAI, AccountTypeAPIKey, input.Extra); err != nil {
			return settings, err
		}
	}
	if _, settings.astraAudio = input.Extra[astraAudioModeKey]; settings.astraAudio {
		if err := validateAstraAudioMode(PlatformOpenAI, AccountTypeAPIKey, input.Extra); err != nil {
			return settings, err
		}
	}
	if raw, exists := input.Extra[openai_compat.ExtraKeyResponsesMode]; exists {
		settings.responsesMode = true
		mode, forced, err := normalizeBulkOpenAIResponsesMode(raw)
		if err != nil {
			return settings, err
		}
		settings.forcedResponsesMode = forced
		input.Extra[openai_compat.ExtraKeyResponsesMode] = mode
	}

	if settings.endpointCapabilities && !settings.capabilitiesIncludeChat {
		if settings.forcedResponsesMode {
			return settings, infraerrors.BadRequest(
				"OPENAI_RESPONSES_MODE_INVALID",
				"a forced Responses route requires the chat_completions endpoint capability",
			)
		}
		if input.Extra == nil {
			input.Extra = make(map[string]any, 1)
		}
		input.Extra[openai_compat.ExtraKeyResponsesMode] = nil
		settings.responsesMode = true
	}

	return settings, nil
}

func normalizeBulkOpenAIEndpointCapabilities(raw any) (any, bool, error) {
	if raw == nil {
		return nil, true, nil
	}

	values := make([]string, 0, 2)
	switch typed := raw.(type) {
	case []any:
		for _, item := range typed {
			value, ok := item.(string)
			if !ok {
				return nil, false, invalidBulkOpenAIEndpointCapabilities()
			}
			values = append(values, value)
		}
	case []string:
		values = append(values, typed...)
	default:
		return nil, false, invalidBulkOpenAIEndpointCapabilities()
	}

	selected := make(map[string]bool, 2)
	for _, value := range values {
		switch OpenAIEndpointCapability(value) {
		case OpenAIEndpointCapabilityChatCompletions, OpenAIEndpointCapabilityEmbeddings:
			selected[value] = true
		default:
			return nil, false, invalidBulkOpenAIEndpointCapabilities()
		}
	}
	if len(selected) == 0 {
		return nil, false, invalidBulkOpenAIEndpointCapabilities()
	}

	includeChat := selected[string(OpenAIEndpointCapabilityChatCompletions)]
	if includeChat && selected[string(OpenAIEndpointCapabilityEmbeddings)] {
		return nil, true, nil
	}
	if includeChat {
		return []string{string(OpenAIEndpointCapabilityChatCompletions)}, true, nil
	}
	return []string{string(OpenAIEndpointCapabilityEmbeddings)}, false, nil
}

func invalidBulkOpenAIEndpointCapabilities() error {
	return infraerrors.BadRequest(
		"OPENAI_ENDPOINT_CAPABILITIES_INVALID",
		"openai_capabilities must contain chat_completions, embeddings, or both",
	)
}

func normalizeBulkOpenAIResponsesMode(raw any) (any, bool, error) {
	if raw == nil {
		return nil, false, nil
	}
	mode, ok := raw.(string)
	if !ok {
		return nil, false, invalidBulkOpenAIResponsesMode()
	}
	switch openai_compat.ResponsesSupportMode(mode) {
	case openai_compat.ResponsesSupportModeAuto:
		return nil, false, nil
	case openai_compat.ResponsesSupportModeForceResponses,
		openai_compat.ResponsesSupportModeForceChatCompletions:
		return mode, true, nil
	default:
		return nil, false, invalidBulkOpenAIResponsesMode()
	}
}

func invalidBulkOpenAIResponsesMode() error {
	return infraerrors.BadRequest(
		"OPENAI_RESPONSES_MODE_INVALID",
		"openai_responses_mode must be auto, force_responses, force_chat_completions, or null",
	)
}

func validateOpenAITierEndpoint(credentials map[string]any) error {
	baseURL, _ := credentials["base_url"].(string)
	if !isCustomOpenAITierEndpoint(baseURL) {
		return infraerrors.BadRequest("OPENAI_TIER_CUSTOM_ENDPOINT_REQUIRED", "ignoring default service_tier downgrade requires a custom HTTP(S) base URL")
	}
	return nil
}

func validateBulkOpenAISettingsTargets(
	input *BulkUpdateAccountsInput,
	settings bulkOpenAISettings,
	targetsByID map[int64]*Account,
) (int, error) {
	if input == nil {
		return 0, nil
	}
	_, baseChanged := input.Credentials["base_url"]
	if !settings.any() && !baseChanged {
		return 0, nil
	}

	inheritedCount := 0
	for _, accountID := range input.AccountIDs {
		account, ok := targetsByID[accountID]
		if !ok || account == nil {
			if !settings.any() {
				continue
			}
			return 0, invalidBulkOpenAITarget(accountID, "account does not exist")
		}

		if settings.longContextBilling {
			if account.Platform != PlatformOpenAI || !supportsOpenAILongContextBilling(account.Type) {
				return 0, invalidBulkOpenAITarget(accountID, "long-context billing requires an OpenAI OAuth, setup-token, or API-key account")
			}
			if account.IsShadow() {
				inheritedCount++
			}
		}

		if settings.ignoreDefaultServiceTierDowngrade {
			if account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey {
				return 0, invalidBulkOpenAITarget(accountID, "ignoring default service_tier downgrade requires an OpenAI API-key account")
			}
			if input.Extra[OpenAIIgnoreDefaultServiceTierDowngradeExtraKey] == true {
				credentials := account.Credentials
				if _, changed := input.Credentials["base_url"]; changed {
					credentials = input.Credentials
				}
				if err := validateOpenAITierEndpoint(credentials); err != nil {
					return 0, invalidBulkOpenAITarget(accountID, err.Error())
				}
			}
		}

		if settings.compatibleVideo || baseChanged {
			effective := make(map[string]any, 3)
			for _, key := range []string{openAISpeechEnabledKey, openAIImageTasksEnabledKey, OpenAIVideoGenerationsEnabledKey} {
				effective[key] = account.Extra[key]
				if override, changed := input.Extra[key]; changed {
					effective[key] = override
				}
			}
			if err := validateCompatibleVideoExtra(account.Platform, account.Type, effective); err != nil {
				return 0, invalidBulkOpenAITarget(accountID, err.Error())
			}
			base := account.GetCredential("base_url")
			if baseChanged {
				base, _ = input.Credentials["base_url"].(string)
			}
			if hasTaskEndpoint(effective) && !validCompatibleVideoBaseURL(base) {
				return 0, invalidBulkOpenAITarget(accountID, "Media generation requires a custom HTTP(S) base URL")
			}
		}
		if settings.endpointCapabilities || settings.responsesMode || settings.astraAudio {
			if account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey {
				return 0, invalidBulkOpenAITarget(accountID, "endpoint capabilities, Astra audio and Responses routing require an OpenAI API-key account")
			}
		}

		if settings.forcedResponsesMode && !settings.capabilitiesIncludeChat &&
			!settings.endpointCapabilities &&
			!account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions) {
			return 0, invalidBulkOpenAITarget(accountID, "a forced Responses route requires the chat_completions endpoint capability")
		}
	}

	if settings.longContextBilling && inheritedCount == len(input.AccountIDs) && bulkUpdateOnlyChangesLongContext(input) {
		return 0, infraerrors.BadRequest(
			"OPENAI_LONG_CONTEXT_PARENT_REQUIRED",
			"long-context billing is owned by parent accounts; select at least one parent account",
		)
	}
	return inheritedCount, nil
}

func supportsOpenAILongContextBilling(accountType string) bool {
	switch accountType {
	case AccountTypeOAuth, AccountTypeSetupToken, AccountTypeAPIKey:
		return true
	default:
		return false
	}
}

func invalidBulkOpenAITarget(accountID int64, message string) error {
	return infraerrors.BadRequest(
		"OPENAI_BULK_TARGET_INVALID",
		fmt.Sprintf("account %d: %s", accountID, message),
	).WithMetadata(map[string]string{"account_id": strconv.FormatInt(accountID, 10)})
}

func bulkUpdateOnlyChangesLongContext(input *BulkUpdateAccountsInput) bool {
	if input == nil || input.Name != "" || input.ProxyID != nil || input.Concurrency != nil ||
		input.Priority != nil || input.RateMultiplier != nil || input.LoadFactor != nil ||
		input.Status != "" || input.Schedulable != nil || input.GroupIDs != nil ||
		len(input.Credentials) != 0 || input.ProbeEnabled != nil {
		return false
	}
	if len(input.Extra) != 1 {
		return false
	}
	_, ok := input.Extra[openAILongContextBillingEnabledKey]
	return ok
}
