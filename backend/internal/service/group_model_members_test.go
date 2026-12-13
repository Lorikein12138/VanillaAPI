//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type batchModelMembersStub struct {
	*modelPlazaMembersRepoStub
	batches [][]int64
}

func (r *batchModelMembersStub) ListGroupModelMembers(_ context.Context, ids []int64) (map[int64][]Account, error) {
	r.batches = append(r.batches, ids)
	return r.accountsByGroup, r.err
}

func TestGroupModelMembersBatch(t *testing.T) {
	ctx := context.Background()
	repo := &batchModelMembersStub{modelPlazaMembersRepoStub: &modelPlazaMembersRepoStub{
		calls: map[int64]int{}, accountsByGroup: map[int64][]Account{
			1: {plazaMemberAccount(PlatformOpenAI, "X", "a"), plazaMemberAccount(PlatformOpenAI, "a")},
			2: {plazaMemberAccount(PlatformOpenAI, "public")},
		}}}
	groups := []Group{{ID: 1, ModelAllowlist: GroupModelAllowlist{Enabled: true}}, {ID: 2, ModelAllowlist: GroupModelAllowlist{Models: []string{"manual"}}}, {ID: 3, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"stale"}}}}
	admin := &adminServiceImpl{accountRepo: repo}
	require.NoError(t, admin.resolveAdminGroupModelAllowlists(ctx, groups))
	require.Equal(t, []string{"a", "X"}, groups[0].ModelAllowlist.Models)
	require.Equal(t, 2, groups[0].ModelAllowlistSourceAccountCount)
	require.Equal(t, []string{"manual"}, groups[1].ModelAllowlist.Models)
	require.Empty(t, groups[2].ModelAllowlist.Models)
	require.False(t, groups[2].ModelAllowlist.Allows("stale"))
	require.NoError(t, admin.resolveAdminGroupModelAllowlists(ctx, groups[1:2]))
	plaza := &ModelPlazaService{accountRepo: repo}
	dirs, err := plaza.loadPlazaDirectories(ctx, groups)
	require.NoError(t, err)
	require.True(t, dirs[2].allows(PlatformOpenAI, "public"))
	require.False(t, dirs[3].allows(PlatformOpenAI, "stale"))
	require.Equal(t, [][]int64{{1, 3}, {1, 2, 3}}, repo.batches)
	require.Empty(t, repo.calls)
	repo.err = context.Canceled
	require.ErrorIs(t, admin.resolveAdminGroupModelAllowlists(ctx, groups), context.Canceled)
	_, err = plaza.loadPlazaDirectories(ctx, groups)
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, repo.calls)
}

func TestGroupModelMembersDetectionBatch(t *testing.T) {
	s := newDetectionFixture(t)
	repo := &batchModelMembersStub{modelPlazaMembersRepoStub: &modelPlazaMembersRepoStub{calls: map[int64]int{}}}
	s.groups = &adminServiceImpl{accountRepo: repo}
	s.groupRows[2].ModelAllowlist.Enabled = true
	s.groupRows[3] = &Group{ID: 3, ClaudeCodeOnly: true, ModelAllowlist: GroupModelAllowlist{Enabled: true}}
	s.groupRows[4] = &Group{ID: 4, Status: "deleted", ModelAllowlist: GroupModelAllowlist{Enabled: true}}
	options, err := s.GroupOptions(context.Background())
	require.NoError(t, err)
	require.Len(t, options, 3)
	require.Len(t, repo.batches, 1)
	require.ElementsMatch(t, []int64{1, 2}, repo.batches[0])
	repo.err = context.Canceled
	_, err = s.GroupOptions(context.Background())
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, repo.calls)
}

func BenchmarkAdminGroupModelMembers(b *testing.B) {
	accounts := make([]Account, 12)
	for i := range accounts {
		accounts[i] = plazaMemberAccount(PlatformOpenAI, "a", "b", "c", "d", "e", "f", "g", "h")
	}
	admin := &adminServiceImpl{accountRepo: &groupModelAllowlistMembersRepoStub{accounts: accounts}}
	group := &Group{ID: 1, ModelAllowlist: GroupModelAllowlist{Enabled: true}}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if err := admin.resolveAdminGroupModelAllowlist(ctx, group); err != nil {
			b.Fatal(err)
		}
	}
}
