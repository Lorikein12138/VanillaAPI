//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type memberQueryCounter struct {
	sqlExecutor
	calls int
}

func (q *memberQueryCounter) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	q.calls++
	return q.sqlExecutor.QueryContext(ctx, query, args...)
}

func TestGroupModelMembersProjection(t *testing.T) {
	ctx := context.Background()
	tx, err := integrationEntClient.Tx(ctx)
	require.NoError(t, err)
	defer tx.Rollback()
	c := tx.Client()
	var ids []int64
	for i := 0; i < 3; i++ {
		g := mustCreateGroup(t, c, &service.Group{Name: fmt.Sprintf("projection-%d-%d", time.Now().UnixNano(), i), RateMultiplier: 1})
		ids = append(ids, g.ID)
	}
	for i, acc := range []service.Account{
		{Platform: service.PlatformOpenAI, Status: service.StatusDisabled, Credentials: map[string]any{"api_key": "unused", "model_mapping": map[string]any{"alias": "target"}}, Extra: map[string]any{"openai_passthrough": false, "openai_oauth_passthrough": true, "unused": "unused"}},
		{Platform: service.PlatformGemini, Type: service.AccountTypeOAuth, Status: service.StatusError, Credentials: map[string]any{"oauth_type": "google_one"}},
		{Platform: service.PlatformOpenAI, Extra: map[string]any{"openai_oauth_passthrough": true}},
		{Platform: service.PlatformOpenAI, Credentials: map[string]any{"model_mapping": map[string]any{"removed": "removed"}}},
	} {
		acc.Name = fmt.Sprintf("member-%d", i)
		a := mustCreateAccount(t, c, &acc)
		for _, id := range ids[:2] {
			_, err = c.AccountGroup.Create().SetGroupID(id).SetAccountID(a.ID).SetPriority(i + 1).Save(ctx)
			require.NoError(t, err)
		}
		if i == 3 {
			_, err = c.Account.UpdateOneID(a.ID).SetDeletedAt(time.Now()).Save(ctx)
			require.NoError(t, err)
		}
	}
	counter := &memberQueryCounter{sqlExecutor: c}
	repo := newAccountRepositoryWithSQL(c, counter, nil)
	_, err = repo.ListGroupModelMembers(ctx, nil)
	require.NoError(t, err)
	require.Zero(t, counter.calls)
	got, err := repo.ListGroupModelMembers(ctx, append(ids, ids[0]))
	require.NoError(t, err)
	require.Equal(t, 1, counter.calls)
	plaza, err := repo.ListPlazaModelMembers(ctx, ids)
	require.NoError(t, err)
	require.Equal(t, 2, counter.calls)
	require.Len(t, plaza[ids[0]], 3)
	require.False(t, plaza[ids[0]][0].IsSchedulable())
	require.NotContains(t, plaza[ids[0]][0].Credentials, "api_key")
	require.NotContains(t, plaza[ids[0]][0].Extra, "unused")
	require.Empty(t, got[ids[2]])
	for _, id := range ids[:2] {
		rows := got[id]
		require.Len(t, rows, 3)
		require.NotContains(t, rows[0].Credentials, "api_key")
		require.NotContains(t, rows[0].Extra, "unused")
		require.False(t, rows[0].IsOpenAIPassthroughEnabled())
		require.True(t, rows[1].IsGeminiGoogleOne())
		require.True(t, rows[2].IsOpenAIPassthroughEnabled())
		require.Equal(t, []string{"alias"}, service.BuildAccountModelAllowlistUnion(rows))
	}
}

func TestGroupModelMemberQueryCount(t *testing.T) {
	ctx := context.Background()
	var ids []int64
	for i := 0; i < 3; i++ {
		g := mustCreateGroup(t, integrationEntClient, &service.Group{Name: fmt.Sprintf("query-count-%d-%d", time.Now().UnixNano(), i), RateMultiplier: 1})
		ids = append(ids, g.ID)
		t.Cleanup(func() {
			_, err := integrationDB.ExecContext(ctx, "DELETE FROM groups WHERE id=$1", g.ID)
			require.NoError(t, err)
		})
	}
	a := mustCreateAccount(t, integrationEntClient, &service.Account{Name: "query-count", Platform: service.PlatformOpenAI, Credentials: map[string]any{"model_mapping": map[string]any{"a": "x"}}})
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE id=$1", a.ID)
		require.NoError(t, err)
	})
	for _, id := range ids {
		_, err := integrationEntClient.AccountGroup.Create().SetGroupID(id).SetAccountID(a.ID).Save(ctx)
		require.NoError(t, err)
	}
	var legacy int
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, integrationDB)), dbent.Debug(), dbent.Log(func(...any) { legacy++ }))
	counter := &memberQueryCounter{sqlExecutor: integrationDB}
	repo := newAccountRepositoryWithSQL(client, counter, nil)
	for _, id := range ids {
		rows, err := repo.ListAllByGroup(ctx, id)
		require.NoError(t, err)
		require.Len(t, rows, 1)
	}
	require.GreaterOrEqual(t, legacy, len(ids))
	before := legacy
	batch, err := repo.ListGroupModelMembers(ctx, ids)
	require.NoError(t, err)
	require.Equal(t, before, legacy)
	require.Equal(t, 1, counter.calls)
	for _, id := range ids {
		require.Equal(t, []string{"a"}, service.BuildAccountModelAllowlistUnion(batch[id]))
	}
	t.Logf("groups=%d legacy=%d batch=%d", len(ids), before, counter.calls)
}
