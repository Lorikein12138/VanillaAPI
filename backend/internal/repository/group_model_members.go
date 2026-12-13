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
	rows, err := db.QueryContext(ctx, `
 SELECT ag.group_id, a.id, a.platform, a.type,
        jsonb_build_object('model_mapping', a.credentials->'model_mapping',
                           'oauth_type', a.credentials->'oauth_type'),
        jsonb_build_object('openai_passthrough', a.extra->'openai_passthrough',
                           'openai_oauth_passthrough', a.extra->'openai_oauth_passthrough')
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
		if err := rows.Scan(&gid, &a.ID, &a.Platform, &a.Type, &credentials, &extra); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(credentials, &a.Credentials); err != nil {
			return nil, fmt.Errorf("decode model mapping for account %d: %w", a.ID, err)
		}
		if err := json.Unmarshal(extra, &a.Extra); err != nil {
			return nil, fmt.Errorf("decode passthrough for account %d: %w", a.ID, err)
		}
		out[gid] = append(out[gid], a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
