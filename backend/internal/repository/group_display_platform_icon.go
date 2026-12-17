package repository

import (
	"context"
	"errors"
	"sort"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/group"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func (r *groupRepository) ListDisplayPlatformIcons(ctx context.Context, refs []service.DisplayPlatformIconRef) (map[string]string, error) {
	icons := make(map[string]string)
	query := `SELECT platform_key, data_url FROM group_display_platform_icons`
	var args []any
	if refs != nil {
		if len(refs) == 0 {
			return icons, nil
		}
		ids := make([]int64, len(refs))
		categories := make([]string, len(refs))
		exclusive := make([]bool, len(refs))
		keys := make([]string, len(refs))
		for i, ref := range refs {
			ids[i], categories[i] = ref.GroupID, ref.DisplayCategory
			exclusive[i], keys[i] = ref.IsExclusive, ref.PlatformKey
		}
		// Recheck the original visibility attributes in the same snapshot as
		// the image. IN returns each icon once, even for shared platforms.
		query += ` WHERE platform_key IN (
			SELECT ref.platform_key
			FROM unnest($1::bigint[], $2::text[], $3::boolean[], $4::text[])
			    AS ref(group_id, display_category, is_exclusive, platform_key)
			JOIN groups g ON g.id = ref.group_id
				AND g.display_category = ref.display_category COLLATE "C"
				AND g.is_exclusive = ref.is_exclusive
			WHERE g.deleted_at IS NULL AND g.status = $5
		)`
		args = []any{pq.Array(ids), pq.Array(categories), pq.Array(exclusive), pq.Array(keys), service.StatusActive}
	}
	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key, url string
		if err := rows.Scan(&key, &url); err != nil {
			return nil, err
		}
		icons[key] = url
	}
	return icons, rows.Err()
}

func (r *groupRepository) withGroupTx(ctx context.Context, write func(*dbent.Client) error) error {
	tx, err := r.client.Tx(ctx)
	if errors.Is(err, dbent.ErrTxStarted) {
		return write(r.client)
	}
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := write(tx.Client()); err != nil {
		return err
	}
	return tx.Commit()
}

// The group row is already written and locked. Serialize both departures and
// arrivals (including copies without an icon), always in the same key order.
// Under READ COMMITTED a separate query after the lock sees prior commits.
func syncDisplayPlatformIcon(ctx context.Context, client *dbent.Client, before, after string, icon *string) error {
	oldKey := service.DisplayPlatformIconKey(before)
	key := service.DisplayPlatformIconKey(after)
	if key == "" && icon != nil && *icon != "" {
		return infraerrors.BadRequest("INVALID_GROUP_DISPLAY_PLATFORM_ICON", "only custom display platforms support icons")
	}
	if oldKey == key && (icon == nil || key == "") {
		return nil
	}
	keys := []string{key}
	if oldKey != key {
		keys = append(keys, oldKey)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k != "" {
			if _, err := client.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,259))`, k); err != nil {
				return err
			}
		}
	}
	if oldKey != "" && oldKey != key {
		if err := removeUnusedDisplayPlatformIcon(ctx, client, oldKey); err != nil {
			return err
		}
	}
	if icon == nil || key == "" {
		return nil
	}
	if *icon == "" {
		_, err := client.ExecContext(ctx, `DELETE FROM group_display_platform_icons WHERE platform_key=$1`, key)
		return err
	}
	_, err := client.ExecContext(ctx, `INSERT INTO group_display_platform_icons(platform_key,data_url) VALUES($1,$2)
 ON CONFLICT(platform_key) DO UPDATE SET data_url=EXCLUDED.data_url`, key, *icon)
	return err
}

func removeUnusedDisplayPlatformIcon(ctx context.Context, client *dbent.Client, key string) error {
	// SQL lower() depends on the database locale. Compare with the same Unicode
	// normalization used at write time, including disabled (but not deleted) groups.
	categories, err := client.Group.Query().Where(group.DeletedAtIsNil(), group.DisplayCategoryHasPrefix("custom:")).Select(group.FieldDisplayCategory).Strings(ctx)
	if err != nil {
		return err
	}
	for _, category := range categories {
		if service.DisplayPlatformIconKey(category) == key {
			return nil
		}
	}
	_, err = client.ExecContext(ctx, `DELETE FROM group_display_platform_icons WHERE platform_key=$1`, key)
	return err
}
