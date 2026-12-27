package service

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func (s *WorkbenchService) Start(gateway http.Handler) {
	if s == nil || gateway == nil || s.repo == nil {
		return
	}
	s.start.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		s.mu.Lock()
		s.stop = cancel
		s.mu.Unlock()
		go func() {
			defer close(s.stopped)
			defer s.media.CloseIdleConnections()
			var workers sync.WaitGroup
			for i := 0; i < 2; i++ {
				workers.Add(1)
				go func() { defer workers.Done(); s.consume(ctx, gateway) }()
			}
			sweep := time.NewTicker(time.Minute)
			defer sweep.Stop()
			for {
				tickCtx, finish := context.WithTimeout(ctx, 20*time.Second)
				err := s.repo.Sweep(tickCtx)
				finish()
				if err != nil && ctx.Err() == nil {
					slog.Warn("workbench maintenance deferred")
				}
				select {
				case <-ctx.Done():
					workers.Wait()
					return
				case <-sweep.C:
				}
			}
		}()
	})
}

func (s *WorkbenchService) Stop(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	cancel := s.stop
	s.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	select {
	case <-s.stopped:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *WorkbenchService) consume(ctx context.Context, gateway http.Handler) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		claimCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		e, err := s.repo.Claim(claimCtx)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("workbench queue read deferred")
		}
		if err == nil && e != nil {
			s.runJob(ctx, gateway, e)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-ticker.C:
		}
	}
}

func (s *WorkbenchService) runJob(parent context.Context, gateway http.Handler, e *WorkbenchExecution) {
	// Shorter than the database lease. Interrupted generation requests are not
	// replayable, but task status reads are safe to retry even after a restart.
	timeout := 10 * time.Minute
	if e.Status == "processing" {
		timeout = 3 * time.Minute
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var out WorkbenchOutcome
	defer func() {
		if recover() != nil {
			out = wbUnknown()
			if e.Status == "processing" {
				out = workbenchPoll(e, e.UpstreamID)
			}
			slog.Warn("workbench gateway interrupted", "job", e.ID)
		}
		if out.saved {
			return
		}
		// A disconnected client or graceful shutdown cannot erase an accepted
		// result. Preserve it under the original lease in a separate transaction.
		saveCtx, stop := context.WithTimeout(context.WithoutCancel(parent), 15*time.Second)
		defer stop()
		for attempt := 0; ; attempt++ {
			err := s.repo.Finish(saveCtx, e, out)
			if err == nil {
				break
			}
			// Retry only the lease-bound database transaction, never the
			// gateway POST. A lost response after COMMIT is safe.
			if attempt >= 2 || errors.Is(err, ErrWorkbenchMissing) || errors.Is(err, ErrWorkbenchInvalid) || saveCtx.Err() != nil {
				slog.Warn("workbench result persistence deferred", "job", e.ID)
				break
			}
			select {
			case <-saveCtx.Done():
				return
			case <-time.After(time.Duration(attempt+1) * 200 * time.Millisecond):
			}
		}
	}()
	out = s.execute(ctx, gateway, e)
}

func preflightWorkbenchError(err error) WorkbenchOutcome {
	return wbFailed(infraerrors.Reason(WorkbenchPublicError(err)), true)
}

func (s *WorkbenchService) execute(ctx context.Context, gateway http.Handler, e *WorkbenchExecution) WorkbenchOutcome {
	polling := e.Status == "processing"
	var user *User
	var group *Group
	var files []WorkbenchFile
	if polling {
		var err error
		user, err = s.owner(ctx, e.UserID)
		if err != nil {
			if errors.Is(err, ErrWorkbenchUnavailable) {
				return workbenchPoll(e, e.UpstreamID)
			}
			return wbUnknown()
		}
		group, err = s.keys.groupRepo.GetByID(ctx, e.GroupID)
		// A suspended group may be restored. Keep polling its original task
		// only. Do not create a replacement or switch to a subscription.
		if err != nil || !workbenchGroupEligible(group) {
			out := workbenchPoll(e, e.UpstreamID)
			out.ErrorCode = "WORKBENCH_GROUP_UNAVAILABLE"
			return out
		}
	} else {
		if e.QuoteID == "" || e.Status != "running" {
			return preflightWorkbenchError(ErrWorkbenchPrice)
		}
		offer, err := s.offer(ctx, e.UserID, e.Input, e.QuoteID, e)
		if err != nil {
			return preflightWorkbenchError(err)
		}
		o := offer.option
		if o.GroupID != e.GroupID || o.Kind != e.Kind || o.Model != e.Model || o.Operation != e.Operation || o.protocol != e.Protocol ||
			math.Abs(offer.quote.EstimatedCost-e.EstimatedCost) > 1e-10 || offer.quote.ReservationCost > e.ReservationCost+1e-10 {
			return preflightWorkbenchError(ErrWorkbenchPrice)
		}
		if !offer.quote.Affordable {
			return preflightWorkbenchError(ErrWorkbenchBalance)
		}
		user, group = offer.user, o.group
		e.SelectionModel = o.billingModel
		e.Input = offer.input
		for _, ref := range e.Input.Assets {
			f, err := s.repo.InputFile(ctx, e, ref.ID)
			if err != nil {
				return preflightWorkbenchError(err)
			}
			files = append(files, f)
		}
	}
	if e.Protocol == "ark_video" || e.Protocol == "ark_audio" || e.Protocol == "compatible_video" {
		ctx = withWorkbenchMediaOrigin(ctx)
	}
	request, err := workbenchRequest(ctx, e, files)
	if err != nil {
		if polling {
			return wbUnknown()
		}
		return preflightWorkbenchError(err)
	}
	request, err = bindWorkbenchRequest(request, e, user, group)
	if err != nil {
		if polling {
			return wbUnknown()
		}
		return preflightWorkbenchError(err)
	}
	if !polling {
		if err = s.repo.Permit(ctx, e); err != nil {
			return preflightWorkbenchError(err)
		}
	}
	requestCtx, collector := workbenchCapture(request.Context(), e)
	defer collector.release()
	request = request.WithContext(requestCtx)
	writer := newWorkbenchWriter(e, func(chars int) {
		updateCtx, finish := context.WithTimeout(ctx, 2*time.Second)
		defer finish()
		_ = s.repo.Progress(updateCtx, e, chars)
	})
	serveWorkbenchRequest(gateway, writer, request)
	fetch := &workbenchMediaFetcher{client: s.media}
	fetch.content = func(ctx context.Context, id string) ([]byte, error) {
		if !isSafeUpstreamPathSegment(id) {
			return nil, ErrWorkbenchInvalid
		}
		req, err := workbenchHTTP(ctx, http.MethodGet, "/v1/videos/"+id+"/content", "", nil)
		if err != nil {
			return nil, err
		}
		req, err = bindWorkbenchRequest(req, e, user, group)
		if err != nil {
			return nil, err
		}
		sink := newWorkbenchWriter(e, nil)
		serveWorkbenchRequest(gateway, sink, req)
		if sink.code != http.StatusOK || sink.overflow {
			return nil, ErrWorkbenchUnavailable
		}
		return sink.data.Bytes(), nil
	}
	return collector.settle(ctx, writer.outcome(ctx, fetch))
}

func serveWorkbenchRequest(gateway http.Handler, w *workbenchWriter, r *http.Request) {
	if r.Body != nil {
		defer func() { _ = r.Body.Close() }()
	}
	stop := context.AfterFunc(r.Context(), func() { close(w.gone) })
	defer stop()
	gateway.ServeHTTP(w, r)
}
