//go:build unit

package repository

import (
	"context"
	"fmt"
	"strings"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGetByKeyForAuthLoadsMembersOnlyForEnabledAllowlist(t *testing.T) {
	ctx := context.Background()
	var memberReads int
	repo, client := newAPIKeyRepoSQLite(t, dbent.Debug(), dbent.Log(func(args ...any) {
		if strings.Contains(fmt.Sprint(args...), "FROM `accounts`") {
			memberReads++
		}
	}))
	user := mustCreateAPIKeyRepoUser(t, ctx, client, "auth-members@example.com")
	id := mustCreateAPIKeyRepoAccount(t, ctx, client, "auth-member")
	require.NoError(t, client.Account.UpdateOneID(id).SetCredentials(map[string]any{
		"model_mapping": map[string]any{"alias": "target"},
	}).Exec(ctx))
	group, err := client.Group.Create().SetName("auth-members").SetPlatform(service.PlatformOpenAI).
		AddAccountIDs(id).Save(ctx)
	require.NoError(t, err)
	key := &service.APIKey{UserID: user.ID, GroupID: &group.ID, Key: "sk-auth-members", Name: "auth", Status: service.StatusActive}
	require.NoError(t, repo.Create(ctx, key))

	for _, enabled := range []bool{true, false} {
		cfg := service.GroupModelAllowlist{Enabled: enabled, Models: []string{"manual"}}
		require.NoError(t, client.Group.UpdateOneID(group.ID).SetModelAllowlist(service.DomainGroupModelAllowlist(cfg)).Exec(ctx))
		memberReads = 0
		got, err := repo.GetByKeyForAuth(ctx, key.Key)
		require.NoError(t, err)
		require.NotNil(t, got.Group)
		require.Equal(t, enabled, got.Group.ModelAllowlist.Enabled)
		t.Logf("allowlist enabled=%t account queries=%d", enabled, memberReads)
		if enabled {
			require.Equal(t, []string{"alias"}, got.Group.ModelAllowlist.Models)
			require.Equal(t, 1, memberReads)
		} else {
			require.Equal(t, []string{"manual"}, got.Group.ModelAllowlist.Models)
			require.Equal(t, 0, memberReads)
		}
	}
}

func TestAPIKeyEntityToServiceForAuthResolvesAutomaticAllowlist(t *testing.T) {
	group := &dbent.Group{
		ID:             12,
		ModelAllowlist: service.DomainGroupModelAllowlist(service.GroupModelAllowlist{Enabled: true, Models: []string{"legacy"}}),
	}
	group.Edges.Accounts = []*dbent.Account{
		{Status: service.StatusDisabled, Schedulable: false, Credentials: map[string]any{
			"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4", "alias": "upstream"},
		}},
		{Status: service.StatusError, Credentials: map[string]any{
			"model_mapping": map[string]any{"gpt-5.5-*": "gpt-5.5-*", "gpt-5.4": "gpt-5.4"},
		}},
	}

	key := &dbent.APIKey{}
	key.Edges.Group = group
	got := apiKeyEntityToServiceForAuth(key).Group
	require.Equal(t, group.ID, got.ID)
	require.True(t, got.ModelAllowlist.Enabled)
	require.Equal(t, []string{"alias", "gpt-5.4", "gpt-5.5-*"}, got.ModelAllowlist.Models)
	require.NotContains(t, got.ModelAllowlist.Models, "upstream")
	require.NotContains(t, got.ModelAllowlist.Models, "legacy")
	require.Equal(t, []string{"legacy"}, group.ModelAllowlist.Models, "projection must not mutate the Ent group")
}

func TestAPIKeyEntityToServiceForAuthPreservesDisabledManualAllowlist(t *testing.T) {
	group := &dbent.Group{
		ID:             13,
		ModelAllowlist: service.DomainGroupModelAllowlist(service.GroupModelAllowlist{Enabled: false, Models: []string{"manual"}}),
	}
	group.Edges.Accounts = []*dbent.Account{{Credentials: map[string]any{
		"model_mapping": map[string]any{"account-model": "account-model"},
	}}}
	key := &dbent.APIKey{}
	key.Edges.Group = group
	got := apiKeyEntityToServiceForAuth(key).Group
	require.False(t, got.ModelAllowlist.Enabled)
	require.Equal(t, []string{"manual"}, got.ModelAllowlist.Models)
	got.ModelAllowlist.Models[0] = "changed"
	require.Equal(t, []string{"manual"}, group.ModelAllowlist.Models)
}

func TestAPIKeyEntityToServiceForAuthWithoutGroup(t *testing.T) {
	require.Nil(t, apiKeyEntityToServiceForAuth(&dbent.APIKey{}).Group)
}
