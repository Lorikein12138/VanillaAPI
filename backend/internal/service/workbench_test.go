//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchSettingRequiresExplicitEnablement(t *testing.T) {
	for _, tc := range []struct {
		name, stored, mode string
		enabled            bool
	}{
		{"missing", "", "", false}, {"off", "false", "", false}, {"invalid", "yes", "", false},
		{"on", "true", "", true}, {"simple", "true", config.RunModeSimple, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := &settingPublicRepoStub{values: map[string]string{"creation_workbench_enabled": tc.stored}}
			s := NewSettingService(repo, &config.Config{RunMode: tc.mode})
			admin := s.parseSettings(repo.values)
			require.Equal(t, tc.stored == "true", admin.CreationWorkbenchEnabled)
			public, err := s.GetPublicSettings(ctx)
			require.NoError(t, err)
			require.Equal(t, tc.enabled, public.CreationWorkbenchEnabled)
			value, err := s.GetPublicSettingsForInjection(ctx)
			require.NoError(t, err)
			require.Equal(t, tc.enabled, value.(*PublicSettingsInjectionPayload).CreationWorkbenchEnabled)
			enabled, err := s.WorkbenchEnabled(ctx)
			require.NoError(t, err)
			require.Equal(t, tc.enabled, enabled)
			repo.values["creation_workbench_enabled"] = "false"
			enabled, err = s.WorkbenchEnabled(ctx)
			require.NoError(t, err)
			require.False(t, enabled)
		})
	}
	s := NewSettingService(&settingPublicRepoStub{err: errors.New("offline")}, &config.Config{})
	enabled, err := s.WorkbenchEnabled(context.Background())
	require.Error(t, err)
	require.False(t, enabled)
}
