package service

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/google/uuid"
	"slices"
	"strconv"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// These settings are intentionally narrow and use the same persisted keys as the
// existing settings page. Patch requests never rewrite unrelated settings.
type HomePresentationPatch struct {
	CompactHomeEnabled *bool   `json:"compact_home_enabled,omitempty"`
	CustomHomeEnabled  *bool   `json:"custom_home_enabled,omitempty"`
	CustomHomeTemplate *string `json:"custom_home_template,omitempty"`
}

type ModelPlazaPatch struct {
	Enabled             *bool   `json:"model_plaza_enabled,omitempty"`
	ShowOfficialPricing *bool   `json:"model_plaza_show_official_pricing,omitempty"`
	RequireAuth         *bool   `json:"model_plaza_require_auth,omitempty"`
	Description         *string `json:"model_plaza_description,omitempty"`
	SiteDisplayCurrency *string `json:"site_display_currency,omitempty"`
}

type ChannelMonitorPresentationPatch struct {
	HideThroughput  *bool `json:"channel_monitor_hide_throughput,omitempty"`
	ShowQuota       *bool `json:"channel_monitor_show_quota,omitempty"`
	HideUserRanking *bool `json:"channel_monitor_hide_user_ranking,omitempty"`
}

func addBoolSetting(updates map[string]string, key string, value *bool) {
	if value != nil {
		updates[key] = strconv.FormatBool(*value)
	}
}

func addStringSetting(updates map[string]string, key string, value *string) {
	if value != nil {
		updates[key] = *value
	}
}

func (s *SettingService) PatchHomePresentation(ctx context.Context, patch HomePresentationPatch) error {
	if patch.CustomHomeTemplate != nil {
		if err := ValidateCustomHomeTemplate(*patch.CustomHomeTemplate); err != nil {
			return err
		}
	}
	updates := make(map[string]string)
	addBoolSetting(updates, SettingKeyCompactHomeEnabled, patch.CompactHomeEnabled)
	addBoolSetting(updates, SettingKeyCustomHomeEnabled, patch.CustomHomeEnabled)
	addStringSetting(updates, SettingKeyCustomHomeTemplate, patch.CustomHomeTemplate)
	return s.writeNarrowSettings(ctx, updates)
}

func (s *SettingService) PatchModelPlaza(ctx context.Context, patch ModelPlazaPatch) error {
	if patch.SiteDisplayCurrency != nil {
		if err := ValidateSiteDisplayCurrency(*patch.SiteDisplayCurrency); err != nil {
			return err
		}
	}
	updates := make(map[string]string)
	addBoolSetting(updates, SettingKeyModelPlazaEnabled, patch.Enabled)
	addBoolSetting(updates, SettingKeyModelPlazaShowOfficialPricing, patch.ShowOfficialPricing)
	addBoolSetting(updates, SettingKeyModelPlazaRequireAuth, patch.RequireAuth)
	addStringSetting(updates, SettingKeyModelPlazaDescription, patch.Description)
	addStringSetting(updates, SettingKeySiteDisplayCurrency, patch.SiteDisplayCurrency)
	return s.writeNarrowSettings(ctx, updates)
}

func (s *SettingService) PatchChannelMonitorPresentation(ctx context.Context, patch ChannelMonitorPresentationPatch) error {
	updates := make(map[string]string)
	addBoolSetting(updates, SettingKeyChannelMonitorHideThroughput, patch.HideThroughput)
	addBoolSetting(updates, SettingKeyChannelMonitorShowQuota, patch.ShowQuota)
	addBoolSetting(updates, SettingKeyChannelMonitorHideUserRanking, patch.HideUserRanking)
	return s.writeNarrowSettings(ctx, updates)
}

func (s *SettingService) SetAdaptiveScheduling(ctx context.Context, enabled bool) error {
	return s.writeNarrowSettings(ctx, map[string]string{SettingKeyGatewayAdaptiveSchedulingEnabled: strconv.FormatBool(enabled)})
}

// SetPassiveMonitorRuntime switches to the passive monitor only. Active probes
// retain their existing administrator settings entry point.
func (s *SettingService) SetPassiveMonitorRuntime(ctx context.Context, enabled bool) error {
	return s.writeNarrowSettings(ctx, map[string]string{
		SettingKeyChannelMonitorEnabled: strconv.FormatBool(enabled),
		SettingKeyChannelMonitorMode:    ChannelMonitorModeV2,
	})
}

// SetDetectionFeature preserves the current feature token across a no-op write.
func (s *SettingService) SetDetectionFeature(ctx context.Context, enabled bool) error {
	openAIAdvancedSchedulerSettingWriteMu.Lock()
	defer openAIAdvancedSchedulerSettingWriteMu.Unlock()
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyChannelDetectionFeature})
	if err != nil {
		return err
	}
	if enabled == (values[SettingKeyChannelDetectionFeature] != "") {
		return nil
	}
	if principal := adminaccess.RestrictedFromContext(ctx); enabled && principal != nil && (!slices.Contains(principal.Policy.GlobalPermissions, "detection.schedule.write") || !slices.Contains(principal.Policy.GlobalPermissions, "detection.policy.write")) {
		return infraerrors.Forbidden("DETECTION_FEATURE_ENABLE_FORBIDDEN", "Enabling channel detection requires schedule and suspension policy permissions")
	}
	token := ""
	if enabled {
		token = uuid.NewString()
	}
	if err := s.settingRepo.SetMultiple(ctx, map[string]string{SettingKeyChannelDetectionFeature: token}); err != nil {
		return err
	}
	if s.onUpdate != nil {
		s.onUpdate()
	}
	return nil
}

func (s *SettingService) writeNarrowSettings(ctx context.Context, updates map[string]string) error {
	if len(updates) == 0 {
		return infraerrors.BadRequest("EMPTY_SETTINGS_PATCH", "At least one setting is required")
	}
	openAIAdvancedSchedulerSettingWriteMu.Lock()
	defer openAIAdvancedSchedulerSettingWriteMu.Unlock()
	if err := s.settingRepo.SetMultiple(ctx, updates); err != nil {
		return err
	}
	s.refreshGatewayAdaptiveSchedulingAfterWrite(updates)
	// Home and public presentation values are used by the HTML settings injector.
	if s.onUpdate != nil {
		s.onUpdate()
	}
	return nil
}
