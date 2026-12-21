//go:build unit && postgres

package repository

import (
	"context"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestNarrowGroupPostgresScopeAndConcurrentColumns(t *testing.T) {
	db, otherDB := openDetectionTestDatabases(t)
	ctx := t.Context()
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	other := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, otherDB)))
	require.NoError(t, client.Schema.Create(ctx))
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS scheduler_outbox(id BIGSERIAL PRIMARY KEY,event_type TEXT,account_id BIGINT,group_id BIGINT,payload JSONB,dedup_key TEXT);CREATE UNIQUE INDEX IF NOT EXISTS narrow_outbox_dedup ON scheduler_outbox(dedup_key) WHERE dedup_key IS NOT NULL;`)
	require.NoError(t, err)
	makeGroup := func(platform, name string) int64 {
		return client.Group.Create().SetName(name).SetPlatform(platform).SetRateMultiplier(9).SetImagePrice8k(5).SaveX(ctx).ID
	}
	groupID, wrongPlatform, otherID := makeGroup("openai", "allowed"), makeGroup("anthropic", "platform forbidden"), makeGroup("openai", "other group")
	repo, repo2 := newGroupRepositoryWithSQL(client, db), newGroupRepositoryWithSQL(other, otherDB)
	principal := &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{Permissions: []string{"groups.presentation.write", "groups.multimedia-pricing.write"}, GroupIDs: []int64{groupID, wrongPlatform}, Platforms: []string{"openai"}}}}}
	scoped := adminaccess.WithPrincipal(ctx, principal)
	change := func(g *service.Group) error { g.ModelPlazaOriginalPriceSource = "catalog"; return nil }
	for _, id := range []int64{wrongPlatform, otherID} {
		_, err = repo.UpdateGroupNarrow(scoped, id, "presentation", change)
		require.Equal(t, 404, infraerrors.Code(err))
	}
	_, err = repo.UpdateGroupNarrow(scoped, groupID, "display-icon", change)
	require.Equal(t, 403, infraerrors.Code(err))
	started, resume := make(chan struct{}), make(chan struct{})
	errs := make(chan error, 2)
	go func() {
		_, err := repo.UpdateGroupNarrow(scoped, groupID, "presentation", func(g *service.Group) error {
			close(started)
			<-resume
			g.ModelPlazaOriginalPriceSource = "catalog"
			return nil
		})
		errs <- err
	}()
	<-started
	go func() {
		_, err := repo2.UpdateGroupNarrow(scoped, groupID, "multimedia-pricing", func(g *service.Group) error { g.ImagePrice8K = nil; g.VideoPrice1080P = new(0.0); return nil })
		errs <- err
	}()
	close(resume)
	for range 2 {
		require.NoError(t, <-errs)
	}
	row, err := client.Group.Get(ctx, groupID)
	require.NoError(t, err)
	require.Equal(t, "catalog", row.ModelPlazaOriginalPriceSource)
	require.Equal(t, 9.0, row.RateMultiplier)
	require.Nil(t, row.ImagePrice8k)
	require.NotNil(t, row.VideoPrice1080p)
	require.Zero(t, *row.VideoPrice1080p)
	_, err = db.Exec(`DROP TABLE scheduler_outbox`)
	require.NoError(t, err)
	_, err = repo.UpdateGroupNarrow(scoped, groupID, "presentation", func(g *service.Group) error { g.ModelPlazaOriginalPriceSource = "channel"; return nil })
	require.Error(t, err)
	row, err = client.Group.Get(ctx, groupID)
	require.NoError(t, err)
	require.Equal(t, "catalog", row.ModelPlazaOriginalPriceSource)
}

func TestDetectionFeaturePostgresConcurrentEnableKeepsEpoch(t *testing.T) {
	db, otherDB := openDetectionTestDatabases(t)
	ctx := context.Background()
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	other := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, otherDB)))
	require.NoError(t, client.Schema.Create(ctx))
	first, second := NewSettingRepository(client), NewSettingRepository(other)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, r := range []service.SettingRepository{first, second} {
		wg.Go(func() {
			token := []string{"first", "second"}[i]
			errs <- r.SetMultiple(ctx, map[string]string{service.SettingKeyChannelDetectionFeature: token, "fixture_" + token: "ok"})
		})
	}
	wg.Wait()
	for range 2 {
		require.NoError(t, <-errs)
	}
	existing, err := first.Get(ctx, service.SettingKeyChannelDetectionFeature)
	require.NoError(t, err)
	require.Contains(t, []string{"first", "second"}, existing.Value)
	time.Sleep(time.Millisecond)
	require.NoError(t, second.SetMultiple(ctx, map[string]string{service.SettingKeyChannelDetectionFeature: "third"}))
	same, err := first.Get(ctx, service.SettingKeyChannelDetectionFeature)
	require.NoError(t, err)
	require.Equal(t, existing.Value, same.Value)
	require.True(t, existing.UpdatedAt.Equal(same.UpdatedAt))
	require.NoError(t, first.SetMultiple(ctx, map[string]string{service.SettingKeyChannelDetectionFeature: ""}))
	require.NoError(t, second.SetMultiple(ctx, map[string]string{service.SettingKeyChannelDetectionFeature: "fourth"}))
	updated, err := first.Get(ctx, service.SettingKeyChannelDetectionFeature)
	require.NoError(t, err)
	require.Equal(t, "fourth", updated.Value)
}
