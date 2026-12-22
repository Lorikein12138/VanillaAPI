package domain

import (
	"encoding/json"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	TicketPending        = "pending"
	TicketInProgress     = "in_progress"
	TicketWaitingUser    = "waiting_user"
	TicketResolved       = "resolved"
	TicketClosed         = "closed"
	TicketPublic         = "public"
	TicketInternal       = "internal"
	TicketEnabledSetting = "support_tickets_enabled"
	TicketConfigSetting  = "support_tickets_config"
)

var (
	ErrTicketNotFound  = infraerrors.NotFound("TICKET_NOT_FOUND", "Ticket not found")
	ErrTicketForbidden = infraerrors.Forbidden("TICKET_FORBIDDEN", "Ticket operation is forbidden")
	ErrTicketDisabled  = infraerrors.Forbidden("TICKETS_DISABLED", "Support tickets are disabled")
	ErrTicketConflict  = infraerrors.Conflict("TICKET_CONFLICT", "Ticket changed or the request ID is already in use")
	ErrTicketInvalid   = infraerrors.BadRequest("TICKET_INVALID", "Invalid ticket operation")
	ErrTicketLimit     = infraerrors.New(429, "TICKET_LIMIT", "Ticket limit exceeded")
)

func ValidTicketStatus(value string) bool {
	switch value {
	case TicketPending, TicketInProgress, TicketWaitingUser, TicketResolved, TicketClosed:
		return true
	}
	return false
}
func ValidTicketPriority(value string) bool {
	switch value {
	case "low", "normal", "high", "urgent":
		return true
	}
	return false
}

func ValidateTicketStatusChange(from, to string, admin bool, reason string) error {
	if !ValidTicketStatus(from) || !ValidTicketStatus(to) {
		return ErrTicketInvalid
	}
	if from == to {
		return nil
	}
	if to == TicketClosed || from == TicketClosed || (from == TicketResolved && to == TicketPending) {
		if strings.TrimSpace(reason) == "" {
			return ErrTicketInvalid
		}
	}
	if !admin {
		if (from != TicketClosed && to == TicketClosed) || ((from == TicketClosed || from == TicketResolved) && to == TicketPending) {
			return nil
		}
		return ErrTicketForbidden
	}
	if (from == TicketClosed && to != TicketPending) || (from == TicketResolved && to != TicketPending && to != TicketClosed) {
		return ErrTicketInvalid
	}
	return nil
}

func TicketReplyStatus(from string, admin bool, visibility, requested string) (string, error) {
	if !ValidTicketStatus(from) || from == TicketClosed {
		return "", ErrTicketInvalid
	}
	if visibility == TicketInternal && admin && requested == "" {
		return from, nil
	}
	if visibility != TicketPublic {
		return "", ErrTicketForbidden
	}
	if !admin {
		if requested != "" {
			return "", ErrTicketForbidden
		}
		return TicketPending, nil
	}
	if requested != "" {
		if requested == TicketClosed || ValidateTicketStatusChange(from, requested, true, "public reply") != nil {
			return "", ErrTicketInvalid
		}
		return requested, nil
	}
	if from == TicketPending {
		return TicketInProgress, nil
	}
	return from, nil
}

// TicketActor is derived from verified authentication, never from JSON.
// A key has its own read and idempotency scope even when its creator is a session user.
type TicketActor struct {
	UserID  int64
	Admin   bool
	KeyID   string
	KeyName string
}

type TicketPerson struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
}
type TicketCategoryRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type TicketCategory struct {
	TicketCategoryRef
	Description       string `json:"description"`
	Enabled           bool   `json:"enabled"`
	SortOrder         int    `json:"sort_order"`
	DefaultPriority   string `json:"default_priority"`
	DefaultAssigneeID *int64 `json:"default_assignee_id"`
}
type TicketTemplate struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Body       string `json:"body"`
	CategoryID *int64 `json:"category_id"`
	Enabled    bool   `json:"enabled"`
	SortOrder  int    `json:"sort_order"`
}
type TicketReferenceInput struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}
type TicketReference struct {
	TicketReferenceInput
	Label   string `json:"label"`
	Summary string `json:"summary,omitempty"`
}
type TicketAttachment struct {
	ID       int64  `json:"id"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	MIMEType string `json:"mime_type"`
}
type TicketFile struct {
	Filename string
	Content  []byte
	MIMEType string
	Digest   string
}
type TicketMessage struct {
	ID               int64              `json:"id"`
	Sequence         int64              `json:"sequence"`
	Author           TicketPerson       `json:"author"`
	AuthorRole       string             `json:"author_role"`
	AuthoredByViewer bool               `json:"authored_by_viewer"`
	Body             string             `json:"body"`
	Visibility       string             `json:"visibility"`
	CreatedAt        time.Time          `json:"created_at"`
	EditedAt         *time.Time         `json:"edited_at,omitempty"`
	Attachments      []TicketAttachment `json:"attachments"`
}
type TicketSummary struct {
	ID                int64             `json:"id"`
	Number            string            `json:"number"`
	Subject           string            `json:"subject"`
	Status            string            `json:"status"`
	Priority          string            `json:"priority,omitempty"`
	Category          TicketCategoryRef `json:"category"`
	User              TicketPerson      `json:"user"`
	Assignee          **TicketPerson    `json:"assignee,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
	LastPublicReplyAt *time.Time        `json:"last_public_reply_at,omitempty"`
	Unread            bool              `json:"unread"`
	WaitingSince      *time.Time        `json:"waiting_since,omitempty"`
	Overdue           *bool             `json:"overdue,omitempty"`
	Version           int64             `json:"version"`
}
type TicketEvent struct {
	ID        int64         `json:"id"`
	Type      string        `json:"type"`
	Label     string        `json:"label"`
	CreatedAt time.Time     `json:"created_at"`
	Actor     *TicketPerson `json:"actor,omitempty"`
}
type TicketDetail struct {
	TicketSummary
	Messages         []TicketMessage   `json:"messages"`
	References       []TicketReference `json:"references"`
	LastReadSequence int64             `json:"last_read_sequence"`
	HasOlderMessages bool              `json:"has_older_messages"`
	Events           []TicketEvent     `json:"events,omitempty"`
}
type TicketCreate struct {
	CategoryID int64                  `json:"category_id"`
	Priority   string                 `json:"priority,omitempty"`
	Subject    string                 `json:"subject"`
	Body       string                 `json:"body"`
	UserID     int64                  `json:"user_id,omitempty"`
	References []TicketReferenceInput `json:"references,omitempty"`
	RequestID  string                 `json:"request_id,omitempty"`
	Files      []TicketFile           `json:"-"`
}
type TicketReply struct {
	Body       string       `json:"body"`
	Visibility string       `json:"visibility"`
	Version    int64        `json:"version"`
	Status     string       `json:"status,omitempty"`
	RequestID  string       `json:"request_id,omitempty"`
	Files      []TicketFile `json:"-"`
}
type TicketEdit struct {
	Version   int64  `json:"version"`
	Text      string `json:"text"`
	RequestID string `json:"request_id,omitempty"`
}

type TicketUpdate struct {
	Version        int64  `json:"version"`
	Status         string `json:"status,omitempty"`
	Priority       string `json:"priority,omitempty"`
	AssigneeID     *int64 `json:"assignee_id,omitempty"`
	AssigneeSet    bool   `json:"-"`
	AdminFieldsSet bool   `json:"-"`
	CategoryID     int64  `json:"category_id,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

func (u *TicketUpdate) UnmarshalJSON(data []byte) error {
	type plain TicketUpdate
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*u = TicketUpdate(decoded)
	_, u.AssigneeSet = fields["assignee_id"]
	for k := range fields {
		switch k {
		case "priority", "category_id", "assignee_id":
			u.AdminFieldsSet = true
		case "version", "status", "reason":
		default:
			return ErrTicketInvalid
		}
	}
	return nil
}

type TicketFilters struct {
	Page       int    `form:"page"`
	PageSize   int    `form:"page_size"`
	Search     string `form:"search"`
	Status     string `form:"status"`
	Queue      string `form:"queue"`
	Priority   string `form:"priority"`
	CategoryID int64  `form:"category_id"`
	Unread     *bool  `form:"unread"`
	Overdue    *bool  `form:"overdue"`
	Sort       string `form:"sort"`
}
type TicketCounts struct {
	Pending     int `json:"pending"`
	Unassigned  int `json:"unassigned"`
	Overdue     int `json:"overdue"`
	WaitingUser int `json:"waiting_user"`
	Mine        int `json:"mine"`
	Resolved    int `json:"resolved"`
	Closed      int `json:"closed"`
	All         int `json:"all"`
}
type TicketList struct {
	Items  []TicketSummary `json:"items"`
	Total  int             `json:"total"`
	Counts TicketCounts    `json:"counts"`
}
type TicketStats struct {
	Total                int      `json:"total"`
	FirstResponseSeconds *float64 `json:"first_response_seconds"`
	ResolutionSeconds    *float64 `json:"resolution_seconds"`
	FinalCloseSeconds    *float64 `json:"final_close_seconds"`
	ReopenRate           float64  `json:"reopen_rate"`
}
type TicketConfig struct {
	Enabled                   bool            `json:"enabled"`
	AutoCloseEnabled          bool            `json:"auto_close_enabled"`
	AutoCloseDays             int             `json:"auto_close_days"`
	FirstResponseHours        map[string]int  `json:"first_response_hours"`
	MaxOpenTickets            int             `json:"max_open_tickets"`
	MaxTicketsPerHour         int             `json:"max_tickets_per_hour"`
	MaxAttachmentsPerMessage  int             `json:"max_attachments_per_message"`
	MaxAttachmentMiB          int             `json:"max_attachment_mib"`
	MaxTicketAttachmentMiB    int             `json:"max_ticket_attachment_mib"`
	MaxUserAttachmentMiB      int             `json:"max_user_attachment_mib"`
	TotalAttachmentWarningMiB int             `json:"total_attachment_warning_mib"`
	EmailEvents               map[string]bool `json:"email_events"`
}

func DefaultTicketConfig() TicketConfig {
	return TicketConfig{AutoCloseEnabled: true, AutoCloseDays: 7, FirstResponseHours: map[string]int{"low": 24, "normal": 24, "high": 24, "urgent": 24}, MaxOpenTickets: 5, MaxTicketsPerHour: 3, MaxAttachmentsPerMessage: 5, MaxAttachmentMiB: 5, MaxTicketAttachmentMiB: 30, MaxUserAttachmentMiB: 100, TotalAttachmentWarningMiB: 1024, EmailEvents: map[string]bool{"created": false, "replied": false, "resolved": false, "closed": false, "assigned": false, "overdue": false}}
}
func (c TicketConfig) Validate() error {
	if c.AutoCloseDays < 1 || c.AutoCloseDays > 365 || c.MaxOpenTickets < 1 || c.MaxOpenTickets > 100 || c.MaxTicketsPerHour < 1 || c.MaxTicketsPerHour > 100 || c.MaxAttachmentsPerMessage < 1 || c.MaxAttachmentsPerMessage > 10 || c.MaxAttachmentMiB < 1 || c.MaxAttachmentMiB > 10 || c.MaxTicketAttachmentMiB < c.MaxAttachmentMiB || c.MaxTicketAttachmentMiB > 100 || c.MaxUserAttachmentMiB < c.MaxTicketAttachmentMiB || c.MaxUserAttachmentMiB > 1000 || c.TotalAttachmentWarningMiB < 1 || c.TotalAttachmentWarningMiB > 1000000 {
		return ErrTicketInvalid
	}
	for _, p := range []string{"low", "normal", "high", "urgent"} {
		if c.FirstResponseHours[p] < 1 || c.FirstResponseHours[p] > 720 {
			return ErrTicketInvalid
		}
	}
	if len(c.FirstResponseHours) != 4 {
		return ErrTicketInvalid
	}
	for k := range c.EmailEvents {
		if _, ok := DefaultTicketConfig().EmailEvents[k]; !ok {
			return ErrTicketInvalid
		}
	}
	return nil
}

const (
	TicketRecipientOwner    = "owner"
	TicketRecipientAssignee = "assignee"
)

type TicketNotificationJob struct {
	ID               int64
	TicketID         int64
	EventID          int64
	RecipientID      int64
	RecipientPurpose string
	Type             string
	Attempts         int
	LeaseToken       string
}
