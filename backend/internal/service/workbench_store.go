package service

import (
	"context"
	"time"
)

// WorkbenchExecution is private worker state. Handlers only ever serialize
// WorkbenchJob; upstream locators, billing IDs and leases stay in the worker.
type WorkbenchExecution struct {
	WorkbenchJob
	ReservationCost        float64
	UserID                 int64
	APIKeyID               int64
	IdempotencyKey         string
	Fingerprint            string
	QuoteID                string
	Protocol               string
	UpstreamID             string
	LeaseID                string
	PollCount              int
	TransferAttempts       int
	RecoveryCount          int
	SelectionModel         string
	RetiringConversationID string
}

type WorkbenchFilter struct {
	Page, PageSize int
	Kind           string
	Favorite       bool
	History        bool
}

type WorkbenchOutcome struct {
	saved         bool
	Status        string
	Text          string
	Files         []WorkbenchFile
	ErrorCode     string
	UpstreamID    string
	RetryAfter    time.Duration
	NoCharge      bool
	TransferRetry bool
}

type WorkbenchRepository interface {
	Conversations(context.Context, int64) ([]WorkbenchConversation, error)
	Conversation(context.Context, int64, string, int64, int) (WorkbenchConversationPage, error)
	UpdateConversation(context.Context, int64, string, WorkbenchConversationChange) (WorkbenchConversation, error)
	DeleteConversation(context.Context, int64, string) error
	HasContent(context.Context, int64) (bool, error)
	CheckAssets(context.Context, int64, []WorkbenchReference) error
	Storage(context.Context, int64) (WorkbenchStorage, error)
	Drafts(context.Context, int64) ([]WorkbenchDraft, error)
	SaveDraft(context.Context, int64, WorkbenchDraft) (WorkbenchDraft, error)
	DeleteDraft(context.Context, int64, string) error
	SaveAsset(context.Context, int64, WorkbenchFile) (WorkbenchAsset, error)
	Assets(context.Context, int64, WorkbenchFilter) ([]WorkbenchAsset, int, error)
	InputFile(context.Context, *WorkbenchExecution, string) (WorkbenchFile, error)
	File(context.Context, int64, string) (WorkbenchFile, error)
	DeleteAsset(context.Context, int64, string) error
	Submission(context.Context, int64, string) (*WorkbenchJob, error)
	FindSubmission(context.Context, int64, string, string) (*WorkbenchJob, error)
	Enqueue(context.Context, WorkbenchExecution) (WorkbenchJob, error)
	Jobs(context.Context, int64, WorkbenchFilter) ([]WorkbenchJob, int, error)
	Job(context.Context, int64, string) (WorkbenchJob, error)
	Favorite(context.Context, int64, string, bool) (WorkbenchJob, error)
	DeleteJob(context.Context, int64, string) error
	Recover(context.Context, int64, string) (WorkbenchJob, error)
	Cancel(context.Context, int64, string) (WorkbenchJob, error)
	Claim(context.Context) (*WorkbenchExecution, error)
	Permit(context.Context, *WorkbenchExecution) error
	Progress(context.Context, *WorkbenchExecution, int) error
	Finish(context.Context, *WorkbenchExecution, WorkbenchOutcome) error
	Sweep(context.Context) error
}
