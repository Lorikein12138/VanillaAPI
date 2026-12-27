//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchConversationTurnsRetentionAndBilling(t *testing.T) {
	r, seed := wbTestExecution(t)
	ctx := context.Background()
	uid := seed.UserID
	account := mustCreateAccount(t, integrationEntClient, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	billing := NewUsageBillingRepository(integrationEntClient, integrationDB)
	draft := func(id string, revision int64) service.WorkbenchExecution {
		e := seed
		e.ID, e.IdempotencyKey = uuid.NewString(), uuid.NewString()
		e.Input.Prompt = fmt.Sprintf("question %d", revision+1)
		e.Input.ConversationID, e.Input.ConversationRevision = id, revision
		return e
	}
	run := func(e service.WorkbenchExecution, status string) service.WorkbenchJob {
		t.Helper()
		_, err := r.Enqueue(ctx, e)
		require.NoError(t, err)
		j, err := r.Claim(ctx)
		require.NoError(t, err)
		require.NotNil(t, j)
		require.Equal(t, e.ID, j.ID)
		require.NoError(t, r.Permit(ctx, j))
		out := service.WorkbenchOutcome{Status: status}
		if status == "failed" {
			out.NoCharge = true
			require.NoError(t, r.Finish(ctx, j, out))
		} else {
			if j.Kind == "text" {
				out.Text = fmt.Sprintf("answer %d", e.Input.ConversationRevision+1)
			} else {
				out.Files = []service.WorkbenchFile{{WorkbenchAsset: service.WorkbenchAsset{ID: uuid.NewString(), Name: "scene.png", MIME: "image/png", Kind: "image"}, Content: []byte("scene")}}
			}
			cmd := &service.UsageBillingCommand{AccountID: account.ID, UserID: uid, APIKeyID: j.APIKeyID, RequestID: uuid.NewString(), WorkbenchJobID: e.ID, BalanceCost: .1, BillingType: service.BillingTypeBalance,
				WorkbenchUsage: &service.UsageLog{Model: e.Model, GroupID: &e.GroupID, RateMultiplier: 1}, WorkbenchDelivery: &service.WorkbenchDelivery{LeaseID: j.LeaseID, Outcome: out}}
			applied, err := billing.Apply(ctx, cmd)
			require.NoError(t, err)
			require.True(t, applied.Applied)
			again, err := billing.Apply(ctx, cmd)
			require.NoError(t, err)
			require.False(t, again.Applied)
		}
		result, err := r.Job(ctx, uid, e.ID)
		require.NoError(t, err)
		return result
	}
	media := draft("", 0)
	media.Kind, media.Protocol, media.Operation = "image", "images", "image"
	image := run(media, "succeeded")
	run(draft("", 0), "failed")
	list, err := r.Conversations(ctx, uid)
	require.NoError(t, err)
	require.Empty(t, list)
	first := run(draft("", 0), "succeeded")
	id := first.ConversationID
	require.NotEmpty(t, id)
	require.EqualValues(t, 1, first.ConversationTurn)
	_, err = r.Conversation(ctx, uid+1, id, 0, 20)
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	title := "private thread"
	_, err = r.UpdateConversation(ctx, uid+1, id, service.WorkbenchConversationChange{Title: &title})
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	require.ErrorIs(t, r.DeleteConversation(ctx, uid+1, id), service.ErrWorkbenchMissing)
	renamed, err := r.UpdateConversation(ctx, uid, id, service.WorkbenchConversationChange{Title: &title})
	require.NoError(t, err)
	require.Equal(t, title, renamed.Title)
	require.Equal(t, first.ExpiresAt, renamed.ExpiresAt)
	busy := draft(id, 1)
	_, err = r.Enqueue(ctx, busy)
	require.NoError(t, err)
	inFlight, err := r.Conversation(ctx, uid, id, 0, 20)
	require.NoError(t, err)
	require.Equal(t, busy.ID, inFlight.Conversation.ActiveJobID)
	_, err = r.Enqueue(ctx, draft(id, 1))
	require.ErrorIs(t, err, service.ErrWorkbenchInUse)
	require.ErrorIs(t, r.DeleteConversation(ctx, uid, id), service.ErrWorkbenchInUse)
	_, err = r.Cancel(ctx, uid, busy.ID)
	require.NoError(t, err)
	run(draft(id, 1), "failed")
	still, err := r.Conversation(ctx, uid, id, 0, 20)
	require.NoError(t, err)
	require.Equal(t, renamed, still.Conversation)
	for i := int64(1); i < 23; i++ {
		e := draft(id, i)
		if i == 2 {
			e.Model = "second"
		}
		res := run(e, "succeeded")
		require.Equal(t, i+1, res.ConversationTurn)
		require.Equal(t, id, res.ConversationID)
		require.Empty(t, res.Input.Messages)
		require.NotNil(t, res.UsageID)
	}
	_, err = r.Enqueue(ctx, draft(id, 1))
	require.ErrorIs(t, err, service.ErrWorkbenchConversationChanged)
	page, err := r.Conversation(ctx, uid, id, 0, 20)
	require.NoError(t, err)
	require.True(t, page.HasMore)
	require.Len(t, page.Items, 20)
	require.EqualValues(t, 4, page.Items[0].ConversationTurn)
	require.EqualValues(t, 23, page.Conversation.Revision)
	require.Equal(t, "answer 23", page.Conversation.Preview)
	require.WithinDuration(t, time.Now().Add(168*time.Hour), page.Conversation.ExpiresAt, 5*time.Second)
	_, err = integrationDB.Exec("UPDATE workbench_jobs SET expires_at=now()-INTERVAL '1 minute' WHERE id=$1", first.ID)
	require.NoError(t, err)
	require.NoError(t, r.Sweep(ctx))
	older, err := r.Conversation(ctx, uid, id, 4, 20)
	require.NoError(t, err)
	require.False(t, older.HasMore)
	require.Len(t, older.Items, 3)
	require.Equal(t, page.Conversation.ExpiresAt, older.Items[0].ExpiresAt)
	require.Equal(t, "second", older.Items[2].Model)
	_, n, err := r.Jobs(ctx, uid, service.WorkbenchFilter{History: true})
	require.NoError(t, err)
	require.Equal(t, 4, n, "one image, one cancelled turn and two failures")
	for i := 0; i < 9; i++ {
		run(draft("", 0), "succeeded")
	}
	full, err := r.Conversations(ctx, uid)
	require.NoError(t, err)
	require.Len(t, full, 10)
	require.Equal(t, id, full[9].ID)
	_, err = r.Enqueue(ctx, draft("", 0))
	require.ErrorIs(t, err, service.ErrWorkbenchConversationChanged, "an old quote cannot retire an unannounced thread")
	// Even when hidden at seven days, an already dispatched reply owns a
	// slot until its success or failure is known. A new chat cannot silently
	// evict some other thread if this one finishes after admission.
	active := draft(id, 23)
	_, err = r.Enqueue(ctx, active)
	require.NoError(t, err)
	pending, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, pending)
	require.NoError(t, r.Permit(ctx, pending))
	_, err = integrationDB.Exec("UPDATE workbench_conversations SET expires_at=now()-interval '1 minute' WHERE user_id=$1 AND id=$2", uid, id)
	require.NoError(t, err)
	require.NoError(t, r.Sweep(ctx))
	_, err = r.Conversation(ctx, uid, id, 0, 20)
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	_, err = r.Job(ctx, uid, first.ID)
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	running, err := r.Job(ctx, uid, pending.ID)
	require.NoError(t, err, "an in-flight reply must remain trackable after its history expires")
	require.Equal(t, "running", running.Status)
	require.Empty(t, running.Input.Messages)
	require.True(t, running.ExpiresAt.After(time.Now()))
	_, err = r.Enqueue(ctx, draft("", 0))
	require.ErrorIs(t, err, service.ErrWorkbenchInUse)
	_, err = integrationDB.Exec("UPDATE workbench_conversations SET expires_at=$3 WHERE user_id=$1 AND id=$2", uid, id, page.Conversation.ExpiresAt)
	require.NoError(t, err)
	require.NoError(t, r.Finish(ctx, pending, service.WorkbenchOutcome{Status: "failed", NoCharge: true}))
	extra := draft("", 0)
	extra.RetiringConversationID = id
	run(extra, "failed")
	_, err = r.Job(ctx, uid, first.ID)
	require.NoError(t, err)
	extra.ID, extra.IdempotencyKey = uuid.NewString(), uuid.NewString()
	latest := run(extra, "succeeded")
	store, err := r.Storage(ctx, uid)
	require.NoError(t, err)
	require.Len(t, store.RetainedConversationIDs, 10)
	require.NotContains(t, store.RetainedConversationIDs, id)
	require.Equal(t, []string{image.ID}, store.RetainedGenerationIDs)
	_, err = r.Job(ctx, uid, first.ID)
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	var count int
	require.NoError(t, integrationDB.QueryRow(`SELECT count(*) FROM workbench_jobs WHERE user_id=$1 AND kind='text'
  AND deleted_at IS NOT NULL AND input='{}' AND output_text='' AND quote_id='' AND conversation_id IS NULL AND billing_request_id IS NOT NULL`, uid).Scan(&count))
	require.Equal(t, 23, count)
	require.NoError(t, r.DeleteConversation(ctx, uid, latest.ConversationID))
	_, err = integrationDB.Exec("UPDATE workbench_conversations SET expires_at=now()-INTERVAL '1 minute' WHERE id=$1", full[0].ID)
	require.NoError(t, err)
	_, err = r.Job(ctx, uid, full[0].LatestJobID)
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	require.NoError(t, r.Sweep(ctx))
	require.NoError(t, integrationDB.QueryRow("SELECT count(*) FROM workbench_conversations WHERE user_id=$1", uid).Scan(&count))
	require.Equal(t, 8, count)
	var balance float64
	require.NoError(t, integrationDB.QueryRow("SELECT balance,(SELECT COUNT(*) FROM usage_logs WHERE user_id=$1) FROM users WHERE id=$1", uid).Scan(&balance, &count))
	require.Equal(t, 34, count)
	require.InDelta(t, 6.6, balance, 1e-8)
}
