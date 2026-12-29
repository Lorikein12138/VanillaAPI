package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/google/uuid"
)

type workbenchDirectory interface {
	WorkbenchDirectory(context.Context, *APIKeyService, *CompositeRouteResolver, int64, int64, time.Time) ([]WorkbenchOption, error)
}

// WorkbenchService owns user intent and private files. It never calls an
// upstream model, creates a real API credential or adjusts money itself.
type WorkbenchService struct {
	repo      WorkbenchRepository
	keys      *APIKeyService
	directory workbenchDirectory
	composite *CompositeRouteResolver
	settings  *SettingService
	secret    []byte
	media     *http.Client
	wake      chan struct{}
	start     sync.Once
	mu        sync.Mutex
	stop      context.CancelFunc
	stopped   chan struct{}
}

func NewWorkbenchService(repo WorkbenchRepository, keys *APIKeyService, plaza *ModelPlazaService, composite *CompositeRouteResolver, settings *SettingService, cfg *config.Config) *WorkbenchService {
	s := &WorkbenchService{repo: repo, keys: keys, directory: plaza, composite: composite, settings: settings,
		media: newWorkbenchMediaClient(), wake: make(chan struct{}, 2), stopped: make(chan struct{})}
	if cfg != nil {
		s.secret = []byte(cfg.JWT.Secret)
	}
	return s
}

func (s *WorkbenchService) RequireEnabled(ctx context.Context) error {
	enabled, err := s.settings.WorkbenchEnabled(ctx)
	if err != nil {
		return ErrWorkbenchUnavailable
	}
	if !enabled {
		return ErrWorkbenchDisabled
	}
	return nil
}

func (s *WorkbenchService) owner(ctx context.Context, uid int64) (*User, error) {
	if uid <= 0 {
		return nil, ErrWorkbenchOption
	}
	u, err := s.keys.userRepo.GetByID(ctx, uid)
	if err != nil {
		return nil, ErrWorkbenchUnavailable
	}
	if u == nil || u.ID != uid || !u.IsActive() {
		return nil, ErrWorkbenchOption
	}
	return u, nil
}

func (s *WorkbenchService) Catalog(ctx context.Context, uid int64) (WorkbenchCatalog, error) {
	if err := s.RequireEnabled(ctx); err != nil {
		return WorkbenchCatalog{}, err
	}
	user, err := s.owner(ctx, uid)
	if err != nil {
		return WorkbenchCatalog{}, err
	}
	opts, err := s.directory.WorkbenchDirectory(ctx, s.keys, s.composite, uid, 0, time.Now())
	if err != nil {
		return WorkbenchCatalog{}, ErrWorkbenchUnavailable
	}
	storage, err := s.repo.Storage(ctx, uid)
	if err != nil {
		return WorkbenchCatalog{}, ErrWorkbenchUnavailable
	}
	catalog := WorkbenchCatalog{Balance: user.Balance, Options: opts, Storage: storage}
	seen := make(map[int64]bool)
	var refs []DisplayPlatformIconRef
	for _, option := range opts {
		if key := DisplayPlatformIconKey(option.DisplayCategory); key != "" && !seen[option.GroupID] {
			seen[option.GroupID] = true
			refs = append(refs, DisplayPlatformIconRef{
				GroupID: option.GroupID, DisplayCategory: option.DisplayCategory,
				IsExclusive: option.group.IsExclusive, PlatformKey: key,
			})
		}
	}
	if len(refs) > 0 {
		icons, err := s.keys.groupRepo.ListDisplayPlatformIcons(ctx, refs)
		if err != nil {
			slog.Warn("workbench_display_platform_icons_failed", "error", err)
		} else {
			catalog.DisplayPlatformIcons = icons
		}
	}
	return catalog, nil
}

type workbenchOffer struct {
	user   *User
	option WorkbenchOption
	input  WorkbenchCreate
	quote  WorkbenchQuote
}

func (s *WorkbenchService) offer(ctx context.Context, uid int64, raw WorkbenchCreate, quoteID string, execution *WorkbenchExecution) (workbenchOffer, error) {
	admitted := execution != nil
	var offer workbenchOffer
	if err := s.RequireEnabled(ctx); err != nil {
		return offer, err
	}
	gid := workbenchOptionGroupID(raw.OptionID)
	if gid <= 0 {
		return offer, ErrWorkbenchInvalid
	}
	user, err := s.owner(ctx, uid)
	if err != nil {
		return offer, err
	}
	now := time.Now()
	options, err := s.directory.WorkbenchDirectory(ctx, s.keys, s.composite, uid, gid, now)
	if err != nil {
		return offer, ErrWorkbenchUnavailable
	}
	for _, o := range options {
		if o.ID != raw.OptionID || o.GroupID != gid || !workbenchGroupEligible(o.group) || !user.CanBindGroup(gid, o.group.IsExclusive) {
			continue
		}
		in, err := o.normalize(raw)
		if err != nil {
			return offer, err
		}
		// Queued jobs already contain all fields admitted under their original
		// schema. Do not add newly introduced defaults to a signed request.
		if admitted {
			for key := range in.Parameters {
				if _, supplied := raw.Parameters[key]; !supplied {
					delete(in.Parameters, key)
				}
			}
		}
		contextInfo, err := s.prepareConversation(ctx, uid, &o, &in, execution)
		if err != nil {
			return offer, err
		}
		if o.claudePrefix {
			enabled, prompt, blocks := s.settings.GetClaudeOAuthSystemPromptInjectionSettings(ctx)
			o.bindClaudeEnvelope(in, enabled, prompt, blocks)
		}
		if len(o.antigravityModels) > 0 {
			o.bindAntigravityEnvelope(s.settings.GetIdentityPatchPrompt(ctx))
		}
		if o.Kind == "text" && in.number("context_window") > 0 {
			if err := contextInfo.fit(&in, o.prefixBytes); err != nil {
				return offer, err
			}
		}
		// The deadline applies when the user confirms. A queued job still
		// needs the original signed terms to match the live catalog.
		if admitted && !o.matchesSignedQuote(s.secret, uid, in, quoteID) ||
			!admitted && quoteID != "" && !o.verifyQuote(s.secret, uid, in, quoteID, now) {
			return offer, ErrWorkbenchPrice
		}
		// Admitted jobs use their own input snapshot, even after automatic rotation.
		if !admitted && len(in.Assets) > 0 {
			if err := s.repo.CheckAssets(ctx, uid, in.Assets); err != nil {
				return offer, err
			}
		}
		quote, err := o.quote(s.secret, uid, user.Balance, in, now)
		if err != nil {
			return offer, err
		}
		quote.ContextTurns = contextInfo.turns
		quote.ContextCompressed = contextInfo.compressed
		quote.ContextTruncated = contextInfo.truncated
		quote.RetiringConversation = contextInfo.retiring
		return workbenchOffer{user: user, option: o, input: in, quote: quote}, nil
	}
	return offer, ErrWorkbenchOption
}

func (s *WorkbenchService) Quote(ctx context.Context, uid int64, raw WorkbenchCreate) (WorkbenchQuote, error) {
	offer, err := s.offer(ctx, uid, raw, "", nil)
	return offer.quote, err
}

func WorkbenchValidID(raw string) bool {
	id, err := uuid.Parse(raw)
	return err == nil && id != uuid.Nil && id.String() == raw
}

func (s *WorkbenchService) Submission(ctx context.Context, uid int64, key string) (*WorkbenchJob, error) {
	if !WorkbenchValidID(key) {
		return nil, ErrWorkbenchInvalid
	}
	return s.repo.Submission(ctx, uid, key)
}

func (s *WorkbenchService) Submit(ctx context.Context, uid int64, key, quoteID string, raw WorkbenchCreate) (WorkbenchJob, error) {
	var empty WorkbenchJob
	if !WorkbenchValidID(key) || quoteID == "" || len(quoteID) > 128 {
		return empty, ErrWorkbenchInvalid
	}
	hash := workbenchFingerprint(raw)
	previous, err := s.repo.FindSubmission(ctx, uid, key, hash)
	if err != nil {
		return empty, err
	}
	if previous != nil {
		return *previous, nil
	}
	offer, err := s.offer(ctx, uid, raw, quoteID, nil)
	if err != nil {
		return empty, err
	}
	if !offer.quote.Affordable {
		return empty, ErrWorkbenchBalance
	}
	o := offer.option
	// History is authenticated by the quote and reconstructed by the worker.
	// Never persist a second copy alongside the new turn.
	offer.input.Messages = nil
	e := WorkbenchExecution{RetiringConversationID: o.retiringConversationID, UserID: uid, IdempotencyKey: key, Fingerprint: hash, QuoteID: quoteID, Protocol: o.protocol,
		ReservationCost: math.Max(offer.quote.EstimatedCost, offer.quote.ReservationCost),
		WorkbenchJob: WorkbenchJob{ID: uuid.NewString(), Kind: o.Kind, GroupID: o.GroupID, GroupName: o.GroupName, Model: o.Model,
			Operation: o.Operation, Input: offer.input, EstimatedCost: offer.quote.EstimatedCost}}
	job, err := s.repo.Enqueue(ctx, e)
	if err == nil {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return job, err
}

func (s *WorkbenchService) SaveDraft(ctx context.Context, uid int64, d WorkbenchDraft) (WorkbenchDraft, error) {
	if err := s.RequireEnabled(ctx); err != nil {
		return WorkbenchDraft{}, err
	}
	b := bytes.TrimSpace(d.Data)
	if !WorkbenchValidDraftKind(d.Kind) || d.Revision < 0 || len(b) < 2 || len(d.Data) > WorkbenchDraftLimit || b[0] != '{' || !json.Valid(b) {
		return WorkbenchDraft{}, ErrWorkbenchInvalid
	}
	if d.Kind == "text" {
		var data map[string]json.RawMessage
		if json.Unmarshal(d.Data, &data) != nil || data["messages"] != nil || data["conversation_id"] != nil || data["conversation_revision"] != nil {
			return WorkbenchDraft{}, ErrWorkbenchInvalid
		}
	}
	return s.repo.SaveDraft(ctx, uid, d)
}

func (s *WorkbenchService) Upload(ctx context.Context, uid int64, name string, content []byte) (WorkbenchAsset, error) {
	if err := s.RequireEnabled(ctx); err != nil {
		return WorkbenchAsset{}, err
	}
	file, err := newWorkbenchFile(name, content, true)
	if err != nil {
		return WorkbenchAsset{}, err
	}
	return s.repo.SaveAsset(ctx, uid, file)
}

func (s *WorkbenchService) HasContent(ctx context.Context, uid int64) (bool, error) {
	return s.repo.HasContent(ctx, uid)
}
func (s *WorkbenchService) Drafts(ctx context.Context, uid int64) ([]WorkbenchDraft, error) {
	return s.repo.Drafts(ctx, uid)
}
func (s *WorkbenchService) DeleteDraft(ctx context.Context, uid int64, kind string) error {
	if !WorkbenchValidDraftKind(kind) {
		return ErrWorkbenchInvalid
	}
	return s.repo.DeleteDraft(ctx, uid, kind)
}
func (s *WorkbenchService) Assets(ctx context.Context, uid int64, f WorkbenchFilter) ([]WorkbenchAsset, int, WorkbenchStorage, error) {
	rows, total, err := s.repo.Assets(ctx, uid, f)
	if err != nil {
		return nil, 0, WorkbenchStorage{}, err
	}
	storage, err := s.repo.Storage(ctx, uid)
	return rows, total, storage, err
}
func (s *WorkbenchService) File(ctx context.Context, uid int64, id string) (WorkbenchFile, error) {
	return s.repo.File(ctx, uid, id)
}
func (s *WorkbenchService) DeleteAsset(ctx context.Context, uid int64, id string) error {
	return s.repo.DeleteAsset(ctx, uid, id)
}
func (s *WorkbenchService) Jobs(ctx context.Context, uid int64, f WorkbenchFilter) ([]WorkbenchJob, int, WorkbenchStorage, error) {
	rows, total, err := s.repo.Jobs(ctx, uid, f)
	if err != nil {
		return nil, 0, WorkbenchStorage{}, err
	}
	storage, err := s.repo.Storage(ctx, uid)
	return rows, total, storage, err
}
func (s *WorkbenchService) Job(ctx context.Context, uid int64, id string) (WorkbenchJob, error) {
	return s.repo.Job(ctx, uid, id)
}
func (s *WorkbenchService) Recover(ctx context.Context, uid int64, id string) (WorkbenchJob, error) {
	job, err := s.repo.Recover(ctx, uid, id)
	if err == nil {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return job, err
}

func (s *WorkbenchService) Cancel(ctx context.Context, uid int64, id string) (WorkbenchJob, error) {
	return s.repo.Cancel(ctx, uid, id)
}
func (s *WorkbenchService) Favorite(ctx context.Context, uid int64, id string, on bool) (WorkbenchJob, error) {
	return s.repo.Favorite(ctx, uid, id, on)
}
func (s *WorkbenchService) DeleteJob(ctx context.Context, uid int64, id string) error {
	return s.repo.DeleteJob(ctx, uid, id)
}

// Keep database errors and media URLs out of public responses.
func WorkbenchPublicError(err error) error {
	if err == nil {
		return nil
	}
	for _, allowed := range []error{ErrWorkbenchDisabled, ErrWorkbenchOption, ErrWorkbenchInvalid, ErrWorkbenchPrice, ErrWorkbenchConversationChanged, ErrWorkbenchConversationTurn,
		ErrWorkbenchBalance, ErrWorkbenchConflict, ErrWorkbenchBusy, ErrWorkbenchMissing, ErrWorkbenchStorage, ErrWorkbenchInUse, ErrWorkbenchDraftConflict} {
		if errors.Is(err, allowed) {
			return allowed
		}
	}
	return ErrWorkbenchUnavailable
}
