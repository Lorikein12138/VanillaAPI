package service

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamrefusal"
	"github.com/gin-gonic/gin"
)

type refusalDispatchGroupKey struct{}
type refusalCandidatesKey struct{}

type refusalCandidates struct {
	deadlines *upstreamrefusal.Candidates
	groupID   int64
	available bool
}

func withRefusalCandidates(ctx context.Context, groupID *int64) context.Context {
	group := derefGroupID(groupID)
	if existing, initialized := ctx.Value(refusalCandidatesKey{}).(*refusalCandidates); initialized && existing.groupID == group {
		return ctx
	}
	rules := upstreamrefusal.FromContext(ctx)
	if rules == nil || IsChannelDetectionProbe(ctx) {
		return ctx
	}
	user, _ := ctx.Value(ctxkey.UserID).(int64)
	return context.WithValue(ctx, refusalCandidatesKey{}, &refusalCandidates{
		deadlines: rules.Candidates(ctx, user, group), groupID: group,
	})
}

func refusalCandidate(ctx context.Context, accountID int64, groupID *int64) bool {
	candidates, _ := ctx.Value(refusalCandidatesKey{}).(*refusalCandidates)
	if candidates == nil || candidates.deadlines == nil {
		return true
	}
	if candidates.deadlines.Skip(accountID, derefGroupID(groupID)) {
		return false
	}
	candidates.available = true
	return true
}

func refusalCandidateBlocked(ctx context.Context, accountID int64, groupID *int64) bool {
	candidates, _ := ctx.Value(refusalCandidatesKey{}).(*refusalCandidates)
	return candidates != nil && candidates.deadlines.Blocks(accountID, derefGroupID(groupID))
}

func refusalSelectionFailure(ctx context.Context, err error, excluded map[int64]struct{}) error {
	if len(excluded) != 0 || (!errors.Is(err, ErrNoAvailableAccounts) && !errors.Is(err, ErrNoAvailableCompactAccounts)) {
		return err
	}
	candidates, _ := ctx.Value(refusalCandidatesKey{}).(*refusalCandidates)
	if candidates != nil && !candidates.available {
		if limited := candidates.deadlines.Failure(); limited != nil {
			return limited
		}
	}
	return err
}

func CheckBoundRefusalCooldown(ctx context.Context, groupID *int64, accountID int64) *upstreamrefusal.Limited {
	rules := upstreamrefusal.FromContext(ctx)
	user, _ := ctx.Value(ctxkey.UserID).(int64)
	if limited := rules.CheckSite(ctx, user); limited != nil {
		return limited
	}
	candidates := rules.Candidates(ctx, user, derefGroupID(groupID))
	if candidates.Skip(accountID, derefGroupID(groupID)) {
		return candidates.Failure()
	}
	return nil
}

func WithRefusalDispatchGroup(ctx context.Context, groupID *int64) context.Context {
	return context.WithValue(ctx, refusalDispatchGroupKey{}, derefGroupID(groupID))
}

func refusalDispatchGroup(ctx context.Context, c *gin.Context) int64 {
	if group, ok := ctx.Value(refusalDispatchGroupKey{}).(int64); ok {
		return group
	}
	return getOpenAIGroupIDFromContext(c)
}

type upstreamRefusalBody struct {
	io.ReadCloser
	observer *upstreamrefusal.Observer
}

func observeUpstreamRefusal(ctx context.Context, c *gin.Context, response *http.Response, sent *http.Request, account *Account) {
	rules := upstreamrefusal.FromContext(ctx)
	if rules == nil || IsChannelDetectionProbe(ctx) || account == nil || response == nil || response.Body == nil {
		return
	}
	user, _ := ctx.Value(ctxkey.UserID).(int64)
	observer := rules.Observe(ctx, response, sent, user, account.ID, refusalDispatchGroup(ctx, c))
	if observer != nil {
		response.Body = &upstreamRefusalBody{ReadCloser: response.Body, observer: observer}
	}
}

func upstreamRefusalObserver(resp *http.Response) *upstreamrefusal.Observer {
	if body, ok := resp.Body.(*upstreamRefusalBody); ok {
		return body.observer
	}
	return nil
}

func upstreamRefusalSplit(cfg *config.Config, maxLineSize int, response *http.Response) bufio.SplitFunc {
	bounded := newBoundedSSESplit(cfg, maxLineSize, nil)
	observer := upstreamRefusalObserver(response)
	if observer == nil {
		return bounded
	}
	maxBytes := newSSEEventLimits(cfg, maxLineSize).maxBytes
	return func(data []byte, atEOF bool) (int, []byte, error) {
		advance, line, err := bounded(data, atEOF)
		end := atEOF && advance == len(data)
		if err == nil && (line != nil || end) {
			observer.SSELine(line, end, maxBytes)
		}
		return advance, line, err
	}
}

var errUpstreamRefusalInterrupted = errors.New("upstream stream ended after a refusal")

func upstreamRefusalTerminalError(resp *http.Response, err error) error {
	if err != nil && upstreamRefusalObserver(resp).Seen() {
		return errUpstreamRefusalInterrupted
	}
	return err
}
