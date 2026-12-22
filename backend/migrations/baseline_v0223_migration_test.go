//go:build unit

package migrations

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	baselineV0223UltrafastMultiplierMigration   = "252_channel_pricing_ultrafast_multiplier.sql"
	baselineV0223MigrationCount                 = baselineV0222MigrationCount + 1
	accountTempUnschedulableProtectionMigration = "253_account_temp_unschedulable_protection.sql"
	accountTempUnschedulableRevisionMigration   = "254_account_temp_unschedulable_revision.sql"
	groupLifecycleMigration                     = "255_group_lifecycle_cleanup.sql"
	baselineV0232ImagePrice8KMigration          = "253_group_image_price_8k.sql"
	baselineV0228OllamaCloudMonitorMigration    = "243_ollama_cloud_channel_monitor_provider.sql"
	extendedMediaResolutionPricingMigration     = "256_group_extended_media_resolution_pricing.sql"
	groupModelTypeMigration                     = "257_group_model_type.sql"
	groupDisplayPlatformMigration               = "258_group_custom_display_platform.sql"
	groupDisplayPlatformIconsMigration          = "259_group_display_platform_icons.sql"
	referenceImagePricingMigration              = "260_reference_image_pricing.sql"
	audioDurationPricingMigration               = "261_audio_duration_pricing.sql"
	audioGenerationTasksMigration               = "262_audio_generation_tasks.sql"
	channelOriginalCurrencyMigration            = "263_channel_pricing_original_currency.sql"
	modelPlazaOriginalPriceSourceMigration      = "264_group_model_plaza_original_price_source.sql"
	supportTicketMigration                      = "265_support_tickets.sql"
	videoRequestPriceTiersMigration             = "266_video_request_price_tiers.sql"
	currentMigrationCount                       = baselineV0223MigrationCount + 16
)

func isAccountTempUnschedulableMigration(name string) bool {
	return name == accountTempUnschedulableProtectionMigration || name == accountTempUnschedulableRevisionMigration
}

func TestBaselineV0223MigrationIdentity(t *testing.T) {
	names, err := fs.Glob(FS, "*.sql")
	require.NoError(t, err)
	require.Len(t, names, currentMigrationCount)
	require.Equal(t, []string{
		baselineV0223UltrafastMultiplierMigration,
		accountTempUnschedulableProtectionMigration,
		baselineV0232ImagePrice8KMigration,
		accountTempUnschedulableRevisionMigration,
		groupLifecycleMigration,
		extendedMediaResolutionPricingMigration,
		groupModelTypeMigration,
		groupDisplayPlatformMigration,
		groupDisplayPlatformIconsMigration,
		referenceImagePricingMigration,
		audioDurationPricingMigration,
		audioGenerationTasksMigration,
		channelOriginalCurrencyMigration,
		modelPlazaOriginalPriceSourceMigration,
		supportTicketMigration,
		videoRequestPriceTiersMigration,
	}, names[len(names)-16:])
	data, err := FS.ReadFile(baselineV0223UltrafastMultiplierMigration)
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	require.Equal(t, "01eb249a933e5c3bef3a8e2106098abf56d20a5f2890fcc6490b1f83ec05687f", hex.EncodeToString(sum[:]))
	data, err = FS.ReadFile(accountTempUnschedulableProtectionMigration)
	require.NoError(t, err)
	sum = sha256.Sum256(data)
	require.Equal(t, "33b93cd085c5667f93d79fc2535779396765e9e5abf054f092e2473075f587e5", hex.EncodeToString(sum[:]))
}
func TestBaselineV0228MigrationIdentity(t *testing.T) {
	content, err := FS.ReadFile(baselineV0228OllamaCloudMonitorMigration)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	require.Equal(t, "71bbc7247112b678a35bfd10b21cbbe8f1e28bfd5053ebe9d723f268fc312a9e", hex.EncodeToString(sum[:]))

	names, err := fs.Glob(FS, "243_*.sql")
	require.NoError(t, err)
	require.Equal(t, []string{
		"243_finalize_retired_schema_hygiene.sql",
		"243_gemini_cached_contents.sql",
		baselineV0228OllamaCloudMonitorMigration,
	}, names)
}

func TestBaselineV0232MigrationIdentity(t *testing.T) {
	content, err := FS.ReadFile(baselineV0232ImagePrice8KMigration)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	require.Equal(t, "50556891b462e123d40c02d5f1cacc41de52ad07e17b1732cd8834e2b2ea5cec", hex.EncodeToString(sum[:]))
	names, err := fs.Glob(FS, "253_*.sql")
	require.NoError(t, err)
	require.Equal(t, []string{accountTempUnschedulableProtectionMigration, baselineV0232ImagePrice8KMigration}, names)
}
