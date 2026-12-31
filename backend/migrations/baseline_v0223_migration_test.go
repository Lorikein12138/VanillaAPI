//go:build unit

package migrations

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	baselineV0223UltrafastMultiplierMigration   = "252_channel_pricing_ultrafast_multiplier.sql"
	baselineV0223MigrationCount                 = baselineV0222MigrationCount + 1
	accountTempUnschedulableProtectionMigration = "253_account_temp_unschedulable_protection.sql"
	accountTempUnschedulableRevisionMigration   = "254_account_temp_unschedulable_revision.sql"
	baselineV0233ImageUsage8KMigration          = "254_allow_8k_image_usage.sql"
	baselineV0234OpsAlertSilencesMigration      = "255_recreate_ops_alert_silences.sql"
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
	videoGenerationTasksMigration               = "267_video_generation_tasks.sql"
	videoBillingMetadataMigration               = "268_video_billing_metadata.sql"
	videoTaskOwnershipMigration                 = "269_video_task_ownership.sql"
	supportTicketMessageEditsMigration          = "270_support_ticket_message_edits.sql"
	currentMigrationCount                       = baselineV0223MigrationCount + 22 + len(projectMigrations)
)

var projectMigrations = [...]string{
	"271_creation_workbench.sql",
	"272_workbench_result_recovery.sql",
	"273_workbench_media_staging.sql",
	"274_workbench_generation_retention.sql",
	"275_workbench_stream_progress.sql",
	"276_workbench_pending_inputs.sql",
	"277_workbench_text_conversations.sql",
	"278_remove_workbench.sql",
	"279_shared_balance_codes.sql",
}

func isProjectMigration(name string) bool { return slices.Contains(projectMigrations[:], name) }

func isVideoTaskMigration(name string) bool {
	return name == videoRequestPriceTiersMigration || name == videoGenerationTasksMigration || name == videoBillingMetadataMigration || name == videoTaskOwnershipMigration
}

func isAccountTempUnschedulableMigration(name string) bool {
	return name == accountTempUnschedulableProtectionMigration || name == accountTempUnschedulableRevisionMigration
}

func TestBaselineV0223MigrationIdentity(t *testing.T) {
	names, err := fs.Glob(FS, "*.sql")
	require.NoError(t, err)
	require.Len(t, names, currentMigrationCount)
	require.Equal(t, append([]string{
		baselineV0223UltrafastMultiplierMigration,
		accountTempUnschedulableProtectionMigration,
		baselineV0232ImagePrice8KMigration,
		accountTempUnschedulableRevisionMigration,
		baselineV0233ImageUsage8KMigration,
		groupLifecycleMigration,
		baselineV0234OpsAlertSilencesMigration,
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
		videoGenerationTasksMigration,
		videoBillingMetadataMigration,
		videoTaskOwnershipMigration,
		supportTicketMessageEditsMigration,
	}, projectMigrations[:]...), names[len(names)-22-len(projectMigrations):])
	data, err := FS.ReadFile(baselineV0223UltrafastMultiplierMigration)
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	require.Equal(t, "01eb249a933e5c3bef3a8e2106098abf56d20a5f2890fcc6490b1f83ec05687f", hex.EncodeToString(sum[:]))
	data, err = FS.ReadFile(accountTempUnschedulableProtectionMigration)
	require.NoError(t, err)
	sum = sha256.Sum256(data)
	require.Equal(t, "33b93cd085c5667f93d79fc2535779396765e9e5abf054f092e2473075f587e5", hex.EncodeToString(sum[:]))
}

func TestVideoTaskMigrationIdentity(t *testing.T) {
	for name, want := range map[string]string{
		videoRequestPriceTiersMigration: "d430c6448a52c75ba05357fdf0db57103ef07d972787917dcc04f45f949cf1de",
		videoGenerationTasksMigration:   "978971055837f0be32b7335758d8afced0360524dc2a320e105ad9f5075d0a23",
		videoBillingMetadataMigration:   "703e1f7ccd31edef6260a8d607897035644190e9cb188a3fabe2d6b0ab1c2891",
		videoTaskOwnershipMigration:     "e5a6630f5d6c8a97b604349b7c258adfb1d931910f98feccf9b65f340b6ca57b",
	} {
		data, err := FS.ReadFile(name)
		require.NoError(t, err)
		sum := sha256.Sum256(data)
		require.Equal(t, want, hex.EncodeToString(sum[:]), name)
	}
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

func TestBaselineV0233MigrationIdentity(t *testing.T) {
	names, err := fs.Glob(FS, "254_*.sql")
	require.NoError(t, err)
	require.Equal(t, []string{accountTempUnschedulableRevisionMigration, baselineV0233ImageUsage8KMigration}, names)
	content, err := FS.ReadFile(baselineV0233ImageUsage8KMigration)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	require.Equal(t, "98b5ea7a0c04d0186d6969432a425321ac02dfea9d3a39584b131552f02ac968", hex.EncodeToString(sum[:]))
}

func TestBaselineV0234MigrationIdentity(t *testing.T) {
	names, err := fs.Glob(FS, "255_*.sql")
	require.NoError(t, err)
	require.Equal(t, []string{groupLifecycleMigration, baselineV0234OpsAlertSilencesMigration}, names)
	content, err := FS.ReadFile(baselineV0234OpsAlertSilencesMigration)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	require.Equal(t, "e19bd2e9ad3c46f965767cd5b34bfbbe01c46994da5213dcffd018b93ef5ed29", hex.EncodeToString(sum[:]))
}
