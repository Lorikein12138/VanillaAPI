package service

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// CheckAudioTaskReadRPM applies the normal per-minute request gate without
// rechecking money already reserved or paid by the task.
func (s *BillingCacheService) CheckAudioTaskReadRPM(ctx context.Context, user *User, group *Group) error {
	if s.cfg != nil && s.cfg.RunMode == config.RunModeSimple {
		return nil
	}
	return s.checkRPM(ctx, user, group)
}

// ReserveAudioCharge keeps the configured reservation policy. When enabled,
// every applicable scope must be held before an asynchronous upstream POST.
// The shared fixed-charge path retains its existing fail-open behavior.
func (s *BillingCacheService) ReserveAudioCharge(ctx context.Context, user *User, key *APIKey, group *Group, sub *UserSubscription, amount float64) (*InflightReservation, error) {
	return s.ReserveMediaCharge(ctx, user, key, group, sub, amount)
}

func (s *BillingCacheService) ReserveMediaCharge(ctx context.Context, user *User, key *APIKey, group *Group, sub *UserSubscription, amount float64) (*InflightReservation, error) {
	return s.reserveMediaCharge(ctx, user, key, group, sub, amount, nil)
}

// MediaChargeAdmissionReader reads committed financial state using the task
// transaction's connection during supplemental admission.
type MediaChargeAdmissionReader interface {
	RefreshMediaLimits(context.Context, *APIKey) error
	UserBalance(context.Context, int64) (float64, error)
	ActiveSubscription(context.Context, int64, int64) (*UserSubscription, error)
	GetRateLimitData(context.Context, int64) (*APIKeyRateLimitData, error)
}

func (s *BillingCacheService) reserveMediaCharge(ctx context.Context, user *User, key *APIKey, group *Group, sub *UserSubscription, amount float64, reader MediaChargeAdmissionReader) (*InflightReservation, error) {
	if key != nil && key.WorkbenchJobID != "" && amount > 0 && !s.InflightReservationEnabled() {
		return nil, ErrBillingServiceUnavailable
	}
	hold, err := s.reserveFixedCharge(ctx, user, key, group, sub, amount, reader)
	if err != nil || amount <= 0 || !s.InflightReservationEnabled() {
		return hold, err
	}
	subscription := group != nil && group.IsSubscriptionType() && sub != nil
	valid := subscription || (hold != nil && hold.cache != nil)
	if subscription && (group.HasDailyLimit() || group.HasWeeklyLimit() || group.HasMonthlyLimit()) {
		valid = hold != nil && slices.Contains(hold.scopes, inflightSubscriptionScope(sub.ID))
	}
	if key != nil && (key.Quota > 0 || key.HasRateLimits()) {
		valid = valid && hold != nil && slices.Contains(hold.scopes, inflightAPIKeyScope(key.ID))
	}
	if !valid {
		hold.Release()
		return nil, ErrBillingServiceUnavailable
	}
	if !subscription {
		// A previous task may have charged and released between the cached
		// balance read and Redis registration. Read committed usage after our
		// hold and combine it with the other holds observed at registration.
		if s.userRepo == nil && reader == nil {
			hold.Release()
			return nil, ErrBillingServiceUnavailable
		}
		readCtx, cancel := context.WithTimeout(ctx, balanceLoadTimeout)
		readBalance := s.getUserBalanceFromDB
		if reader != nil {
			readBalance = reader.UserBalance
		}
		balance, err := readBalance(readCtx, user.ID)
		cancel()
		if err != nil {
			hold.Release()
			return nil, ErrBillingServiceUnavailable.WithCause(err)
		}
		if balance < amount+hold.balancePending {
			hold.Release()
			return nil, ErrInsufficientBalance
		}
	}
	return hold, nil
}

// TaskInflightReservation identifies the Redis holds owned by an accepted task.
type TaskInflightReservation struct {
	UserID     int64
	RequestID  string
	Scopes     []string
	HasBalance bool
	Amount     float64
}

// SnapshotForTask only captures hold identity. Never let a Redis outage prevent
// a valid upstream task from reaching the durable recovery queue.
func (r *InflightReservation) SnapshotForTask() *TaskInflightReservation {
	if r == nil {
		return nil
	}
	r.stopRenewal()
	return &TaskInflightReservation{UserID: r.userID, RequestID: r.requestID, Scopes: r.scopes, HasBalance: r.cache != nil, Amount: r.amount}
}

// The ledger has already admitted this request. Restore the exact same hold if
// Redis was restarted or the process was offline beyond its TTL. The per-task
// row lock serializes this operation with final release.
func (s *BillingCacheService) syncAudioReservation(ctx context.Context, hold *TaskInflightReservation, terminal bool) error {
	if hold == nil {
		return nil
	}
	if s == nil || hold.Amount <= 0 || hold.UserID <= 0 || hold.RequestID == "" {
		return errors.New("invalid audio task reservation")
	}
	const ttl = 24 * time.Hour
	var err error
	if hold.HasBalance {
		cache, ok := s.cache.(InflightBalanceReservationCache)
		if !ok {
			return errors.New("audio balance cache unavailable")
		}
		if terminal {
			err = cache.ReleaseInflightBalance(ctx, hold.UserID, hold.RequestID)
		} else {
			var allowed bool
			allowed, _, err = cache.ReserveInflightBalance(ctx, hold.UserID, hold.RequestID, hold.Amount, math.MaxFloat64, ttl)
			if !allowed && err == nil {
				err = errors.New("cannot restore audio balance reservation")
			}
		}
	}
	for _, scope := range hold.Scopes {
		cache, ok := s.cache.(InflightScopeReservationCache)
		if !ok {
			return errors.New("audio quota cache unavailable")
		}
		if terminal {
			err = errors.Join(err, cache.ReleaseInflightScope(ctx, scope, hold.RequestID))
		} else {
			_, e := cache.ReserveInflightScope(ctx, scope, hold.RequestID, hold.Amount, ttl)
			err = errors.Join(err, e)
		}
	}
	return err
}

func (r *InflightReservation) DetachForTask() {
	if r != nil {
		r.detached.Store(true)
	}
}

func (s *BillingCacheService) ReleaseTaskInflightReservation(ctx context.Context, reservation *TaskInflightReservation) {
	if s == nil || reservation == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inflightReservationReleaseTimeout)
	defer cancel()
	if err := s.syncAudioReservation(ctx, reservation, true); err != nil {
		logger.LegacyPrintf("service.billing_cache", "Warning: audio task reservation release failed: %v", err)
	}
}

// StartAudioFixedRenewal retains the completed fixed-charge reservation during the
// active upstream call, including subscription and API-key scopes.
func (r *InflightReservation) StartAudioFixedRenewal() {
	if r == nil || r.ttl <= 0 || r.stopRenew != nil {
		return
	}
	renewer, _ := r.cache.(InflightBalanceReservationRenewer)
	if renewer == nil && r.scopeCache == nil {
		return
	}
	interval := r.ttl / 3
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	r.stopRenew = make(chan struct{})
	r.renewDone = make(chan struct{})
	go func() {
		defer close(r.renewDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-r.stopRenew:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), inflightReservationRenewTimeout)
				if renewer != nil {
					alive, err := renewer.RenewInflightBalance(ctx, r.userID, r.requestID, r.ttl)
					if err != nil || !alive {
						logger.LegacyPrintf("service.billing_cache", "Warning: audio balance reservation renewal failed for user %d: %v", r.userID, err)
					}
				}
				for _, scope := range r.scopes {
					if _, err := r.scopeCache.ReserveInflightScope(ctx, scope, r.requestID, r.amount, r.ttl); err != nil {
						logger.LegacyPrintf("service.billing_cache", "Warning: audio scope reservation renewal failed: %v", err)
					}
				}
				cancel()
			}
		}
	}()
}
