//go:build unit && postgres

package repository

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestPostgresGroupDisplayPlatformIcon(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := openBaselineV0228Postgres(t, ctx)
	require.NoError(t, ApplyMigrations(ctx, db))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	repo := newGroupRepositoryWithSQL(client, db)
	group := func(name, category string) *service.Group {
		return &service.Group{Name: name, Platform: service.PlatformOpenAI, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: 1, DisplayCategory: category}
	}
	icons := func(t *testing.T, expected map[string]string) {
		t.Helper()
		got, err := repo.ListDisplayPlatformIcons(ctx, nil)
		require.NoError(t, err)
		require.Equal(t, expected, got)
	}
	first, second, empty := "one", "two", ""
	t.Run("copy, replace, clear and switch", func(t *testing.T) {
		a := group("First", "custom:Cloud")
		a.DisplayPlatformIcon = &first
		require.NoError(t, repo.Create(ctx, a))
		icons(t, map[string]string{"custom:cloud": "one"})
		b := group("Second", "custom:CLOUD")
		b.Status = service.StatusDisabled
		require.NoError(t, repo.CreateFromSource(ctx, b, a.ID))
		b.DisplayPlatformIcon = &second
		require.NoError(t, repo.Update(ctx, b))
		a.Description = "Unrelated edit"
		require.NoError(t, repo.Update(ctx, a))
		icons(t, map[string]string{"custom:cloud": "two"})
		require.NoError(t, repo.Delete(ctx, a.ID))
		icons(t, map[string]string{"custom:cloud": "two"})
		b.DisplayPlatformIcon = &empty
		require.NoError(t, repo.Update(ctx, b))
		icons(t, map[string]string{})
		b.DisplayPlatformIcon = &first
		require.NoError(t, repo.Update(ctx, b))
		b.DisplayCategory = "openai"
		require.NoError(t, repo.Update(ctx, b))
		icons(t, map[string]string{})
	})
	t.Run("remove last reference, recreate and filter", func(t *testing.T) {
		a := group("Unicode", "custom:İΣ")
		a.DisplayPlatformIcon = &first
		b := group("Unicode variant", "custom:i\u0307ς")
		c := group("Unrelated", "custom:Hidden")
		c.DisplayPlatformIcon = &second
		require.NoError(t, repo.Create(ctx, a))
		require.NoError(t, repo.Create(ctx, b))
		require.NoError(t, repo.Create(ctx, c))
		require.NoError(t, repo.Delete(ctx, a.ID))
		got, err := repo.ListDisplayPlatformIcons(ctx, []service.DisplayPlatformIconRef{{
			GroupID: b.ID, DisplayCategory: b.DisplayCategory, PlatformKey: "custom:i\u0307ς",
		}})
		require.NoError(t, err)
		require.Equal(t, map[string]string{"custom:i\u0307ς": "one"}, got)
		_, err = repo.DeleteCascadeIfEmpty(ctx, b.ID)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, group("Recreated", "custom:İΣ")))
		icons(t, map[string]string{"custom:hidden": "two"})
		require.NoError(t, repo.Delete(ctx, c.ID))
		icons(t, map[string]string{})
	})
	t.Run("rollback and update against latest category", func(t *testing.T) {
		a := group("Moved", "custom:Before")
		a.DisplayPlatformIcon = &first
		require.NoError(t, repo.Create(ctx, a))
		stale, err := repo.GetByIDLite(ctx, a.ID)
		require.NoError(t, err)
		a.DisplayCategory = "custom:After"
		_, err = db.ExecContext(ctx, `ALTER TABLE group_display_platform_icons ADD CONSTRAINT force_error CHECK(data_url <> 'two')`)
		require.NoError(t, err)
		a.DisplayPlatformIcon = &second
		require.ErrorContains(t, repo.Update(ctx, a), "force_error")
		icons(t, map[string]string{"custom:before": "one"})
		saved, err := repo.GetByIDLite(ctx, a.ID)
		require.NoError(t, err)
		require.Equal(t, "custom:Before", saved.DisplayCategory)
		_, err = db.ExecContext(ctx, `ALTER TABLE group_display_platform_icons DROP CONSTRAINT force_error`)
		require.NoError(t, err)
		require.NoError(t, repo.Update(ctx, a))
		stale.KeepDisplayCategory = true
		stale.DisplayPlatformIcon = &first
		require.NoError(t, repo.Update(ctx, stale))
		icons(t, map[string]string{"custom:after": "one"})
		require.NoError(t, repo.Delete(ctx, a.ID))
		stale.DisplayPlatformIcon = &second
		require.ErrorIs(t, repo.Update(ctx, stale), service.ErrGroupNotFound)
		icons(t, map[string]string{})
	})
	t.Run("fallback references can acquire key share during platform edits", func(t *testing.T) {
		a := group("Fallback target", "custom:Before")
		b := group("Fallback source", "")
		require.NoError(t, repo.Create(ctx, a))
		require.NoError(t, repo.Create(ctx, b))
		tx, err := client.Tx(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		a.DisplayCategory = "custom:After"
		require.NoError(t, newGroupRepositoryWithSQL(tx.Client(), tx).Update(ctx, a))
		ref, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = ref.Rollback() }()
		_, err = ref.ExecContext(ctx, `SET LOCAL lock_timeout = '1s'`)
		require.NoError(t, err)
		_, err = ref.ExecContext(ctx, `UPDATE groups SET fallback_group_id=$1 WHERE id=$2`, a.ID, b.ID)
		require.NoError(t, err)
	})
	t.Run("stale public group cannot reveal private icon", func(t *testing.T) {
		plaza := service.NewModelPlazaService(nil, repo, nil, nil, nil, nil)
		a := group("Public", "custom:Qwen")
		require.NoError(t, repo.Create(ctx, a))
		visible := []service.PlazaGroup{{ID: a.ID, DisplayCategory: a.DisplayCategory}}
		checkIcons := func(groups []service.PlazaGroup, want map[string]string) {
			t.Helper()
			got, err := plaza.ListDisplayPlatformIcons(ctx, groups)
			require.NoError(t, err)
			require.Equal(t, want, got)
		}

		// The administrator commits the new icon together with making the
		// only publicly visible group exclusive, after visibility was filtered.
		a.IsExclusive = true
		a.DisplayPlatformIcon = &first
		require.NoError(t, repo.Update(ctx, a))
		shared := map[string]string{"custom:qwen": first}
		icons(t, shared)
		none, err := repo.ListDisplayPlatformIcons(ctx, []service.DisplayPlatformIconRef{})
		require.NoError(t, err)
		require.Empty(t, none)
		checkIcons(visible, map[string]string{})
		checkIcons([]service.PlazaGroup{{ID: a.ID, DisplayCategory: a.DisplayCategory, IsExclusive: true}}, shared)

		b := group("Shared", "custom:QWEN")
		require.NoError(t, repo.Create(ctx, b))
		visible = append(visible, service.PlazaGroup{ID: b.ID, DisplayCategory: b.DisplayCategory})
		checkIcons(visible, shared)
		b.Status = service.StatusDisabled
		require.NoError(t, repo.Update(ctx, b))
		checkIcons(visible, map[string]string{})
		b.Status = service.StatusActive
		b.DisplayCategory = "custom:Moved"
		require.NoError(t, repo.Update(ctx, b))
		checkIcons(visible, map[string]string{})
		b.DisplayCategory = "custom:QWEN"
		require.NoError(t, repo.Update(ctx, b))
		require.NoError(t, repo.Delete(ctx, b.ID))
		checkIcons(visible, map[string]string{})
		require.NoError(t, repo.Delete(ctx, a.ID))
	})
	t.Run("concurrent last departures", func(t *testing.T) {
		a := group("Concurrent A", "custom:Cloud")
		b := group("Concurrent B", "custom:CLOUD")
		a.DisplayPlatformIcon = &first
		require.NoError(t, repo.Create(ctx, a))
		require.NoError(t, repo.Create(ctx, b))
		tx, err := client.Tx(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		a.DisplayCategory = "openai"
		require.NoError(t, newGroupRepositoryWithSQL(tx.Client(), tx).Update(ctx, a))
		result := make(chan error, 1)
		go func() { result <- repo.Delete(ctx, b.ID) }()
		require.Eventually(t, func() bool {
			var waiting bool
			err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks WHERE database=(SELECT oid FROM pg_database WHERE datname=current_database()) AND locktype='advisory' AND NOT granted)`).Scan(&waiting)
			return err == nil && waiting
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, tx.Commit())
		require.NoError(t, <-result)
		icons(t, map[string]string{})
	})
}
