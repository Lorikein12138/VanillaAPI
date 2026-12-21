package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

type TicketNotificationRecipient struct {
	Number string
	Email  string
	Name   string
}
type TicketNotificationRecipientReader interface {
	TicketNotificationRecipient(context.Context, domain.TicketNotificationJob) (TicketNotificationRecipient, error)
}
type TicketWorker struct {
	tickets *TicketService
	deliver func(context.Context, domain.TicketNotificationJob) error
	cancel  context.CancelFunc
	done    chan struct{}
}

func newTicketWorker(tickets *TicketService, recipients TicketNotificationRecipientReader, email *NotificationEmailService, settings *SettingService) *TicketWorker {
	w := &TicketWorker{tickets: tickets}
	w.deliver = func(ctx context.Context, j domain.TicketNotificationJob) error {
		config, err := tickets.Config(ctx)
		if err != nil {
			return err
		}
		if !config.EmailEvents[j.Type] {
			return nil
		}
		recipient, err := recipients.TicketNotificationRecipient(ctx, j)
		if err != nil || recipient.Email == "" {
			return err
		}
		base, err := url.Parse(strings.TrimSpace(settings.GetFrontendURL(ctx)))
		if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") || base.User != nil {
			return fmt.Errorf("ticket notification frontend URL unavailable")
		}
		path := "/tickets"
		if j.RecipientPurpose == domain.TicketRecipientAssignee {
			path = "/admin/tickets"
		}
		base.Path = strings.TrimRight(base.Path, "/") + path
		base.RawPath = ""
		base.Fragment = ""
		base.RawQuery = url.Values{"id": []string{strconv.FormatInt(j.TicketID, 10)}}.Encode()
		input := NotificationEmailSendInput{Event: NotificationEmailEventTicketActivity, UserID: j.RecipientID, RecipientEmail: recipient.Email, RecipientName: recipient.Name, SourceType: "ticket", SourceID: strconv.FormatInt(j.ID, 10), Variables: map[string]string{"ticket_number": recipient.Number, "ticket_event": j.Type, "ticket_url": base.String()}}
		// Check again after template and preferences have been looked up, before SMTP.
		return email.send(ctx, input, func(ctx context.Context) (bool, error) {
			eligible, err := tickets.NotificationRecipientEligible(ctx, j)
			if err != nil || !eligible {
				return false, err
			}
			latest, err := recipients.TicketNotificationRecipient(ctx, j)
			if err != nil {
				return false, err
			}
			if latest.Email != recipient.Email {
				if latest.Email != "" {
					return false, fmt.Errorf("ticket notification recipient changed")
				}
				return false, nil
			}
			current, err := tickets.Config(ctx)
			return current.EmailEvents[j.Type], err
		})
	}
	return w
}

func ProvideTicketWorker(tickets *TicketService, recipients TicketNotificationRecipientReader, email *NotificationEmailService, settings *SettingService) *TicketWorker {
	w := newTicketWorker(tickets, recipients, email, settings)
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.done = make(chan struct{})
	go w.run(ctx)
	return w
}

func (w *TicketWorker) Stop(ctx context.Context) error {
	w.cancel()
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *TicketWorker) run(ctx context.Context) {
	defer close(w.done)
	mail := time.NewTicker(5 * time.Second)
	defer mail.Stop()
	maintenance := time.NewTicker(time.Minute)
	defer maintenance.Stop()
	w.maintain(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-maintenance.C:
			w.maintain(ctx)
		case <-mail.C:
			// Claim only as each job is ready to send, preventing a stale batch lease.
			if ctx.Err() != nil {
				return
			}
			jobs, err := w.tickets.ClaimNotifications(ctx, 1)
			if err != nil {
				slog.Warn("Ticket notification claim failed")
				continue
			}
			if len(jobs) > 0 {
				w.process(ctx, jobs[0])
			}
		}
	}
}
func (w *TicketWorker) process(ctx context.Context, job domain.TicketNotificationJob) {
	// Database operations plus the existing SMTP transport's bounded 40s maximum
	// run well within a ten-minute claim. Never continue after cancellation.
	sendCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	eligible, err := w.tickets.NotificationRecipientEligible(sendCtx, job)
	if err == nil && eligible {
		err = w.deliver(sendCtx, job)
	}
	if err != nil {
		slog.Warn("Ticket notification delivery failed", "job_id", job.ID)
	}
	// Release the lease after SMTP completes even if the worker was stopped.
	finishCtx, finishCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer finishCancel()
	if e := w.tickets.CompleteNotification(finishCtx, job, err == nil); e != nil {
		slog.Warn("Ticket notification completion failed", "job_id", job.ID)
	}
}

func (w *TicketWorker) maintain(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := w.tickets.AutoClose(ctx, 100); err != nil {
		slog.Warn("Ticket auto close failed")
	}
	if _, err := w.tickets.EnqueueOverdue(ctx, 100); err != nil {
		slog.Warn("Ticket overdue notification enqueue failed")
	}
	config, err := w.tickets.Config(ctx)
	if err != nil {
		slog.Warn("Ticket capacity configuration unavailable")
		return
	}
	usage, err := w.tickets.AttachmentUsage(ctx)
	if err != nil {
		slog.Warn("Ticket capacity unavailable")
		return
	}
	if usage >= int64(config.TotalAttachmentWarningMiB)*TicketMiB {
		slog.Warn("Ticket attachment capacity warning", "bytes", usage, "threshold_mib", config.TotalAttachmentWarningMiB)
	}
}
