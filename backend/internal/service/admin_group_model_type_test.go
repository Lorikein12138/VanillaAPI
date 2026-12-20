//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestAdminService_CreateGroupModelType(t *testing.T) {
	for _, mode := range []string{config.RunModeStandard, config.RunModeSimple} {
		for _, tc := range []struct{ raw, want string }{
			{"", "text"}, {"text", "text"}, {"image", "image"}, {"audio", "audio"}, {"video", "video"}, {"unknown", ""},
		} {
			t.Run(mode+"/"+tc.raw, func(t *testing.T) {
				repo := &groupRepoStubForAdmin{}
				svc := &adminServiceImpl{groupRepo: repo, cfg: &config.Config{RunMode: mode}}
				_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{
					Name: "model test", Platform: PlatformOpenAI, RateMultiplier: 1, ModelType: tc.raw,
				})
				if tc.want == "" {
					require.ErrorContains(t, err, "model_type")
					require.Nil(t, repo.created)
					return
				}
				require.NoError(t, err)
				require.Equal(t, tc.want, repo.created.ModelType)
			})
		}
	}
}

func TestAdminService_UpdateGroupModelType(t *testing.T) {
	for _, mode := range []string{config.RunModeStandard, config.RunModeSimple} {
		audio, invalid := "audio", "unknown"
		for _, tc := range []struct {
			name string
			val  *string
			want string
		}{
			{"omitted", nil, "video"}, {"changed", &audio, "audio"}, {"invalid", &invalid, ""},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				repo := &groupRepoStubForAdmin{getByID: &Group{
					ID: 7, Name: "Media", Platform: PlatformOpenAI, Status: StatusActive, RateMultiplier: 1, ModelType: "video",
				}}
				svc := &adminServiceImpl{groupRepo: repo, cfg: &config.Config{RunMode: mode}}
				_, err := svc.UpdateGroup(context.Background(), 7, &UpdateGroupInput{ModelType: tc.val})
				if tc.want == "" {
					require.ErrorContains(t, err, "model_type")
					require.Nil(t, repo.updated)
					return
				}
				require.NoError(t, err)
				require.Equal(t, tc.want, repo.updated.ModelType)
			})
		}
	}
}

func TestDuplicateGroupKeepsModelType(t *testing.T) {
	source := &Group{ID: 3, Name: "Media", Platform: PlatformOpenAI, ModelType: "video"}
	duplicate := cloneGroupForDuplicate(source, "op-1")
	require.Equal(t, "video", duplicate.ModelType)
}

func TestAdminService_GroupModelPlazaPriceSource(t *testing.T) {
	ctx := context.Background()
	repo := &groupRepoStubForAdmin{}
	svc := &adminServiceImpl{groupRepo: repo}
	for _, tc := range []struct{ raw, want string }{
		{"", "channel"}, {"channel", "channel"}, {"catalog", "catalog"}, {"invalid", ""},
	} {
		repo.created = nil
		got, err := svc.CreateGroup(ctx, &CreateGroupInput{Name: "price source", Platform: PlatformOpenAI, RateMultiplier: 1, ModelPlazaOriginalPriceSource: tc.raw})
		if tc.want == "" {
			require.ErrorContains(t, err, "model_plaza_original_price_source")
			require.Nil(t, repo.created)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, tc.want, got.ModelPlazaOriginalPriceSource)
	}

	for _, tc := range []struct {
		value *string
		want  string
	}{
		{nil, "catalog"}, {ptrString("channel"), "channel"}, {ptrString("catalog"), "catalog"}, {ptrString("invalid"), ""},
	} {
		repo.updated = nil
		repo.getByID = &Group{ID: 7, Name: "group", Platform: PlatformOpenAI, Status: StatusActive, RateMultiplier: 1, ModelPlazaOriginalPriceSource: "catalog"}
		got, err := svc.UpdateGroup(ctx, 7, &UpdateGroupInput{ModelPlazaOriginalPriceSource: tc.value})
		if tc.want == "" {
			require.ErrorContains(t, err, "model_plaza_original_price_source")
			require.Nil(t, repo.updated)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, tc.want, got.ModelPlazaOriginalPriceSource)
		require.Equal(t, tc.value == nil, got.KeepModelPlazaOriginalPriceSource)
		require.Equal(t, tc.want, cloneGroupForDuplicate(got, "copy").ModelPlazaOriginalPriceSource)
	}
}

func TestGroupService_UpdatePreservesModelPlazaOriginalPriceSource(t *testing.T) {
	repo := &groupRepoStubForAdmin{getByID: &Group{ID: 7, Platform: PlatformOpenAI, ModelPlazaOriginalPriceSource: "catalog"}}
	svc := NewGroupService(repo, nil)
	updated, err := svc.Update(context.Background(), 7, UpdateGroupRequest{Description: ptrString("renamed")})
	require.NoError(t, err)
	require.Equal(t, "renamed", updated.Description)
	require.Equal(t, "catalog", updated.ModelPlazaOriginalPriceSource)
	require.True(t, repo.updated.KeepModelPlazaOriginalPriceSource)
}
