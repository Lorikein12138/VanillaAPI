//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestGroupDisplayPlatformIconValidation(t *testing.T) {
	encode := func(mime string, b []byte) string {
		return "data:image/" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
	}
	pngImage := func(w, h int) []byte {
		t.Helper()
		var buf bytes.Buffer
		require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))))
		return buf.Bytes()
	}
	var jpegBuf bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpegBuf, image.NewRGBA(image.Rect(0, 0, 256, 256)), nil))
	valid := pngImage(32, 32)
	icon := encode("png", valid)
	webp := "data:image/webp;base64,UklGRhoAAABXRUJQVlA4TA0AAAAvH8AHEAcQERGIiP4HAA=="
	for name, value := range map[string]string{"PNG": icon, "JPEG": encode("jpeg", jpegBuf.Bytes()), "WebP": webp, "clear": ""} {
		t.Run(name, func(t *testing.T) {
			repo := &groupRepoStubForAdmin{}
			svc := &adminServiceImpl{groupRepo: repo}
			_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{Name: "Cloud", RateMultiplier: 1, DisplayCategory: " Custom: Cloud ", DisplayPlatformIcon: &value})
			require.NoError(t, err)
			require.Equal(t, "custom:Cloud", repo.created.DisplayCategory)
			require.Equal(t, &value, repo.created.DisplayPlatformIcon)
		})
	}
	for name, value := range map[string]string{
		"small": encode("png", pngImage(31, 31)), "large": encode("png", pngImage(257, 257)),
		"rectangle": encode("png", pngImage(32, 33)), "truncated": encode("png", valid[:len(valid)-12]),
		"too many bytes": encode("png", append(valid, make([]byte, 65537-len(valid))...)),
		"MIME mismatch":  encode("jpeg", valid), "svg": encode("svg+xml", []byte("<svg/>")),
		"external": "https://example.test/icon.png", "invalid base64": "data:image/png;base64,@",
		"line break": icon + "\n", "bad webp": webp[:len(webp)-8],
	} {
		t.Run(name, func(t *testing.T) {
			repo := &groupRepoStubForAdmin{getByID: &Group{ID: 2, Name: "test", Platform: PlatformOpenAI, DisplayCategory: "custom:Example"}}
			svc := &adminServiceImpl{groupRepo: repo}
			_, err := svc.UpdateGroup(context.Background(), 2, &UpdateGroupInput{DisplayPlatformIcon: &value})
			require.Equal(t, "INVALID_GROUP_DISPLAY_PLATFORM_ICON", infraerrors.Reason(err))
			require.Nil(t, repo.updated)
		})
	}
	for _, category := range []string{"", "openai", "other", "custom:DeepSeek"} {
		repo := &groupRepoStubForAdmin{}
		svc := &adminServiceImpl{groupRepo: repo}
		_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{Name: "Cloud", RateMultiplier: 1, DisplayCategory: category, DisplayPlatformIcon: &icon})
		require.Equal(t, "INVALID_GROUP_DISPLAY_PLATFORM_ICON", infraerrors.Reason(err))
		require.Nil(t, repo.created)
	}
}

func TestGroupDisplayPlatformIconCopyValidationBeforeWrite(t *testing.T) {
	for _, tc := range []struct {
		name    string
		source  int64
		message string
	}{
		{"self", 1, "cannot copy accounts from self"},
		{"missing", 2, "not found"},
		{"platform", 3, "platform mismatch"},
		{"members unavailable", 4, "failed to get accounts"},
		{"oauth unavailable", 5, "oauth filter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleared := false
			repo := &groupRepoStubForAdmin{
				getByIDByID: map[int64]*Group{
					1: {ID: 1, Platform: PlatformOpenAI, DisplayCategory: "custom:Shared", RequireOAuthOnly: true},
					3: {ID: 3, Platform: PlatformAnthropic},
					4: {ID: 4, Platform: PlatformOpenAI},
					5: {ID: 5, Platform: PlatformOpenAI},
				},
				getAccountIDsByGroupIDsFn: func(ids []int64) ([]int64, error) {
					if ids[0] == 4 {
						return nil, errors.New("read unavailable")
					}
					return []int64{11}, nil
				},
				deleteAccountGroupsByGroupIDFn: func(int64) (int64, error) { cleared = true; return 1, nil },
			}
			svc := &adminServiceImpl{groupRepo: repo, accountRepo: &accountRepoStubForBulkUpdate{getByIDsErr: errors.New("lookup failed")}}
			_, err := svc.UpdateGroup(context.Background(), 1, &UpdateGroupInput{CopyAccountsFromGroupIDs: []int64{tc.source}, DisplayPlatformIcon: ptrString("")})
			require.ErrorContains(t, err, tc.message)
			require.Nil(t, repo.updated)
			require.False(t, cleared)
			if tc.source == 5 {
				_, err = svc.CreateGroup(context.Background(), &CreateGroupInput{Name: "New", RateMultiplier: 1, Platform: PlatformOpenAI, DisplayCategory: "custom:Shared", RequireOAuthOnly: true, CopyAccountsFromGroupIDs: []int64{tc.source}, DisplayPlatformIcon: ptrString("")})
				require.ErrorContains(t, err, tc.message)
				require.Nil(t, repo.created)
			}
		})
	}
}

func TestGroupDisplayPlatformIconKey(t *testing.T) {
	dots := strings.Repeat(".", 31)
	for input, want := range map[string]string{
		"custom:AΣ" + dots + "B": "custom:aσ" + dots + "b",
		"custom:1ʰΣ":             "custom:1ʰσ",
		"custom:Σ":               "custom:ς",
		"custom:İΣ":              "custom:i\u0307ς",
		"custom:Qwen":            "custom:qwen",
		"custom:MiMo":            "custom:mimo",
		"custom:中文":              "custom:中文",
		"openai":                 "",
	} {
		t.Run(input, func(t *testing.T) { require.Equal(t, want, DisplayPlatformIconKey(input)) })
	}
}

func TestGroupDisplayPlatformIconVisibility(t *testing.T) {
	repo := displayIconGroups{}
	svc := &ModelPlazaService{groupRepo: repo}
	icons, err := svc.ListDisplayPlatformIcons(context.Background(), []PlazaGroup{{DisplayCategory: "custom:Cloud"}, {DisplayCategory: "custom:CLOUD"}, {DisplayCategory: "custom:İΣ"}, {DisplayCategory: "openai"}})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"custom:cloud": "one", "custom:i\u0307ς": "two"}, icons)
	icons, err = svc.ListDisplayPlatformIcons(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, icons)
}

type displayIconGroups struct{ GroupRepository }

func (displayIconGroups) ListDisplayPlatformIcons(_ context.Context, refs []DisplayPlatformIconRef) (map[string]string, error) {
	all := map[string]string{"custom:cloud": "one", "custom:i\u0307ς": "two", "custom:hidden": "private"}
	if refs == nil {
		return all, nil
	}
	filtered := map[string]string{}
	for _, ref := range refs {
		key := ref.PlatformKey
		if value, ok := all[key]; ok {
			filtered[key] = value
		}
	}
	return filtered, nil
}
