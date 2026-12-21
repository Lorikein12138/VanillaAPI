package service

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestScopedDetectionManualAdmissionCarriesSuspensionRevisionOnlyWithConfirm(t *testing.T) {
	for _, tc := range []struct {
		name         string
		permissions  []string
		wantRevision bool
	}{
		{"trigger only", []string{"detection.trigger"}, false},
		{"trigger and confirm", []string{"detection.trigger", "detection.confirm"}, true},
		{"JWT", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newDetectionFixture(t)
				started, resume := make(chan struct{}), make(chan struct{})
				s.Start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					close(started)
					<-resume
					w.WriteHeader(http.StatusServiceUnavailable)
				}))
				synctest.Wait()
				config := s.cfg
				config.Groups = config.Groups[:1]
				config.SuspensionEnabled = new(true)
				config.AutoConfirmMissingSVG = new(true)
				require.NoError(t, s.Save(t.Context(), config))
				_, plan, latest, err := s.state(t.Context(), true)
				require.NoError(t, err)
				latest.AttemptedAt[1] = time.Now()
				raw, err := json.Marshal(latest)
				require.NoError(t, err)
				require.NoError(t, s.storage.Set(t.Context(), SettingKeyChannelDetectionLatest, string(raw)))
				ctx := context.Background()
				if tc.permissions != nil {
					ctx = adminaccess.WithPrincipal(ctx, &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: tc.permissions}})
				}
				_, err = s.Trigger(ctx, 1)
				require.NoError(t, err)
				<-started
				_, _, running, err := s.state(t.Context(), true)
				require.NoError(t, err)
				if tc.wantRevision {
					require.Equal(t, plan.SuspensionRevision, running.RunningByGroup[1].SuspensionRevision)
				} else {
					require.Empty(t, running.RunningByGroup[1].SuspensionRevision)
				}
				close(resume)
				synctest.Wait()
				require.NoError(t, s.Stop(t.Context()))
			})
		})
	}
}

func TestScopedDetectionChangesWithAutoConfirmationRequirePolicy(t *testing.T) {
	s := newDetectionFixture(t)
	cfg := s.cfg
	cfg.SuspensionEnabled = new(true)
	cfg.AutoConfirmMissingSVG = new(true)
	require.NoError(t, s.Save(t.Context(), cfg))
	cfg.IntervalMinutes = 120
	ctx := func(p []string) context.Context {
		return adminaccess.WithPrincipal(t.Context(), &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: p}})
	}
	require.Equal(t, 403, infraerrors.Code(s.Save(ctx([]string{"detection.config.write", "detection.schedule.write"}), cfg)))
	require.NoError(t, s.Save(ctx([]string{"detection.config.write", "detection.schedule.write", "detection.policy.write"}), cfg))
}
