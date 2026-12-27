//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchConversationUsesOnlyTheRecentCompleteSuffix(t *testing.T) {
	var jobs []WorkbenchJob
	for i := 1; i <= 14; i++ {
		jobs = append(jobs, WorkbenchJob{Status: "succeeded", BillingStatus: "settled", Input: WorkbenchCreate{Prompt: fmt.Sprintf("q%d", i)}, Text: fmt.Sprintf("a%d", i)})
	}
	first := workbenchContext(jobs, "hello")
	require.Len(t, first, 24)
	require.Equal(t, WorkbenchMessage{Role: "user", Text: "q3"}, first[0])
	require.Equal(t, WorkbenchMessage{Role: "assistant", Text: "a14"}, first[23])
	jobs[12].Text = strings.Repeat("甲", 48000)
	require.Equal(t, first[22:], workbenchContext(jobs, "hello"), "never skip an oversized intermediate turn")
	jobs[13].Text = strings.Repeat("界", 47996)
	require.Len(t, workbenchContext(jobs, "一"), 2)
	require.Empty(t, workbenchContext(jobs, "一二"))
	// A migrated job can carry context from before the first available receipt.
	legacy := jobs[:1]
	legacy[0].Input.Messages = []WorkbenchMessage{{"user", "earlier"}, {"assistant", "reply"}}
	require.Len(t, workbenchContext(legacy, "continue"), 4)
}

type wbConversationRepo struct {
	*wbTestRepo
	page WorkbenchConversationPage
}

func (r *wbConversationRepo) Conversation(_ context.Context, uid int64, id string, _ int64, _ int) (WorkbenchConversationPage, error) {
	if uid != 17 || id != r.page.Conversation.ID {
		return WorkbenchConversationPage{}, ErrWorkbenchMissing
	}
	return r.page, nil
}
func TestWorkbenchConversationSignedContextAndNoStoredCopies(t *testing.T) {
	s, base, catalog, _ := wbTestService()
	id := uuid.NewString()
	r := &wbConversationRepo{wbTestRepo: base, page: WorkbenchConversationPage{
		Conversation: WorkbenchConversation{ID: id, Revision: 1},
		Items:        []WorkbenchJob{{Input: WorkbenchCreate{Prompt: "previous question"}, Text: "first answer", Status: "succeeded", BillingStatus: "settled"}},
	}}
	s.repo = r
	ctx := context.Background()
	in := WorkbenchCreate{OptionID: catalog.items[0].ID, Prompt: "next", ConversationID: id, ConversationRevision: 1}
	q, err := s.Quote(ctx, 17, in)
	require.NoError(t, err)
	require.Equal(t, 1, q.ContextTurns)
	require.False(t, q.ContextTruncated)
	tampered := in
	tampered.Messages = []WorkbenchMessage{{"user", "arbitrary"}, {"assistant", "unverified"}}
	_, err = s.Quote(ctx, 17, tampered)
	require.ErrorIs(t, err, ErrWorkbenchInvalid)
	r.page.Items[0].Text = "another answer"
	_, err = s.Submit(ctx, 17, uuid.NewString(), q.QuoteID, in)
	require.ErrorIs(t, err, ErrWorkbenchPrice)
	r.page.Items[0].Text = "first answer"
	r.page.Conversation.Revision = 2
	_, err = s.Submit(ctx, 17, uuid.NewString(), q.QuoteID, in)
	require.ErrorIs(t, err, ErrWorkbenchConversationChanged)
	r.page.Conversation.Revision = 1
	receipt := uuid.NewString()
	_, err = s.Submit(ctx, 17, receipt, q.QuoteID, in)
	require.NoError(t, err)
	require.Empty(t, base.job.Input.Messages)
	require.Equal(t, id, base.job.Input.ConversationID)
	verified, err := s.offer(ctx, 17, base.job.Input, base.job.QuoteID, base.job)
	require.NoError(t, err)
	require.Equal(t, []WorkbenchMessage{{"user", "previous question"}, {"assistant", "first answer"}}, verified.input.Messages)
	r.page.Conversation.Revision = 2
	_, err = s.Submit(ctx, 17, receipt, "replayed", in)
	require.NoError(t, err)
	for _, invalid := range []WorkbenchCreate{
		{OptionID: in.OptionID, Prompt: "bad", ConversationID: id},
		{OptionID: in.OptionID, Prompt: "bad", ConversationRevision: 1},
		{OptionID: in.OptionID, Prompt: "bad", ConversationID: "garbage", ConversationRevision: 1},
	} {
		_, err = s.Quote(ctx, 17, invalid)
		require.True(t, errors.Is(err, ErrWorkbenchInvalid))
	}
}
