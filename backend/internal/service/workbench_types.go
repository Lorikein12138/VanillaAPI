package service

import (
	"encoding/json"
	"time"
)

// The catalog contains public choices only. A client can never select an
// upstream account, protocol, URL, credential, rate or billing identity.
type WorkbenchCatalog struct {
	Balance              float64           `json:"balance"`
	Options              []WorkbenchOption `json:"options"`
	Storage              WorkbenchStorage  `json:"storage"`
	DisplayPlatformIcons map[string]string `json:"display_platform_icons,omitempty"`
}

// Durations in the UI are whole seconds. Both ends are inclusive.
type WorkbenchVideoSpec struct {
	Resolution string  `json:"resolution"`
	MinSeconds int     `json:"min_seconds"`
	MaxSeconds int     `json:"max_seconds"`
	Unit       string  `json:"unit"`
	UnitPrice  float64 `json:"unit_price"`
}

type WorkbenchOption struct {
	ImageUnitPrices         map[string]float64   `json:"image_unit_prices,omitempty"`
	VideoSpecs              []WorkbenchVideoSpec `json:"video_specs,omitempty"`
	InputUnitPrice          *float64             `json:"input_unit_price,omitempty"`
	OutputUnitPrice         *float64             `json:"output_unit_price,omitempty"`
	ReferenceVideoUnitPrice *float64             `json:"reference_video_unit_price,omitempty"`
	ID                      string               `json:"id"`
	Kind                    string               `json:"kind"`
	GroupID                 int64                `json:"group_id"`
	GroupName               string               `json:"group_name"`
	GroupPlatform           string               `json:"group_platform"`
	DisplayCategory         string               `json:"display_category,omitempty"`
	GroupModelPlatforms     []string             `json:"group_model_platforms,omitempty"`
	Model                   string               `json:"model"`
	Platform                string               `json:"platform"`
	Operation               string               `json:"operation"`
	UnitPrice               *float64             `json:"unit_price,omitempty"`
	Unit                    string               `json:"unit,omitempty"`
	Fields                  []WorkbenchField     `json:"fields"`
	Inputs                  []WorkbenchInput     `json:"inputs"`

	retiringConversationID string
	protocol               string
	pricing                *ChannelModelPricing
	multiplier             float64
	group                  *Group
	billingModel           string
	claudePrefix           bool
	antigravityModels      []string
	prefixBytes            int
}

type WorkbenchField struct {
	CustomTiers []string `json:"custom_tiers,omitempty"`
	Key         string   `json:"key"`
	Type        string   `json:"type"`
	Options     []string `json:"options,omitempty"`
	Min         float64  `json:"min"`
	Max         float64  `json:"max"`
	Step        float64  `json:"step,omitempty"`
	Default     any      `json:"default"`
}

type WorkbenchInput struct {
	Role     string `json:"role"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
	MaxCount int    `json:"max_count"`
}

type WorkbenchReference struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

type WorkbenchMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type WorkbenchCreate struct {
	ConversationID       string               `json:"conversation_id,omitempty"`
	ConversationRevision int64                `json:"conversation_revision,omitempty"`
	OptionID             string               `json:"option_id"`
	Prompt               string               `json:"prompt"`
	Parameters           map[string]any       `json:"parameters"`
	Assets               []WorkbenchReference `json:"assets"`
	Messages             []WorkbenchMessage   `json:"messages,omitempty"`
}

type WorkbenchQuote struct {
	ContextCompressed    bool                   `json:"context_compressed,omitempty"`
	ContextTurns         int                    `json:"context_turns"`
	ContextTruncated     bool                   `json:"context_truncated"`
	RetiringConversation *WorkbenchConversation `json:"retiring_conversation,omitempty"`
	ReservationCost      float64                `json:"reservation_cost,omitempty"`
	QuoteID              string                 `json:"quote_id"`
	EstimatedCost        float64                `json:"estimated_cost"`
	Balance              float64                `json:"balance"`
	ExpiresAt            time.Time              `json:"expires_at"`
	Affordable           bool                   `json:"affordable"`
}

type WorkbenchStorage struct {
	MaxConversations          int      `json:"max_conversations"`
	ConversationRetentionDays int      `json:"conversation_retention_days"`
	RetainedConversationIDs   []string `json:"-"`
	MaxGenerations            int      `json:"max_generations"`
	UploadRetentionDays       int      `json:"upload_retention_days"`
	RetainedGenerationIDs     []string `json:"-"`
	UsedBytes                 int64    `json:"used_bytes"`
	LimitBytes                int64    `json:"limit_bytes"`
	RetentionDays             int      `json:"retention_days"`
}

type WorkbenchAsset struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	MIME      string    `json:"mime"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type WorkbenchFile struct {
	WorkbenchAsset
	Content []byte `json:"-"`
}

type WorkbenchDraft struct {
	Kind      string          `json:"kind"`
	Revision  int64           `json:"revision"`
	Data      json.RawMessage `json:"data"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type WorkbenchJob struct {
	ConversationID   string           `json:"conversation_id,omitempty"`
	ConversationTurn int64            `json:"conversation_turn,omitempty"`
	ID               string           `json:"id"`
	Kind             string           `json:"kind"`
	GroupID          int64            `json:"group_id"`
	GroupName        string           `json:"group_name"`
	Model            string           `json:"model"`
	Operation        string           `json:"operation"`
	Input            WorkbenchCreate  `json:"input"`
	Status           string           `json:"status"`
	Text             string           `json:"text,omitempty"`
	ProgressChars    int              `json:"progress_chars,omitempty"`
	Assets           []WorkbenchAsset `json:"assets"`
	Favorite         bool             `json:"favorite"`
	EstimatedCost    float64          `json:"estimated_cost"`
	ActualCost       *float64         `json:"actual_cost,omitempty"`
	CanRecover       bool             `json:"can_recover,omitempty"`
	UsageID          *int64           `json:"usage_id,omitempty"`
	BillingStatus    string           `json:"billing_status"`
	ErrorCode        string           `json:"error_code,omitempty"`
	CreatedAt        time.Time        `json:"created_at"`
	ExpiresAt        time.Time        `json:"expires_at"`
}

const (
	WorkbenchKeyName                   = "工作台"
	WorkbenchRetentionDays             = 7
	WorkbenchMaxGenerations            = 10
	WorkbenchMaxConversations          = 10
	WorkbenchConversationRetentionDays = 7
	WorkbenchUploadRetentionDays       = 30
	WorkbenchQuotaBytes                = 1 << 30
	WorkbenchImageLimit                = 10 << 20
	WorkbenchFileLimit                 = 50 << 20
	WorkbenchDraftLimit                = 256 << 10
)
