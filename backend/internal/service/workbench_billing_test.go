//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchReservationsShareTheWalletAndFailClosed(t *testing.T) {
	ctx := context.Background()
	cache := newMemInflightCache(1)
	svc := newInflightSvc(t, cache, 60)
	svc.cfg.Billing.InflightReservation.MaxReservationUSD = .1
	u := &User{ID: 1, Balance: 1}
	svc.userRepo = &wbUserSource{user: u}
	key := &APIKey{ID: 2, UserID: 1, User: u, Group: wbGroup("text", PlatformOpenAI), WorkbenchJobID: uuid.NewString(), workbenchHold: .84}
	res, err := svc.ReserveWorkbench(ctx, key)
	require.NoError(t, err)
	require.InDelta(t, .84, res.Amount(), 1e-9)
	svc.cfg.Billing.InflightReservation.MaxReservationUSD = 0
	_, err = svc.ReserveInflight(ctx, u, nil, nil, .2)
	require.ErrorIs(t, err, ErrInsufficientBalance)
	done := res.Acquire()
	res.HandlerDone()
	require.Equal(t, 1, cache.count())
	done()
	require.Zero(t, cache.count())
	regular, err := svc.ReserveInflight(ctx, u, nil, nil, .5)
	require.NoError(t, err)
	_, err = svc.ReserveWorkbench(ctx, key)
	require.ErrorIs(t, err, ErrInsufficientBalance)
	regular.HandlerDone()
	key.workbenchHold = 2
	_, err = svc.ReserveWorkbench(ctx, key)
	require.ErrorIs(t, err, ErrInsufficientBalance)
	key.workbenchHold = .25
	fault := newInflightSvc(t, &unavailableInflightCache{newMemInflightCache(1)}, 60)
	_, err = fault.ReserveWorkbench(ctx, key)
	require.Error(t, err)
	svc.cfg.Billing.InflightReservation.Enabled = false
	_, err = svc.ReserveWorkbench(ctx, key)
	require.Error(t, err)
	_, err = svc.ReserveMediaCharge(ctx, u, key, key.Group, nil, .25)
	require.Error(t, err)
}

func TestWorkbenchIdentityRequiresInProcessBinding(t *testing.T) {
	s := &APIKeyService{}
	jobID := uuid.NewString()
	group := wbGroup("text", PlatformOpenAI)
	user := &User{ID: 91, Status: StatusActive, Balance: 2}
	e := &WorkbenchExecution{UserID: user.ID, APIKeyID: 93, WorkbenchJob: WorkbenchJob{ID: jobID, GroupID: group.ID}}
	req, err := http.NewRequest(http.MethodPost, "http://workbench.internal/v1/responses", nil)
	require.NoError(t, err)
	bound, err := bindWorkbenchRequest(req, e, user, group)
	require.NoError(t, err)
	key, err := s.GetByKey(bound.Context(), workbenchCredential)
	require.NoError(t, err)
	require.Equal(t, e.APIKeyID, key.ID)
	require.Equal(t, WorkbenchKeyName, key.Name)
	require.Equal(t, jobID, key.WorkbenchJobID)
	require.Empty(t, key.Key)
	_, err = s.GetByKey(context.Background(), workbenchCredential)
	require.ErrorIs(t, err, ErrAPIKeyNotFound)
	_, err = s.GetByKey(context.Background(), workbenchCredential+uuid.NewString())
	require.ErrorIs(t, err, ErrAPIKeyNotFound)
	group.SubscriptionType = SubscriptionTypeSubscription
	_, err = bindWorkbenchRequest(req, e, user, group)
	require.Error(t, err)
	group.SubscriptionType = SubscriptionTypeStandard
	e.UserID++
	_, err = bindWorkbenchRequest(req, e, user, group)
	require.Error(t, err)
}

func TestWorkbenchUsageIdentitySurvivesAsyncSnapshot(t *testing.T) {
	g := wbGroup("video", PlatformOpenAI)
	id := uuid.NewString()
	user := &User{ID: 17}
	key := &APIKey{ID: 21, UserID: user.ID, Group: g, GroupID: &g.ID, WorkbenchJobID: id}
	a := wbAccount(PlatformOpenAI)
	task := newMediaTask(&OpenAIRecordUsageInput{APIKey: key, Account: &a, User: user}, "task", GrokVideoPendingBilling{})
	require.Equal(t, id, task.Snapshot.WorkbenchJobID)
	cmd := buildUsageBillingCommand("req", &UsageLog{}, &postUsageBillingParams{APIKey: key, User: user, Account: &a, Cost: &CostBreakdown{ActualCost: .3}})
	require.Equal(t, id, cmd.WorkbenchJobID)
	require.NotNil(t, cmd.WorkbenchUsage)
	require.Equal(t, .3, cmd.BalanceCost)
	require.Nil(t, cmd.SubscriptionID)
	key.WorkbenchJobID = ""
	key.Name = WorkbenchKeyName
	cmd = buildUsageBillingCommand("another", &UsageLog{}, &postUsageBillingParams{APIKey: key, User: user, Account: &a, Cost: &CostBreakdown{ActualCost: .3}})
	require.Empty(t, cmd.WorkbenchJobID)
	require.Nil(t, cmd.WorkbenchUsage)
}
