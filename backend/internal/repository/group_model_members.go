package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// ListGroupModelMembers returns only model discovery inputs. Do not pass these
// partial accounts to scheduling or authentication. Paused members still
// declare models, while deleted members must never contribute.
func (r *accountRepository) ListGroupModelMembers(ctx context.Context, groupIDs []int64) (map[int64][]service.Account, error) {
	return r.listModelMembers(ctx, groupIDs, false)
}

// ListPlazaModelMembers includes availability and protocol settings, but never
// credentials used for authentication. The administrator directory deliberately
// retains its lighter, declaration-only projection.
func (r *accountRepository) ListPlazaModelMembers(ctx context.Context, groupIDs []int64) (map[int64][]service.Account, error) {
	return r.listModelMembers(ctx, groupIDs, true)
}
func (r *accountRepository) listModelMembers(ctx context.Context, groupIDs []int64, plaza bool) (map[int64][]service.Account, error) {
	ids := uniquePositiveInt64s(groupIDs)
	out := make(map[int64][]service.Account, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	scoped := r.accountTransactionScope(ctx)
	db := scoped.sql
	if db == nil {
		db = scoped.client
	}
	projection := `
 SELECT ag.group_id, a.id, a.platform, a.type,
        jsonb_build_object('model_mapping', a.credentials->'model_mapping',
                           'oauth_type', a.credentials->'oauth_type'),
        jsonb_build_object('openai_passthrough', a.extra->'openai_passthrough',
                           'openai_oauth_passthrough', a.extra->'openai_oauth_passthrough')`
	if plaza {
		projection += `,
 a.status, a.schedulable, a.auto_pause_on_expired, a.expires_at, a.overload_until,
 a.rate_limit_reset_at, a.temp_unschedulable_until, a.rate_multiplier,
 jsonb_build_object('has_api_key', COALESCE(jsonb_typeof(a.credentials->'api_key')='string' AND (a.credentials->>'api_key') ~ '[^[:space:]]',false),
 'base_url',a.credentials->'base_url','openai_capabilities',a.credentials->'openai_capabilities'),
 (SELECT COALESCE(jsonb_object_agg(k,v),'{}'::jsonb)
 FROM jsonb_each(a.extra) AS fields(k,v)
 WHERE k IN ('openai_audio_speech_enabled','openai_image_tasks_enabled','openai_video_generations_enabled',
 'privacy_mode','openai_image_size_tiers','model_rate_limits','openai_passthrough_model_filter','quota_limit','quota_used','quota_daily_limit','quota_daily_used',
 'quota_daily_start','quota_daily_reset_mode','quota_daily_reset_hour','quota_weekly_limit','quota_weekly_used',
 'quota_weekly_start','quota_weekly_reset_mode','quota_weekly_reset_day','quota_weekly_reset_hour','quota_reset_timezone'))
 `
	}
	rows, err := db.QueryContext(ctx, projection+`
 FROM account_groups ag JOIN accounts a ON a.id = ag.account_id
 WHERE ag.group_id = ANY($1) AND a.deleted_at IS NULL
 ORDER BY ag.group_id, ag.priority, a.priority, a.id`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var gid int64
		var a service.Account
		var credentials, extra []byte
		dest := []any{&gid, &a.ID, &a.Platform, &a.Type, &credentials, &extra}
		var caps, availability []byte
		if plaza {
			dest = append(dest, &a.Status, &a.Schedulable, &a.AutoPauseOnExpired, &a.ExpiresAt, &a.OverloadUntil, &a.RateLimitResetAt, &a.TempUnschedulableUntil, &a.RateMultiplier, &caps, &availability)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(credentials, &a.Credentials); err != nil {
			return nil, fmt.Errorf("decode model mapping for account %d: %w", a.ID, err)
		}
		if err := json.Unmarshal(extra, &a.Extra); err != nil {
			return nil, fmt.Errorf("decode passthrough for account %d: %w", a.ID, err)
		}
		if plaza {
			if err := json.Unmarshal(caps, &a.Credentials); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(availability, &a.Extra); err != nil {
				return nil, err
			}
		}
		out[gid] = append(out[gid], a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
