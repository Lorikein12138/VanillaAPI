//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func wbTestExecution(t *testing.T) (*workbenchRepository, service.WorkbenchExecution) {
	t.Helper()
	user := mustCreateUser(t, integrationEntClient, &service.User{Balance: 10})
	group := mustCreateGroup(t, integrationEntClient, &service.Group{Name: "wb-" + uuid.NewString(), Platform: service.PlatformOpenAI, RateMultiplier: 1})
	_, err := integrationDB.Exec("INSERT INTO settings(key,value) VALUES('creation_workbench_enabled','true') ON CONFLICT(key) DO UPDATE SET value='true'")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = integrationDB.Exec("DELETE FROM settings WHERE key='creation_workbench_enabled'")
	})
	return &workbenchRepository{db: integrationDB}, service.WorkbenchExecution{UserID: user.ID, Protocol: "responses", IdempotencyKey: uuid.NewString(), Fingerprint: "fingerprint", QuoteID: "terms", WorkbenchJob: service.WorkbenchJob{ID: uuid.NewString(), GroupID: group.ID, GroupName: group.Name, Model: "public", Operation: "text", Kind: "text", EstimatedCost: .5, Input: service.WorkbenchCreate{OptionID: "a", Prompt: "hello", Parameters: map[string]any{"max_tokens": 128}}}}
}

func TestWorkbenchPrivateAssetsDraftsAndConcurrency(t *testing.T) {
	r, e := wbTestExecution(t)
	ctx := context.Background()
	draft := service.WorkbenchDraft{Kind: "text", Data: json.RawMessage(`{"prompt":"private"}`)}
	d, err := r.SaveDraft(ctx, e.UserID, draft)
	require.NoError(t, err)
	require.Equal(t, int64(1), d.Revision)
	_, err = r.SaveDraft(ctx, e.UserID, draft)
	require.ErrorIs(t, err, service.ErrWorkbenchDraftConflict)
	drafts, err := r.Drafts(ctx, e.UserID+10000)
	require.NoError(t, err)
	require.Empty(t, drafts)
	d, err = r.SaveDraft(ctx, e.UserID, d)
	require.NoError(t, err)
	require.Equal(t, int64(2), d.Revision)
	require.NoError(t, r.DeleteDraft(ctx, e.UserID, "text"))
	file := service.WorkbenchFile{WorkbenchAsset: service.WorkbenchAsset{ID: uuid.NewString(), Kind: "image", Name: "photo.png", MIME: "image/png", Size: 4}, Content: []byte{1, 2, 3, 4}}
	saved, err := r.SaveAsset(ctx, e.UserID, file)
	require.NoError(t, err)
	_, err = r.File(ctx, e.UserID+10000, saved.ID)
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	require.ErrorIs(t, r.DeleteAsset(ctx, e.UserID+10000, saved.ID), service.ErrWorkbenchMissing)
	f, err := r.File(ctx, e.UserID, saved.ID)
	require.NoError(t, err)
	require.Equal(t, file.Content, f.Content)
	storage, err := r.Storage(ctx, e.UserID)
	require.NoError(t, err)
	require.Equal(t, int64(4), storage.UsedBytes)
	e.Input.Assets = []service.WorkbenchReference{{ID: saved.ID, Role: "image"}}
	var wg sync.WaitGroup
	ids := make([]string, 5)
	errs := make([]error, len(ids))
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			copyE := e
			copyE.ID = uuid.NewString()
			j, err := r.Enqueue(ctx, copyE)
			errs[i] = err
			ids[i] = j.ID
		}()
	}
	wg.Wait()
	for i := range ids {
		require.NoError(t, errs[i])
		require.Equal(t, ids[0], ids[i])
	}
	e.Fingerprint = "different"
	_, err = r.Enqueue(ctx, e)
	require.ErrorIs(t, err, service.ErrWorkbenchConflict)
	require.ErrorIs(t, r.DeleteAsset(ctx, e.UserID, saved.ID), service.ErrWorkbenchInUse)
	_, err = r.Job(ctx, e.UserID+10000, ids[0])
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	list, total, err := r.Jobs(ctx, e.UserID, service.WorkbenchFilter{Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, 1, total)
	_, err = r.Cancel(ctx, e.UserID, ids[0])
	require.NoError(t, err)
	require.NoError(t, r.DeleteAsset(ctx, e.UserID, saved.ID))
	require.NoError(t, r.DeleteJob(ctx, e.UserID, ids[0]))
	_, err = r.Job(ctx, e.UserID, ids[0])
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
}

func TestWorkbenchLedgerBillingIdentityAndReplay(t *testing.T) {
	r, e := wbTestExecution(t)
	ctx := context.Background()
	_, err := r.Enqueue(ctx, e)
	require.NoError(t, err)
	claimed, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, claimed)
	require.Equal(t, e.ID, claimed.ID)
	require.Positive(t, claimed.APIKeyID)
	recovered, err := r.Submission(ctx, e.UserID, e.IdempotencyKey)
	require.NoError(t, err)
	require.Equal(t, e.ID, recovered.ID)
	foreign, err := r.Submission(ctx, e.UserID+1, e.IdempotencyKey)
	require.NoError(t, err)
	require.Nil(t, foreign)
	keys := NewAPIKeyRepository(integrationEntClient, integrationDB)
	_, err = keys.GetByID(ctx, claimed.APIKeyID)
	require.ErrorIs(t, err, service.ErrAPIKeyNotFound)
	rows, _, err := keys.ListByUserID(ctx, e.UserID, pagination.PaginationParams{Page: 1, PageSize: 10}, service.APIKeyListFilters{})
	require.NoError(t, err)
	require.Empty(t, rows)
	_, err = r.Cancel(ctx, e.UserID, e.ID)
	require.ErrorIs(t, err, service.ErrWorkbenchInUse)
	require.NoError(t, r.Permit(ctx, claimed))
	repo := NewUsageBillingRepository(integrationEntClient, integrationDB)
	cmd := &service.UsageBillingCommand{UserID: e.UserID, APIKeyID: claimed.APIKeyID, RequestID: uuid.NewString(), BalanceCost: .42, WorkbenchJobID: e.ID, BillingType: service.BillingTypeBalance}
	account := mustCreateAccount(t, integrationEntClient, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	cmd.AccountID = account.ID
	_, err = repo.Apply(ctx, cmd)
	require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	cmd.WorkbenchUsage = &service.UsageLog{Model: "public", GroupID: &e.GroupID, RateMultiplier: 1}
	_, err = repo.Apply(ctx, cmd)
	require.Error(t, err, "a synchronous charge must include its delivery")
	cmd.WorkbenchDelivery = &service.WorkbenchDelivery{LeaseID: claimed.LeaseID, Outcome: service.WorkbenchOutcome{Status: "succeeded", Text: "reply"}}
	result, err := repo.Apply(ctx, cmd)
	require.NoError(t, err)
	require.True(t, result.Applied)
	result, err = repo.Apply(ctx, cmd)
	require.NoError(t, err)
	require.False(t, result.Applied)
	other := *cmd
	other.RequestID = uuid.NewString()
	_, err = repo.Apply(ctx, &other)
	require.Error(t, err)
	var balance float64
	require.NoError(t, integrationDB.QueryRow("SELECT balance FROM users WHERE id=$1", e.UserID).Scan(&balance))
	require.InDelta(t, 9.58, balance, 1e-8)
	require.Error(t, r.Finish(ctx, claimed, service.WorkbenchOutcome{Status: "succeeded", Text: "duplicate"}))
	job, err := r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.Equal(t, "reply", job.Text)
	require.NotNil(t, job.UsageID)
	require.Equal(t, "settled", job.BillingStatus)
	require.Equal(t, .42, *job.ActualCost)
	fav := true
	conv, err := r.UpdateConversation(ctx, e.UserID, job.ConversationID, service.WorkbenchConversationChange{Favorite: &fav})
	require.NoError(t, err)
	require.True(t, conv.Favorite)
	require.ErrorIs(t, r.DeleteJob(ctx, e.UserID, e.ID), service.ErrWorkbenchConversationTurn)
	require.NoError(t, r.DeleteConversation(ctx, e.UserID, job.ConversationID))
	retired, err := r.Submission(ctx, e.UserID, e.IdempotencyKey)
	require.Nil(t, retired)
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	retired, err = r.Submission(ctx, e.UserID+1, e.IdempotencyKey)
	require.NoError(t, err)
	require.Nil(t, retired)
	var amount float64
	require.NoError(t, integrationDB.QueryRow("SELECT actual_cost FROM workbench_jobs WHERE id=$1", e.ID).Scan(&amount))
	require.Equal(t, .42, amount)
}

func TestWorkbenchRecoveredWorkerNeverRepeatsDispatchedPOST(t *testing.T) {
	r, e := wbTestExecution(t)
	ctx := context.Background()
	_, err := r.Enqueue(ctx, e)
	require.NoError(t, err)
	first, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, first)
	require.NoError(t, r.Permit(ctx, first))
	_, err = integrationDB.Exec("UPDATE workbench_jobs SET lease_until=now()-interval '1 minute' WHERE id=$1", e.ID)
	require.NoError(t, err)
	require.NoError(t, r.Sweep(ctx))
	next, err := r.Claim(ctx)
	require.NoError(t, err)
	require.Nil(t, next)
	job, err := r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.Equal(t, "unknown", job.Status)
	_, err = integrationDB.Exec("UPDATE workbench_jobs SET expires_at=$1 WHERE id=$2", time.Now().Add(-time.Hour), e.ID)
	require.NoError(t, err)
	require.NoError(t, r.Sweep(ctx))
	_, err = r.Job(ctx, e.UserID, e.ID)
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
}
