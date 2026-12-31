//go:build (unit && postgres) || integration

package repository

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	dbmigrations "github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

const (
	baselineV0228OllamaCloudMonitorMigration = "243_ollama_cloud_channel_monitor_provider.sql"
	baselineV0232ImagePrice8KMigration       = "253_group_image_price_8k.sql"
	baselineV0233ImageUsage8KMigration       = "254_allow_8k_image_usage.sql"
	baselineV0234OpsAlertSilencesMigration   = "255_recreate_ops_alert_silences.sql"
	baselineV0228MigrationCount              = 316
	extendedMediaResolutionMigration         = "256_group_extended_media_resolution_pricing.sql"
	groupModelTypeMigration                  = "257_group_model_type.sql"
	groupDisplayPlatformMigration            = "258_group_custom_display_platform.sql"
	groupDisplayPlatformIconsMigration       = "259_group_display_platform_icons.sql"
	referenceImagePricingMigration           = "260_reference_image_pricing.sql"
	audioDurationPricingMigration            = "261_audio_duration_pricing.sql"
	audioGenerationTasksMigration            = "262_audio_generation_tasks.sql"
	channelOriginalCurrencyMigration         = "263_channel_pricing_original_currency.sql"
	modelPlazaOriginalPriceSourceMigration   = "264_group_model_plaza_original_price_source.sql"
	supportTicketMigration                   = "265_support_tickets.sql"
	videoRequestPriceTiersMigration          = "266_video_request_price_tiers.sql"
	videoGenerationTasksMigration            = "267_video_generation_tasks.sql"
	videoBillingMetadataMigration            = "268_video_billing_metadata.sql"
	videoTaskOwnershipMigration              = "269_video_task_ownership.sql"
	supportTicketMessageEditsMigration       = "270_support_ticket_message_edits.sql"
	currentMigrationCount                    = baselineV0228MigrationCount + 18 + len(projectMigrationNames)
)

// Keep both historical schemas intact, particularly the one without media
// tables. Only the current projection may apply the project migrations.
var projectMigrationNames = [...]string{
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

type baselineV0228MigrationRecord struct {
	Checksum  string
	AppliedAt time.Time
}

func TestPostgresBaselineV0228Migrations(t *testing.T) {
	for _, upgrade := range []bool{false, true} {
		name := "fresh database"
		if upgrade {
			name = "existing migration history"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			db := openBaselineV0228Postgres(t, ctx)
			readLedger := func() map[string]baselineV0228MigrationRecord {
				t.Helper()
				rows, err := db.QueryContext(ctx, `SELECT filename, checksum, applied_at FROM schema_migrations`)
				require.NoError(t, err)
				defer func() { _ = rows.Close() }()
				ledger := make(map[string]baselineV0228MigrationRecord)
				for rows.Next() {
					var name string
					var entry baselineV0228MigrationRecord
					require.NoError(t, rows.Scan(&name, &entry.Checksum, &entry.AppliedAt))
					ledger[name] = entry
				}
				require.NoError(t, rows.Err())
				return ledger
			}
			readConfig := func() string {
				t.Helper()
				var config string
				require.NoError(t, db.QueryRowContext(ctx, `SELECT to_jsonb(channel_monitor_v2_config)::text FROM channel_monitor_v2_config WHERE id = 1`).Scan(&config))
				return config
			}

			var oldLedger map[string]baselineV0228MigrationRecord
			var preFinalLedger map[string]baselineV0228MigrationRecord
			var legacyTicketMessageID int64
			var oldConfig string
			var oldRows string
			readOldRows := func() string {
				t.Helper()
				var data string
				require.NoError(t, db.QueryRowContext(ctx, `
					SELECT jsonb_build_array(to_jsonb(m), to_jsonb(t))::text
					FROM channel_monitors m JOIN channel_monitor_request_templates t ON m.template_id = t.id
					WHERE m.name = 'legacy'
				`).Scan(&data))
				return data
			}
			insertMonitor := func(name, provider string, templateID any) error {
				_, err := db.ExecContext(ctx, `
					INSERT INTO channel_monitors (name, provider, endpoint, api_key_encrypted, primary_model, interval_seconds, created_by, template_id)
					VALUES ($1, $2, 'https://fixture.test', 'fixture', 'fixture', 60, 1, $3)
				`, name, provider, templateID)
				return err
			}
			insertTemplate := func(name, provider string) (int64, error) {
				var id int64
				err := db.QueryRowContext(ctx, `
					INSERT INTO channel_monitor_request_templates (name, provider) VALUES ($1, $2) RETURNING id
				`, name, provider).Scan(&id)
				return id, err
			}
			requireRejected := func(err error, constraint string) {
				t.Helper()
				var pgErr *pq.Error
				require.ErrorAs(t, err, &pgErr)
				require.Equal(t, pq.ErrorCode("23514"), pgErr.Code)
				require.Equal(t, constraint, pgErr.Constraint)
			}
			if upgrade {
				names, err := fs.Glob(dbmigrations.FS, "*.sql")
				require.NoError(t, err)
				prior := make(fstest.MapFS)
				for _, name := range names {
					if name != baselineV0234OpsAlertSilencesMigration && name != baselineV0233ImageUsage8KMigration && name != baselineV0232ImagePrice8KMigration && name != baselineV0228OllamaCloudMonitorMigration && name != extendedMediaResolutionMigration && name != groupModelTypeMigration && name != groupDisplayPlatformMigration && name != groupDisplayPlatformIconsMigration && name != referenceImagePricingMigration &&
						name != audioDurationPricingMigration && name != audioGenerationTasksMigration && name != channelOriginalCurrencyMigration && name != modelPlazaOriginalPriceSourceMigration && name != supportTicketMigration && name != videoRequestPriceTiersMigration &&
						name != videoGenerationTasksMigration && name != videoBillingMetadataMigration && name != videoTaskOwnershipMigration && name != supportTicketMessageEditsMigration && !slices.Contains(projectMigrationNames[:], name) {
						data, err := dbmigrations.FS.ReadFile(name)
						require.NoError(t, err)
						prior[name] = &fstest.MapFile{Data: data}
					}
				}
				require.NoError(t, applyMigrationsFS(ctx, db, prior))
				oldLedger = readLedger()
				require.Len(t, oldLedger, baselineV0228MigrationCount-1)
				require.Contains(t, oldLedger, "243_finalize_retired_schema_hygiene.sql")
				require.Contains(t, oldLedger, "243_gemini_cached_contents.sql")
				require.Contains(t, oldLedger, "255_group_lifecycle_cleanup.sql")
				_, err = db.ExecContext(ctx, `INSERT INTO groups (name, platform, display_category) VALUES ('legacy model type', 'openai', 'domestic')`)
				require.NoError(t, err)
				legacyTemplateID, err := insertTemplate("legacy", "anthropic")
				require.NoError(t, err)
				require.NoError(t, insertMonitor("legacy", "anthropic", legacyTemplateID))
				oldRows = readOldRows()
				oldConfig = readConfig()
				_, err = insertTemplate("new", "ollama_cloud")
				requireRejected(err, "channel_monitor_request_templates_provider_check")
				requireRejected(insertMonitor("new", "ollama_cloud", nil), "channel_monitors_provider_check")

				// Exercise the deployed audio-only schema, then the initial public-ID
				// ledger, before applying the alias and source identity backfill.
				for _, name := range names {
					if name == baselineV0234OpsAlertSilencesMigration || name == baselineV0233ImageUsage8KMigration || name == videoGenerationTasksMigration || name == videoBillingMetadataMigration || name == videoTaskOwnershipMigration || name == supportTicketMessageEditsMigration || slices.Contains(projectMigrationNames[:], name) {
						continue
					}
					data, err := dbmigrations.FS.ReadFile(name)
					require.NoError(t, err)
					prior[name] = &fstest.MapFile{Data: data}
				}
				require.NoError(t, applyMigrationsFS(ctx, db, prior))
				// The deployed ticket schema exists at migration 265, before
				// migration 270 adds editing metadata to existing message rows.
				var ticketID int64
				require.NoError(t, db.QueryRowContext(ctx, `
					INSERT INTO support_tickets(number,user_id,category_id,category_name,subject,status,priority,last_sequence,last_public_sequence)
					SELECT 'legacy-ticket',1,id,name,'Legacy subject','closed','normal',1,1 FROM support_ticket_categories WHERE seed_key='api'
					RETURNING id`).Scan(&ticketID))
				require.NoError(t, db.QueryRowContext(ctx, `
					INSERT INTO support_ticket_messages(ticket_id,sequence,public_sequence,author_id,author_role,author_name,actor_scope,visibility,body)
					VALUES($1,1,1,1,'user','Legacy owner','user:1','public','Legacy message') RETURNING id`, ticketID).Scan(&legacyTicketMessageID))
				var editedColumnExists bool
				require.NoError(t, db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.columns
					WHERE table_schema='public' AND table_name='support_ticket_messages' AND column_name='edited_at')`).Scan(&editedColumnExists))
				require.False(t, editedColumnExists)
				_, err = db.ExecContext(ctx, `INSERT INTO audio_generation_tasks(task_id,upstream_id,user_id,api_key_id,group_id,account_id,snapshot,state,duration_ms) VALUES('legacy-audio','legacy-source',1,2,3,4,'{}','settled',5000)`)
				require.NoError(t, err)
				for _, name := range []string{videoGenerationTasksMigration, videoBillingMetadataMigration} {
					data, err := dbmigrations.FS.ReadFile(name)
					require.NoError(t, err)
					prior[name] = &fstest.MapFile{Data: data}
				}
				require.NoError(t, applyMigrationsFS(ctx, db, prior))
				_, err = db.ExecContext(ctx, `INSERT INTO audio_generation_tasks(task_id,user_id,api_key_id,group_id,account_id,snapshot,state,duration_ms,video_protocol,video_id) VALUES('legacy-video',1,2,3,4,'{"Video":{"Protocol":"grok"}}','pending',NULL,'grok','legacy-job')`)
				require.NoError(t, err)
				_, err = db.ExecContext(ctx, `INSERT INTO payment_orders (user_id,amount,pay_amount,recharge_code,expires_at)
                    VALUES (1,10,10,'order-ref',now());
                    INSERT INTO redeem_codes (code,type,value,status) VALUES
                    ('order-ref','balance',10,'used'), ('adjust','admin_balance',10,'used'),
                    ('limit','admin_concurrency',1,'used'), ('PAY-genuine','balance',10,'used')`)
				require.NoError(t, err)
				preFinalLedger = readLedger()
				require.Contains(t, preFinalLedger, supportTicketMigration)
				require.NotContains(t, preFinalLedger, supportTicketMessageEditsMigration)
				require.Len(t, preFinalLedger, currentMigrationCount-4-len(projectMigrationNames))
			}

			require.NoError(t, ApplyMigrations(ctx, db))
			if upgrade {
				var internal, visible int
				require.NoError(t, db.QueryRowContext(ctx, `SELECT
                    count(*) FILTER (WHERE internal_credit AND code IN ('order-ref','adjust','limit')),
                    count(*) FILTER (WHERE NOT internal_credit AND code='PAY-genuine')
                    FROM redeem_codes`).Scan(&internal, &visible))
				require.Equal(t, 3, internal)
				require.Equal(t, 1, visible)
			}
			after := readLedger()
			require.Len(t, after, currentMigrationCount)
			var userID, keyID, accountID int64
			require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO users (email, password_hash)
				VALUES ('image-usage@example.test','fixture') RETURNING id`).Scan(&userID))
			require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO api_keys (user_id, key, name)
				VALUES ($1,'sk-8k-migration','8k usage') RETURNING id`, userID).Scan(&keyID))
			require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO accounts (name, platform, type, credentials)
				VALUES ('8k usage','openai','apikey','{}') RETURNING id`).Scan(&accountID))
			insertUsage := func(size any, mode string, videoCount int) error {
				_, err := db.ExecContext(ctx, `INSERT INTO usage_logs (
					user_id, api_key_id, account_id, model, image_count, image_size, billing_mode, video_count
				) VALUES ($1,$2,$3,'fixture',1,$4,$5,$6)`, userID, keyID, accountID, size, mode, videoCount)
				return err
			}
			require.NoError(t, insertUsage("8K", "image", 0))
			requireRejected(insertUsage("16K", "image", 0), "usage_logs_image_billing_size_check")
			requireRejected(insertUsage(nil, "image", 0), "usage_logs_image_billing_size_check")
			require.NoError(t, insertUsage(nil, "video", 0))
			require.NoError(t, insertUsage(nil, "token", 1))
			for _, name := range append([]string{baselineV0233ImageUsage8KMigration, baselineV0234OpsAlertSilencesMigration}, projectMigrationNames[:]...) {
				require.NotContains(t, oldLedger, name)
				require.NotContains(t, preFinalLedger, name)
				data, err := dbmigrations.FS.ReadFile(name)
				require.NoError(t, err)
				hash := sha256.Sum256([]byte(strings.TrimSpace(string(data))))
				require.Equal(t, hex.EncodeToString(hash[:]), after[name].Checksum, "%s checksum", name)
				require.False(t, after[name].AppliedAt.IsZero(), "%s applied_at", name)
			}
			for name, entry := range oldLedger {
				require.Equal(t, entry, after[name], "Preserve checksum and applied_at for %s", name)
			}
			for name, entry := range preFinalLedger {
				require.Equal(t, entry, after[name], "Preserve staged checksum and applied_at for %s", name)
			}
			migration, err := dbmigrations.FS.ReadFile(baselineV0228OllamaCloudMonitorMigration)
			require.NoError(t, err)
			sum := sha256.Sum256([]byte(strings.TrimSpace(string(migration))))
			entry := after[baselineV0228OllamaCloudMonitorMigration]
			require.Equal(t, hex.EncodeToString(sum[:]), entry.Checksum)
			require.False(t, entry.AppliedAt.IsZero())
			mediaMigration, err := dbmigrations.FS.ReadFile(extendedMediaResolutionMigration)
			require.NoError(t, err)
			mediaSum := sha256.Sum256([]byte(strings.TrimSpace(string(mediaMigration))))
			require.Equal(t, hex.EncodeToString(mediaSum[:]), after[extendedMediaResolutionMigration].Checksum)
			var mediaColumns int
			require.NoError(t, db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM information_schema.columns
				WHERE table_schema = 'public' AND table_name = 'groups' AND is_nullable = 'YES'
				  AND data_type = 'numeric' AND numeric_precision = 20 AND numeric_scale = 8
				  AND column_name IN ('image_price_8k', 'video_price_768p', 'video_price_960p', 'video_price_1440p')
			`).Scan(&mediaColumns))
			require.Equal(t, 4, mediaColumns)
			require.Contains(t, after, referenceImagePricingMigration)
			require.Contains(t, after, audioDurationPricingMigration)
			require.Contains(t, after, audioGenerationTasksMigration)
			require.Contains(t, after, channelOriginalCurrencyMigration)
			priceSourceMigration, err := dbmigrations.FS.ReadFile(modelPlazaOriginalPriceSourceMigration)
			require.NoError(t, err)
			priceSourceSum := sha256.Sum256([]byte(strings.TrimSpace(string(priceSourceMigration))))
			require.Equal(t, hex.EncodeToString(priceSourceSum[:]), after[modelPlazaOriginalPriceSourceMigration].Checksum)
			require.False(t, after[modelPlazaOriginalPriceSourceMigration].AppliedAt.IsZero())
			ticketMigration, err := dbmigrations.FS.ReadFile(supportTicketMigration)
			require.NoError(t, err)
			ticketSum := sha256.Sum256([]byte(strings.TrimSpace(string(ticketMigration))))
			require.Equal(t, hex.EncodeToString(ticketSum[:]), after[supportTicketMigration].Checksum)
			editedMigration, err := dbmigrations.FS.ReadFile(supportTicketMessageEditsMigration)
			require.NoError(t, err)
			editedSum := sha256.Sum256([]byte(strings.TrimSpace(string(editedMigration))))
			require.Equal(t, hex.EncodeToString(editedSum[:]), after[supportTicketMessageEditsMigration].Checksum)
			require.False(t, after[supportTicketMessageEditsMigration].AppliedAt.IsZero())
			var editedColumnValid bool
			require.NoError(t, db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.columns
				WHERE table_schema='public' AND table_name='support_ticket_messages' AND column_name='edited_at'
				AND data_type='timestamp with time zone' AND is_nullable='YES')`).Scan(&editedColumnValid))
			require.True(t, editedColumnValid)
			if upgrade {
				var body string
				var editedAt sql.NullTime
				require.NoError(t, db.QueryRowContext(ctx, "SELECT body,edited_at FROM support_ticket_messages WHERE id=$1", legacyTicketMessageID).Scan(&body, &editedAt))
				require.Equal(t, "Legacy message", body)
				require.False(t, editedAt.Valid)
			}
			require.Contains(t, after, videoRequestPriceTiersMigration)
			for _, name := range []string{videoGenerationTasksMigration, videoBillingMetadataMigration, videoTaskOwnershipMigration} {
				data, err := dbmigrations.FS.ReadFile(name)
				require.NoError(t, err)
				sum := sha256.Sum256([]byte(strings.TrimSpace(string(data))))
				require.Equal(t, hex.EncodeToString(sum[:]), after[name].Checksum)
				require.False(t, after[name].AppliedAt.IsZero())
			}
			var videoColumns int
			require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='public' AND (
 (table_name='usage_logs' AND column_name IN ('video_request_resolution','video_request_duration_seconds','video_pricing_unit','video_actual_resolution','video_actual_duration_seconds','account_stats_cost_unknown','video_profit_deviation') AND is_nullable='YES')
 OR (table_name='audio_generation_tasks' AND column_name IN ('video_id','video_protocol','video_upstream_id') AND is_nullable='YES')
 OR (table_name IN ('usage_dashboard_hourly','usage_dashboard_daily') AND column_name='account_cost_unknown_count' AND is_nullable='NO'))`).Scan(&videoColumns))
			require.Equal(t, 12, videoColumns)
			if upgrade {
				repo := NewAudioTaskRepository(db)
				audio, err := repo.Get(ctx, "legacy-audio")
				require.NoError(t, err)
				require.Equal(t, "legacy-source", audio.UpstreamID)
				require.Empty(t, audio.PublicID)
				require.Equal(t, int64(5000), audio.DurationMS)
				require.Nil(t, audio.Snapshot.Video)
				video, err := repo.FindVideo(ctx, "grok", "legacy-job", 1, 2, 3)
				require.NoError(t, err)
				require.Equal(t, "legacy-job", video.PublicID)
				require.Equal(t, "legacy-job", video.UpstreamID)
				require.Equal(t, "pending", video.State)
			}

			var tierColumns int
			require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='public' AND table_name IN ('channel_model_pricing','channel_account_stats_model_pricing') AND column_name='video_request_price_tiers' AND data_type='jsonb' AND is_nullable='NO'`).Scan(&tierColumns))
			require.Equal(t, 2, tierColumns)
			var ticketCategories int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM support_ticket_categories").Scan(&ticketCategories))
			require.Equal(t, 6, ticketCategories)
			var referenceColumns int
			require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns
                WHERE table_schema = 'public' AND (
                    (table_name = 'channel_model_pricing' AND column_name IN ('free_reference_images', 'excess_image_price') AND is_nullable = 'YES')
                    OR (table_name = 'usage_logs' AND column_name = 'reference_image_count' AND is_nullable = 'YES')
                    OR (table_name = 'usage_logs' AND column_name = 'reference_image_cost' AND is_nullable = 'NO')
                )`).Scan(&referenceColumns))
			require.Equal(t, 4, referenceColumns)

			if upgrade {
				var modelType, displayCategory, priceSource string
				require.NoError(t, db.QueryRowContext(ctx, `SELECT model_type, display_category, model_plaza_original_price_source FROM groups WHERE name = 'legacy model type'`).Scan(&modelType, &displayCategory, &priceSource))
				require.Equal(t, "text", modelType)
				require.Equal(t, "domestic", displayCategory)
				require.Equal(t, "channel", priceSource)
			}
			var displayCategorySize int
			require.NoError(t, db.QueryRowContext(ctx, `
				SELECT character_maximum_length FROM information_schema.columns
				WHERE table_schema = 'public' AND table_name = 'groups' AND column_name = 'display_category'
			`).Scan(&displayCategorySize))
			require.Equal(t, 64, displayCategorySize)
			custom := "custom:" + strings.Repeat("界", 48)
			var stored, priceSource string
			require.NoError(t, db.QueryRowContext(ctx, `
				INSERT INTO groups (name, platform, display_category)
				VALUES ('custom display platform', 'openai', $1) RETURNING display_category, model_plaza_original_price_source
			`, custom).Scan(&stored, &priceSource))
			require.Equal(t, custom, stored)
			require.Equal(t, "channel", priceSource)

			for _, modelType := range []string{"text", "image", "audio", "video"} {
				_, err := db.ExecContext(ctx, `INSERT INTO groups (name, platform, model_type) VALUES ($1, 'openai', $1)`, modelType)
				require.NoError(t, err)
			}
			_, err = db.ExecContext(ctx, `INSERT INTO groups (name, platform, model_type) VALUES ('invalid type', 'openai', 'invalid')`)
			requireRejected(err, "groups_model_type_check")

			config := readConfig()
			for _, platform := range []string{"typesafe", "command_code", "cline", "composite"} {
				require.Contains(t, config, platform)
			}
			if upgrade {
				require.Equal(t, oldConfig, config)
				require.Equal(t, oldRows, readOldRows())
			}
			for _, name := range []string{"channel_monitors_provider_check", "channel_monitor_request_templates_provider_check"} {
				var validated bool
				require.NoError(t, db.QueryRowContext(ctx, `SELECT convalidated FROM pg_constraint WHERE conname = $1`, name).Scan(&validated))
				require.True(t, validated, name)
			}
			var removedConstraints int
			require.NoError(t, db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM pg_constraint WHERE conname IN ('user_platform_quotas_platform_check', 'composite_model_routes_target_platform_check')
			`).Scan(&removedConstraints))
			require.Zero(t, removedConstraints)
			for _, provider := range []string{"ollama_cloud", "openai", "opencode_go"} {
				id, err := insertTemplate("allowed", provider)
				require.NoError(t, err)
				require.NoError(t, insertMonitor("allowed", provider, id))
			}
			_, err = insertTemplate("unknown", "unknown")
			requireRejected(err, "channel_monitor_request_templates_provider_check")
			requireRejected(insertMonitor("unknown", "unknown", nil), "channel_monitors_provider_check")

			db.SetMaxIdleConns(0)
			require.NoError(t, ApplyMigrations(ctx, db))
			require.Equal(t, after, readLedger())
			require.Equal(t, config, readConfig())
		})
	}
}

func openBaselineV0228Postgres(t *testing.T, ctx context.Context) *sql.DB {
	t.Helper()
	dsn := os.Getenv("CHANNEL_DETECTION_TEST_DSN")
	if dsn == "" {
		t.Skip("set CHANNEL_DETECTION_TEST_DSN to an isolated PostgreSQL database")
	}
	if strings.HasPrefix(dsn, "postgres:") || strings.HasPrefix(dsn, "postgresql:") {
		var err error
		dsn, err = pq.ParseURL(dsn)
		require.NoError(t, err)
	}
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close() })

	var token [8]byte
	_, err = rand.Read(token[:])
	require.NoError(t, err)
	name := "vanilla_migration_v0228_" + hex.EncodeToString(token[:])
	_, err = admin.ExecContext(ctx, "CREATE DATABASE "+pq.QuoteIdentifier(name))
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := admin.ExecContext(ctx, "DROP DATABASE "+pq.QuoteIdentifier(name)+" WITH (FORCE)")
		require.NoError(t, err)
	})
	db, err := sql.Open("postgres", dsn+" dbname="+name)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	var connected string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_database()").Scan(&connected))
	require.Equal(t, name, connected)
	return db
}

func TestPostgresBaselineV0232MigrationPreservesExisting8KPrice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := openBaselineV0228Postgres(t, ctx)
	names, err := fs.Glob(dbmigrations.FS, "*.sql")
	require.NoError(t, err)
	prior := make(fstest.MapFS)
	for _, name := range names {
		if name == baselineV0232ImagePrice8KMigration || name == baselineV0233ImageUsage8KMigration {
			continue
		}
		content, err := dbmigrations.FS.ReadFile(name)
		require.NoError(t, err)
		prior[name] = &fstest.MapFile{Data: content}
	}
	require.NoError(t, applyMigrationsFS(ctx, db, prior))
	_, err = db.ExecContext(ctx, "INSERT INTO groups(name, platform, image_price_8k) VALUES ('existing 8k rate','openai',0.3402)")
	require.NoError(t, err)
	require.NoError(t, ApplyMigrations(ctx, db))
	var got float64
	require.NoError(t, db.QueryRowContext(ctx, "SELECT image_price_8k FROM groups WHERE name='existing 8k rate'").Scan(&got))
	require.Equal(t, 0.3402, got)
	var checksum string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT checksum FROM schema_migrations WHERE filename=$1", baselineV0232ImagePrice8KMigration).Scan(&checksum))
	content, err := dbmigrations.FS.ReadFile(baselineV0232ImagePrice8KMigration)
	require.NoError(t, err)
	sum := sha256.Sum256([]byte(strings.TrimSpace(string(content))))
	require.Equal(t, hex.EncodeToString(sum[:]), checksum)
	require.NoError(t, ApplyMigrations(ctx, db))
}
