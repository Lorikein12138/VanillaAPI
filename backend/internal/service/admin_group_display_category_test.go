//go:build unit

package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestNormalizeGroupDisplayCategory(t *testing.T) {
	cases := map[string]string{
		"":           GroupDisplayCategoryAuto,
		"auto":       GroupDisplayCategoryAuto,
		" Domestic ": GroupDisplayCategoryDomestic,
		"anthropic":  PlatformAnthropic,
		"openai":     PlatformOpenAI,
		"OTHER":      GroupDisplayCategoryOther,
		" DeepSeek ": PlatformDeepseek,
		"Composite":  PlatformComposite,
	}
	for raw, want := range cases {
		got, err := NormalizeGroupDisplayCategory(raw)
		require.NoError(t, err, raw)
		require.Equal(t, want, got, raw)
	}
	_, err := NormalizeGroupDisplayCategory("doubao")
	require.Error(t, err)
}

func TestNormalizeCustomGroupDisplayCategory(t *testing.T) {
	for raw, want := range map[string]string{
		" Custom:  Qwen  ":                  "custom:Qwen",
		"custom:" + strings.Repeat("界", 48): "custom:" + strings.Repeat("界", 48),
		"custom: dEePsEeK ":                 PlatformDeepseek,
	} {
		t.Run(raw, func(t *testing.T) {
			got, err := NormalizeGroupDisplayCategory(raw)
			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}
	for _, raw := range []string{"custom: ", "custom:Q\x7fwen", "custom:Qwen\n", "custom:" + strings.Repeat("界", 49)} {
		_, err := NormalizeGroupDisplayCategory(raw)
		require.Error(t, err, raw)
	}
}

// openai 平台的豆包分组：创建时可直接指定归入国产模型。
func TestAdminService_CreateGroup_StoresDisplayCategory(t *testing.T) {
	repo := &groupRepoStubForAdmin{}
	svc := &adminServiceImpl{groupRepo: repo}

	_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{
		Name:            "Doubao",
		Platform:        PlatformOpenAI,
		RateMultiplier:  1,
		DisplayCategory: " domestic ",
	})

	require.NoError(t, err)
	require.Equal(t, GroupDisplayCategoryDomestic, repo.created.DisplayCategory)
}

func TestAdminService_CreateGroup_StoresSpecificDisplayCategory(t *testing.T) {
	repo := &groupRepoStubForAdmin{}
	svc := &adminServiceImpl{groupRepo: repo}

	_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{
		Name: "DeepSeek relay", Platform: PlatformOpenAI, RateMultiplier: 1, DisplayCategory: " DeepSeek ",
	})
	require.NoError(t, err)
	require.Equal(t, PlatformDeepseek, repo.created.DisplayCategory)
	require.Equal(t, PlatformOpenAI, repo.created.Platform)
}

func TestAdminService_CreateGroup_RejectsUnknownDisplayCategory(t *testing.T) {
	repo := &groupRepoStubForAdmin{}
	svc := &adminServiceImpl{groupRepo: repo}

	_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{
		Name:            "Doubao",
		Platform:        PlatformOpenAI,
		RateMultiplier:  1,
		DisplayCategory: "doubao",
	})

	require.Error(t, err)
	require.Contains(t, err.Error(), "display_category")
	require.Nil(t, repo.created)
}

func TestAdminService_UpdateGroup_DisplayCategory(t *testing.T) {
	newExisting := func() *Group {
		return &Group{ID: 7, Name: "Doubao", Platform: PlatformOpenAI, RateMultiplier: 1, Status: StatusActive, DisplayCategory: GroupDisplayCategoryDomestic}
	}
	strPtr := func(s string) *string { return &s }

	t.Run("nil keeps current", func(t *testing.T) {
		repo := &groupRepoStubForAdmin{getByID: newExisting()}
		svc := &adminServiceImpl{groupRepo: repo}
		_, err := svc.UpdateGroup(context.Background(), 7, &UpdateGroupInput{Name: "Doubao 2"})
		require.NoError(t, err)
		require.Equal(t, GroupDisplayCategoryDomestic, repo.updated.DisplayCategory)
	})
	t.Run("empty restores auto", func(t *testing.T) {
		repo := &groupRepoStubForAdmin{getByID: newExisting()}
		svc := &adminServiceImpl{groupRepo: repo}
		_, err := svc.UpdateGroup(context.Background(), 7, &UpdateGroupInput{DisplayCategory: strPtr("")})
		require.NoError(t, err)
		require.Equal(t, GroupDisplayCategoryAuto, repo.updated.DisplayCategory)
	})
	t.Run("set other", func(t *testing.T) {
		repo := &groupRepoStubForAdmin{getByID: newExisting()}
		svc := &adminServiceImpl{groupRepo: repo}
		_, err := svc.UpdateGroup(context.Background(), 7, &UpdateGroupInput{DisplayCategory: strPtr("other")})
		require.NoError(t, err)
		require.Equal(t, GroupDisplayCategoryOther, repo.updated.DisplayCategory)
	})
	t.Run("replace legacy value with specific platform", func(t *testing.T) {
		repo := &groupRepoStubForAdmin{getByID: newExisting()}
		svc := &adminServiceImpl{groupRepo: repo}
		_, err := svc.UpdateGroup(context.Background(), 7, &UpdateGroupInput{DisplayCategory: strPtr("composite")})
		require.NoError(t, err)
		require.Equal(t, PlatformComposite, repo.updated.DisplayCategory)
		require.Equal(t, PlatformOpenAI, repo.updated.Platform)
	})
	t.Run("invalid rejected", func(t *testing.T) {
		repo := &groupRepoStubForAdmin{getByID: newExisting()}
		svc := &adminServiceImpl{groupRepo: repo}
		_, err := svc.UpdateGroup(context.Background(), 7, &UpdateGroupInput{DisplayCategory: strPtr("bogus")})
		require.Error(t, err)
		require.Nil(t, repo.updated)
	})
}

type paginatedAdminDisplayGroups struct {
	GroupRepository
	groups         []Group
	laterPageError error
}

func (r paginatedAdminDisplayGroups) ListWithFilters(_ context.Context, params pagination.PaginationParams, platform, status, search string, exclusive *bool) ([]Group, *pagination.PaginationResult, error) {
	if platform != "" || status != "" || search != "" || exclusive != nil || params.SortBy != "" || params.SortOrder != "" {
		return nil, nil, errors.New("unexpected group list filters or sort")
	}
	start := params.Offset()
	if start > 0 && r.laterPageError != nil {
		return nil, nil, r.laterPageError
	}
	return r.groups[start:min(start+params.Limit(), len(r.groups))], &pagination.PaginationResult{
		Total: int64(len(r.groups)),
	}, nil
}

func TestGetAllGroupsIncludingInactiveListsCustomDisplayPlatformPastPageLimit(t *testing.T) {
	all := make([]Group, 1001)
	for i := range all {
		all[i] = Group{ID: int64(i + 1), Platform: PlatformOpenAI, Status: StatusActive}
	}
	all[1000].Status = StatusDisabled
	all[1000].DisplayCategory = "custom:Qwen"
	repo := paginatedAdminDisplayGroups{groups: all}
	svc := &adminServiceImpl{groupRepo: repo}

	groups, err := svc.GetAllGroupsIncludingInactive(context.Background())
	require.NoError(t, err)
	require.Len(t, groups, 1001)
	require.Equal(t, int64(1001), groups[1000].ID)
	require.Equal(t, StatusDisabled, groups[1000].Status)
	require.Equal(t, "custom:Qwen", groups[1000].DisplayCategory)
}

func TestGetAllGroupsIncludingInactiveReturnsEmptyResult(t *testing.T) {
	for _, empty := range [][]Group{nil, {}} {
		svc := &adminServiceImpl{groupRepo: &groupRepoStubForAdmin{listWithFiltersGroups: empty}}
		groups, err := svc.GetAllGroupsIncludingInactive(context.Background())
		require.NoError(t, err)
		require.Equal(t, empty, groups)
	}
}

func TestGetAllGroupsIncludingInactivePropagatesLaterPageError(t *testing.T) {
	laterPageError := errors.New("failed to load next page")
	repo := paginatedAdminDisplayGroups{groups: make([]Group, 1001), laterPageError: laterPageError}
	svc := &adminServiceImpl{groupRepo: repo}

	groups, err := svc.GetAllGroupsIncludingInactive(context.Background())
	require.ErrorIs(t, err, laterPageError)
	require.Nil(t, groups)
}

func TestDuplicateGroupKeepsDisplayCategory(t *testing.T) {
	source := &Group{ID: 3, Name: "Doubao", Platform: PlatformOpenAI, DisplayCategory: GroupDisplayCategoryDomestic}
	dup := cloneGroupForDuplicate(source, "op-1")
	require.Equal(t, GroupDisplayCategoryDomestic, dup.DisplayCategory)
}
