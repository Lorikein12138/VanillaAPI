package service

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

type ticketWorkerRepoStub struct {
	TicketRepository
	eligible  bool
	completed []bool
}

func (s *ticketWorkerRepoStub) NotificationRecipientEligible(context.Context, domain.TicketNotificationJob) (bool, error) {
	return s.eligible, nil
}
func (s *ticketWorkerRepoStub) CompleteNotification(_ context.Context, _ domain.TicketNotificationJob, success bool) error {
	s.completed = append(s.completed, success)
	return nil
}
func TestTicketNotificationWorkerEligibilityAndRetry(t *testing.T) {
	for _, tc := range []struct {
		eligible              bool
		deliveryErr           error
		wantSent, wantSuccess bool
	}{
		{false, nil, false, true}, {true, nil, true, true}, {true, errors.New("SMTP unavailable"), true, false},
	} {
		repo := &ticketWorkerRepoStub{eligible: tc.eligible}
		sent := false
		worker := TicketWorker{tickets: NewTicketService(repo), deliver: func(context.Context, domain.TicketNotificationJob) error { sent = true; return tc.deliveryErr }}
		worker.process(context.Background(), domain.TicketNotificationJob{ID: 1})
		if sent != tc.wantSent || len(repo.completed) != 1 || repo.completed[0] != tc.wantSuccess {
			t.Fatalf("sent=%v completion=%v", sent, repo.completed)
		}
	}
}

type ticketMailRepo struct {
	ticketWorkerRepoStub
	config           domain.TicketConfig
	eligibilityCalls int
	revokeAt         int
}

func (r *ticketMailRepo) Config(context.Context) (domain.TicketConfig, error) { return r.config, nil }
func (r *ticketMailRepo) NotificationRecipientEligible(context.Context, domain.TicketNotificationJob) (bool, error) {
	r.eligibilityCalls++
	return r.eligible && r.eligibilityCalls != r.revokeAt, nil
}
func (r *ticketMailRepo) AutoClose(context.Context, int) (int, error)      { return 0, nil }
func (r *ticketMailRepo) EnqueueOverdue(context.Context, int) (int, error) { return 0, nil }
func (r *ticketMailRepo) AttachmentUsage(context.Context) (int64, error)   { return 0, nil }

type ticketMailRecipient struct {
	email, changed string
	calls          int
}

func (r *ticketMailRecipient) TicketNotificationRecipient(context.Context, domain.TicketNotificationJob) (TicketNotificationRecipient, error) {
	r.calls++
	email := r.email
	if r.calls > 1 && r.changed != "" {
		email = r.changed
	}
	return TicketNotificationRecipient{Email: email, Name: "Fixture", Number: "TK-20261221-1234"}, nil
}

func TestTicketNotificationWorkerSMTPDeliveryChain(t *testing.T) {
	ctx := t.Context()
	settings := newNotificationEmailMemorySettingRepo()
	smtp := startNotificationEmailTestSMTPServer(t)
	require.NoError(t, settings.SetMultiple(ctx, smtp.settings()))
	require.NoError(t, settings.Set(ctx, SettingKeyFrontendURL, "https://example.invalid/base?secret=remove"))
	email := NewNotificationEmailService(settings, NewEmailService(settings, nil))
	email.RememberRecipientLocale(ctx, 1, "verified@example.com", "en")
	conf := domain.DefaultTicketConfig()
	conf.EmailEvents["replied"] = true
	repo := &ticketMailRepo{ticketWorkerRepoStub: ticketWorkerRepoStub{eligible: true}, config: conf}
	recipient := &ticketMailRecipient{email: "verified@example.com"}
	worker := newTicketWorker(NewTicketService(repo), recipient, email, NewSettingService(settings, &config.Config{}))
	job := domain.TicketNotificationJob{ID: 1, TicketID: 123, RecipientID: 1, RecipientPurpose: domain.TicketRecipientOwner, Type: "replied"}
	process := func(success bool) {
		t.Helper()
		repo.eligibilityCalls = 0
		recipient.calls = 0
		worker.process(ctx, job)
		require.Equal(t, success, repo.completed[len(repo.completed)-1])
	}
	process(true)
	require.Equal(t, int64(1), smtp.messageCount())
	require.Equal(t, 2, repo.eligibilityCalls)
	require.Equal(t, 2, recipient.calls)
	body := smtp.lastMessageBody(t)
	require.Contains(t, body, "TK-20261221-1234")
	require.Contains(t, body, "https://example.invalid/base/tickets?id=123")
	require.NotContains(t, body, "secret=remove")
	require.Contains(t, smtp.lastMessage(), "verified@example.com")
	process(true)
	require.Equal(t, int64(1), smtp.messageCount(), "delivery is deduplicated")
	job.ID++
	repo.revokeAt = 2
	process(true)
	require.Equal(t, 2, repo.eligibilityCalls)
	require.Equal(t, int64(1), smtp.messageCount())
	repo.revokeAt = 0
	recipient.changed = "new@example.com"
	process(false)
	require.Equal(t, 2, recipient.calls)
	require.Equal(t, int64(1), smtp.messageCount())
	recipient.changed = ""
	repo.config.EmailEvents["replied"] = false
	process(true)
	require.Zero(t, recipient.calls)
	repo.config.EmailEvents["replied"] = true
	key := notificationEmailPreferenceKey(NotificationEmailEventTicketActivity, recipient.email)
	require.NoError(t, settings.Set(ctx, key, "unsubscribed"))
	process(true)
	require.Equal(t, int64(1), smtp.messageCount())
	require.NoError(t, settings.Delete(ctx, key))
	unreachable, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, port, err := net.SplitHostPort(unreachable.Addr().String())
	require.NoError(t, err)
	require.NoError(t, unreachable.Close())
	require.NoError(t, settings.Set(ctx, SettingKeySMTPPort, port))
	process(false)
	require.Equal(t, int64(1), smtp.messageCount())
	require.NoError(t, settings.SetMultiple(ctx, smtp.settings()))
	process(true)
	require.Equal(t, int64(2), smtp.messageCount())
	realWorker := ProvideTicketWorker(NewTicketService(repo), recipient, email, NewSettingService(settings, &config.Config{}))
	stopCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	require.NoError(t, realWorker.Stop(stopCtx))
}
