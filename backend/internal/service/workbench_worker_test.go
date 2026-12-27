//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type wbTestRepo struct {
	WorkbenchRepository
	job     *WorkbenchExecution
	outcome WorkbenchOutcome
	posts   int
}

func (r *wbTestRepo) Conversations(context.Context, int64) ([]WorkbenchConversation, error) {
	return []WorkbenchConversation{}, nil
}
func (r *wbTestRepo) FindSubmission(_ context.Context, uid int64, key, fp string) (*WorkbenchJob, error) {
	if r.job == nil || uid != r.job.UserID || key != r.job.IdempotencyKey {
		return nil, nil
	}
	if fp != r.job.Fingerprint {
		return nil, ErrWorkbenchConflict
	}
	return &r.job.WorkbenchJob, nil
}
func (r *wbTestRepo) Enqueue(_ context.Context, e WorkbenchExecution) (WorkbenchJob, error) {
	e.APIKeyID = 27
	e.Status = "queued"
	r.job = &e
	return e.WorkbenchJob, nil
}
func (r *wbTestRepo) InputFile(context.Context, *WorkbenchExecution, string) (WorkbenchFile, error) {
	return WorkbenchFile{}, ErrWorkbenchMissing
}
func (r *wbTestRepo) Permit(context.Context, *WorkbenchExecution) error {
	if r.posts > 0 {
		return errors.New("repeat")
	}
	r.posts++
	return nil
}
func (r *wbTestRepo) Progress(context.Context, *WorkbenchExecution, int) error { return nil }
func (r *wbTestRepo) Finish(_ context.Context, _ *WorkbenchExecution, out WorkbenchOutcome) error {
	r.outcome = out
	return nil
}

type wbUserSource struct {
	UserRepository
	user *User
}

func (s *wbUserSource) GetByID(context.Context, int64) (*User, error) { return s.user, nil }

type wbGroupSource struct {
	GroupRepository
	group *Group
}

func (s *wbGroupSource) GetByID(context.Context, int64) (*Group, error) { return s.group, nil }

type wbCatalogSource struct{ items []WorkbenchOption }

func (s *wbCatalogSource) WorkbenchDirectory(_ context.Context, _ *APIKeyService, _ *CompositeRouteResolver, _ int64, _ int64, _ time.Time) ([]WorkbenchOption, error) {
	return s.items, nil
}

func wbTestService() (*WorkbenchService, *wbTestRepo, *wbCatalogSource, *settingPublicRepoStub) {
	settings := &settingPublicRepoStub{values: map[string]string{SettingKeyCreationWorkbenchEnabled: "true"}}
	cfg := &config.Config{}
	cfg.JWT.Secret = "private-fixture"
	owner := &User{ID: 17, Balance: 10, Status: StatusActive}
	option := wbOption("responses", "text", &ChannelModelPricing{BillingMode: BillingModePerRequest, PerRequestPrice: wbPrice(.25)})
	option.GroupID = option.group.ID
	option.ID = workbenchOptionID(option.GroupID, PlatformOpenAI, option.Model, option.Operation, option.protocol)
	repo := &wbTestRepo{}
	keys := &APIKeyService{userRepo: &wbUserSource{user: owner}, groupRepo: &wbGroupSource{group: option.group}}
	s := NewWorkbenchService(repo, keys, nil, nil, NewSettingService(settings, cfg), cfg)
	source := &wbCatalogSource{items: []WorkbenchOption{option}}
	s.directory = source
	return s, repo, source, settings
}

func TestWorkbenchWorkerRechecksBeforeDispatch(t *testing.T) {
	for _, scenario := range []string{"success", "delayed", "disabled", "revoked", "price_changed", "invalid_quote", "interrupted", "no_receipt"} {
		t.Run(scenario, func(t *testing.T) {
			s, repo, catalog, settings := wbTestService()
			ctx := context.Background()
			uid := int64(17)
			input := WorkbenchCreate{OptionID: catalog.items[0].ID, Prompt: "hello"}
			q, err := s.Quote(ctx, uid, input)
			require.NoError(t, err)
			key := uuid.NewString()
			job, err := s.Submit(ctx, uid, key, q.QuoteID, input)
			require.NoError(t, err)
			replay, err := s.Submit(ctx, uid, key, "expired", input)
			require.NoError(t, err)
			require.Equal(t, job.ID, replay.ID)
			input.Prompt = "another"
			_, err = s.Submit(ctx, uid, key, q.QuoteID, input)
			require.ErrorIs(t, err, ErrWorkbenchConflict)
			switch scenario {
			case "delayed":
				repo.job.CreatedAt = time.Now().Add(-3 * time.Minute)
				expired, signErr := catalog.items[0].signQuote(s.secret, uid, repo.job.Input, repo.job.CreatedAt.Add(workbenchQuoteLifetime).Unix())
				require.NoError(t, signErr)
				_, err = s.Submit(ctx, uid, uuid.NewString(), expired, repo.job.Input)
				require.ErrorIs(t, err, ErrWorkbenchPrice)
				repo.job.QuoteID = expired
			case "disabled":
				settings.values[SettingKeyCreationWorkbenchEnabled] = "false"
			case "revoked":
				catalog.items = nil
			case "price_changed":
				catalog.items[0].pricing.PerRequestPrice = wbPrice(.98)
			case "invalid_quote":
				repo.job.QuoteID = "fake"
			}
			calls := 0
			gateway := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				require.Equal(t, "/v1/responses", r.URL.Path)
				identity, err := s.keys.GetByKey(r.Context(), workbenchCredential)
				require.NoError(t, err)
				require.Equal(t, job.ID, identity.WorkbenchJobID)
				require.Equal(t, uid, identity.UserID)
				if scenario == "interrupted" {
					panic("transport interrupted")
				}
				if scenario != "no_receipt" {
					require.True(t, CaptureWorkbenchUsage(r.Context(), func(billingCtx context.Context) {
						d := workbenchDeliveryFrom(billingCtx, job.ID)
						require.NotNil(t, d)
						repo.outcome = d.Outcome
						d.confirmed = true
					}, nil))
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.completed\"}\n\n")
			})
			repo.job.Status = "running"
			s.runJob(ctx, gateway, repo.job)
			switch scenario {
			case "success", "delayed":
				require.Equal(t, "succeeded", repo.outcome.Status)
				require.Equal(t, "hello", repo.outcome.Text)
				require.Equal(t, 1, calls)
			case "interrupted", "no_receipt":
				require.Empty(t, repo.outcome.Text)
				require.Equal(t, "unknown", repo.outcome.Status)
				require.Equal(t, 1, calls)
			default:
				require.Equal(t, 0, calls)
				require.True(t, repo.outcome.NoCharge)
				require.Equal(t, "failed", repo.outcome.Status)
			}
			require.Equal(t, calls, repo.posts)
		})
	}
}

func TestWorkbenchUnavailableGroupKeepsOnlyTheOriginalTask(t *testing.T) {
	s, _, catalog, _ := wbTestService()
	e := &WorkbenchExecution{UserID: 17, APIKeyID: 1, Protocol: "compatible_video", UpstreamID: "original-task", WorkbenchJob: WorkbenchJob{ID: uuid.NewString(), Kind: "video", GroupID: catalog.items[0].GroupID, Status: "processing"}}
	g := catalog.items[0].group
	g.Status = "inactive"
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("never fall back or submit a new request") })
	out := s.execute(context.Background(), h, e)
	require.Equal(t, "processing", out.Status)
	require.Equal(t, "WORKBENCH_GROUP_UNAVAILABLE", out.ErrorCode)
	require.Equal(t, e.UpstreamID, out.UpstreamID)
	g.Status = StatusActive
	g.SubscriptionType = SubscriptionTypeSubscription
	out = s.execute(context.Background(), h, e)
	require.Equal(t, "WORKBENCH_GROUP_UNAVAILABLE", out.ErrorCode)
	e.PollCount = 360
	out = s.execute(context.Background(), h, e)
	require.Equal(t, "unknown", out.Status)
	require.Equal(t, "WORKBENCH_GROUP_UNAVAILABLE", out.ErrorCode)
}

func TestWorkbenchPollingSurvivesDisabledSwitchWithoutPosting(t *testing.T) {
	s, repo, catalog, settings := wbTestService()
	settings.values[SettingKeyCreationWorkbenchEnabled] = "false"
	catalog.items[0].group.IsExclusive = true
	e := &WorkbenchExecution{UserID: 17, APIKeyID: 1, Protocol: "compatible_video", UpstreamID: "task", WorkbenchJob: WorkbenchJob{ID: uuid.NewString(), Kind: "video", GroupID: catalog.items[0].GroupID, Status: "processing"}}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "GET", r.Method)
		require.Equal(t, "/v1/tasks/task", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"task_no":"task","status":"running"}`)
	})
	s.runJob(context.Background(), h, e)
	require.Equal(t, "processing", repo.outcome.Status)
	require.Equal(t, 0, repo.posts)
	_, err := s.Quote(context.Background(), 17, WorkbenchCreate{})
	require.ErrorIs(t, err, ErrWorkbenchDisabled)
}
