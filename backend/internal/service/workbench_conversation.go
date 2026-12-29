package service

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	workbenchContextTurns = 12
	workbenchContextChars = 48000
)

type WorkbenchConversation struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Revision     int64     `json:"revision"`
	Preview      string    `json:"preview"`
	LatestJobID  string    `json:"latest_job_id"`
	Model        string    `json:"model"`
	GroupName    string    `json:"group_name"`
	LastActiveAt time.Time `json:"last_active_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	ActiveJobID  string    `json:"active_job_id,omitempty"`
	Favorite     bool      `json:"favorite"`
}

type WorkbenchConversationPage struct {
	Conversation WorkbenchConversation `json:"conversation"`
	Items        []WorkbenchJob        `json:"items"`
	HasMore      bool                  `json:"has_more"`
}

type WorkbenchConversationChange struct {
	Title    *string `json:"title"`
	Favorite *bool   `json:"favorite"`
}

// Reconstruct previously signed jobs admitted before configurable context.
func workbenchContext(jobs []WorkbenchJob, prompt string) []WorkbenchMessage {
	if len(jobs) == 0 {
		return nil
	}
	history := make([]WorkbenchMessage, 0, 2*len(jobs)+len(jobs[0].Input.Messages))
	history = append(history, jobs[0].Input.Messages...)
	for i := range jobs {
		history = append(history, WorkbenchMessage{Role: "user", Text: jobs[i].Input.Prompt}, WorkbenchMessage{Role: "assistant", Text: jobs[i].Text})
	}
	remaining := workbenchContextChars - utf8.RuneCountInString(strings.TrimSpace(prompt))
	start := len(history)
	for start >= 2 && len(history)-start < 2*workbenchContextTurns {
		pair := history[start-2 : start]
		remaining -= utf8.RuneCountInString(pair[0].Text) + utf8.RuneCountInString(pair[1].Text)
		if remaining < 0 || pair[0].Role != "user" || pair[1].Role != "assistant" ||
			strings.TrimSpace(pair[0].Text) == "" || strings.TrimSpace(pair[1].Text) == "" {
			break
		}
		start -= 2
	}
	if start == len(history) {
		return nil
	}
	return history[start:]
}

type workbenchContextInfo struct {
	truncated  bool
	compressed bool
	turns      int
	items      []WorkbenchJob
	retiring   *WorkbenchConversation
}

func (s *WorkbenchService) prepareConversation(ctx context.Context, uid int64, o *WorkbenchOption, raw *WorkbenchCreate, execution *WorkbenchExecution) (workbenchContextInfo, error) {
	admitted := execution != nil
	var info workbenchContextInfo
	// The only accepted client-side history is an already admitted legacy
	// request. Current clients provide an ID and the revision they have read.
	if len(raw.Messages) > 0 && (!admitted || raw.ConversationID != "") {
		return info, ErrWorkbenchInvalid
	}
	if raw.ConversationID == "" {
		if raw.ConversationRevision != 0 {
			return info, ErrWorkbenchInvalid
		}
		if o.Kind == "text" && admitted {
			o.retiringConversationID = execution.RetiringConversationID
		} else if o.Kind == "text" {
			list, err := s.repo.Conversations(ctx, uid)
			if err != nil {
				return info, err
			}
			if len(list) >= WorkbenchMaxConversations {
				info.retiring = &list[len(list)-1]
				o.retiringConversationID = info.retiring.ID
			}
		}
		return info, nil
	}
	if o.Kind != "text" || !WorkbenchValidID(raw.ConversationID) || raw.ConversationRevision < 1 {
		return info, ErrWorkbenchInvalid
	}
	_, configured := raw.Parameters["context_window"]
	legacy := admitted && !configured
	// Each turn can carry a large answer. Keep database pages small and
	// bound history work independently of the user-provided window.
	limit := 4
	if legacy {
		limit = workbenchContextTurns
	}
	page, err := s.repo.Conversation(ctx, uid, raw.ConversationID, 0, limit)
	if err != nil {
		return info, err
	}
	if page.Conversation.Revision != raw.ConversationRevision || len(page.Items) == 0 {
		return info, ErrWorkbenchConversationChanged
	}
	if page.Conversation.ActiveJobID != "" && (!admitted || page.Conversation.ActiveJobID != execution.ID) {
		return info, ErrWorkbenchInUse
	}
	info.truncated = page.HasMore
	if legacy {
		raw.Messages = workbenchContext(page.Items, raw.Prompt)
		info.turns = len(raw.Messages) / 2
		info.truncated = page.HasMore || len(raw.Messages) < 2*len(page.Items)+len(page.Items[0].Input.Messages)
	} else {
		info.items = page.Items
		const maxReadTurns = 128
		budget := min(16<<20, (raw.number("context_window")-raw.number("max_tokens"))*inflightInputBytesPerTokenEstimate)
		for page.HasMore && len(info.items) < maxReadTurns {
			for _, job := range page.Items {
				budget -= len(job.Text) + len(job.Input.Prompt)
			}
			before := page.Items[0].ConversationTurn
			if budget <= 0 || before <= 1 {
				break
			}
			page, err = s.repo.Conversation(ctx, uid, raw.ConversationID, before, limit)
			if err != nil {
				return info, err
			}
			if page.Conversation.Revision != raw.ConversationRevision || len(page.Items) == 0 || page.Items[len(page.Items)-1].ConversationTurn != before-1 {
				return info, ErrWorkbenchConversationChanged
			}
			info.items = append(page.Items, info.items...)
			info.truncated = page.HasMore
		}
	}
	return info, nil
}

func (s *WorkbenchService) Conversations(ctx context.Context, uid int64) ([]WorkbenchConversation, error) {
	return s.repo.Conversations(ctx, uid)
}

func (s *WorkbenchService) Conversation(ctx context.Context, uid int64, id string, before int64, size int) (WorkbenchConversationPage, error) {
	if before < 0 || size < 1 || size > 50 {
		return WorkbenchConversationPage{}, ErrWorkbenchInvalid
	}
	return s.repo.Conversation(ctx, uid, id, before, size)
}

func (s *WorkbenchService) UpdateConversation(ctx context.Context, uid int64, id string, change WorkbenchConversationChange) (WorkbenchConversation, error) {
	if err := s.RequireEnabled(ctx); err != nil {
		return WorkbenchConversation{}, err
	}
	if (change.Title == nil) == (change.Favorite == nil) {
		return WorkbenchConversation{}, ErrWorkbenchInvalid
	}
	if change.Title != nil {
		title := strings.TrimSpace(*change.Title)
		if !workbenchValidText(title, 80) || strings.ContainsAny(title, "\r\n") {
			return WorkbenchConversation{}, ErrWorkbenchInvalid
		}
		change.Title = &title
	}
	return s.repo.UpdateConversation(ctx, uid, id, change)
}

func (s *WorkbenchService) DeleteConversation(ctx context.Context, uid int64, id string) error {
	return s.repo.DeleteConversation(ctx, uid, id)
}

// Export an immutable prefix in bounded pages. Preflight all pages before
// committing a 200. The byte count makes a mid-transfer failure detectable by
// the client without buffering a whole private transcript in RAM or on disk.
func (s *WorkbenchService) ExportConversation(ctx context.Context, uid int64, id string, begin func(int64) io.Writer) error {
	const batch = 20
	first, err := s.repo.Conversation(ctx, uid, id, batch+1, batch)
	if err != nil {
		return err
	}
	revision := first.Conversation.Revision
	write := func(w io.Writer) error {
		if _, err := fmt.Fprintf(w, "%s\n\n", first.Conversation.Title); err != nil {
			return err
		}
		for start := int64(1); start <= revision; start += batch {
			page := first
			count := min(int64(batch), revision-start+1)
			if start > 1 {
				var readErr error
				page, readErr = s.repo.Conversation(ctx, uid, id, start+count, int(count))
				if readErr != nil {
					return readErr
				}
			}
			if int64(len(page.Items)) != count {
				return ErrWorkbenchMissing
			}
			for i, job := range page.Items {
				if job.ConversationTurn != start+int64(i) {
					return ErrWorkbenchMissing
				}
				if err := writeWorkbenchTurn(w, job); err != nil {
					return err
				}
			}
		}
		return nil
	}
	var length workbenchExportSize
	if err := write(&length); err != nil {
		return err
	}
	return write(begin(int64(length)))
}

type workbenchExportSize int64

func (n *workbenchExportSize) Write(b []byte) (int, error) {
	*n += workbenchExportSize(len(b))
	return len(b), nil
}

func writeWorkbenchTurn(w io.Writer, job WorkbenchJob) error {
	if job.ConversationTurn == 1 {
		for _, m := range job.Input.Messages {
			label := "我"
			if m.Role == "assistant" {
				label = "助手"
			}
			if _, err := fmt.Fprintf(w, "%s\n%s\n\n", label, m.Text); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintf(w, "我\n%s\n\n%s · %s\n%s\n\n", job.Input.Prompt, job.Model, job.GroupName, job.Text)
	return err
}
