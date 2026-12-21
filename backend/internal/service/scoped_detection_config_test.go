package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestScopedDetectionConfigRequiresSeparateCostAndPolicyGrants(t *testing.T) {
	s := newDetectionFixture(t)
	config, err := s.Config(t.Context())
	require.NoError(t, err)
	before := s.storage.values[SettingKeyChannelDetectionConfig]
	ctx := func(extra ...string) *adminaccess.Principal {
		return &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: append([]string{"detection.config.write"}, extra...)}}
	}
	schedule := config
	schedule.IntervalMinutes = 120
	policy := config
	changed := !*config.SuspensionEnabled
	policy.SuspensionEnabled = &changed
	require.Equal(t, 403, infraerrors.Code(s.Save(adminaccess.WithPrincipal(t.Context(), ctx()), schedule)))
	require.Equal(t, 403, infraerrors.Code(s.Save(adminaccess.WithPrincipal(t.Context(), ctx("detection.schedule.write")), policy)))
	require.Equal(t, before, s.storage.values[SettingKeyChannelDetectionConfig])
	require.NoError(t, s.Save(adminaccess.WithPrincipal(t.Context(), ctx("detection.schedule.write")), schedule))
	config, err = s.Config(t.Context())
	require.NoError(t, err)
	require.Equal(t, 120, config.IntervalMinutes)
	config.SuspensionEnabled = &changed
	require.NoError(t, s.Save(adminaccess.WithPrincipal(t.Context(), ctx("detection.policy.write")), config))
	after, err := s.Config(t.Context())
	require.NoError(t, err)
	require.Equal(t, changed, *after.SuspensionEnabled)
}
