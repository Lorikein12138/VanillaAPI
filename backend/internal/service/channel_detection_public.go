package service

import (
	"context"
	"errors"
	"slices"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrDetectionRecheckExpired       = errors.New("detection suspension no longer active")
	errDetectionPublicManualDisabled = infraerrors.NotFound("CHANNEL_DETECTION_PUBLIC_MANUAL_DISABLED", "Public manual detection is not available")
	errDetectionPublicCooldown       = infraerrors.TooManyRequests("CHANNEL_DETECTION_PUBLIC_COOLDOWN", "This group was checked recently. Try again later.")
)

const channelDetectionAdminCardSource = "admin_card"

func isDetectionCardRun(source string) bool {
	return source == channelDetectionPublicManualSource || source == channelDetectionAdminCardSource
}

func (latest *channelDetectionSnapshot) clearRechecks() {
	for id, proof := range latest.Proofs {
		proof.RecheckUntil = nil
		latest.Proofs[id] = proof
	}
}

func (s *ChannelDetection) TriggerPublic(ctx context.Context, groupID int64) (string, error) {
	return s.triggerCard(ctx, groupID, channelDetectionPublicManualSource)
}

func (s *ChannelDetection) TriggerAdminCard(ctx context.Context, groupID int64) (string, error) {
	return s.triggerCard(ctx, groupID, channelDetectionAdminCardSource)
}

func (s *ChannelDetection) triggerCard(ctx context.Context, groupID int64, source string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	feature, config, latest, err := s.state(ctx, true)
	if err != nil {
		return "", err
	}
	if feature == "" || !config.allowsRun(source) {
		return "", errDetectionPublicManualDisabled
	}
	index := slices.IndexFunc(config.Groups, func(selection ChannelDetectionSelection) bool {
		return selection.GroupID == groupID
	})
	if index < 0 {
		return "", errDetectionPublicManualDisabled
	}
	selection := config.Groups[index]
	// Keep repeated public requests from contending for a due group's lease.
	// Admission also checks the current plan and snapshot while holding it.
	if config.Enabled && s.coordinator != nil {
		active, err := s.coordinator.ActiveLeases(ctx)
		if err != nil {
			return "", err
		}
		if latest.recheckRunning(groupID, active) {
			return "", ErrDetectionBusy
		}
		if detectionGroupDue(config, latest, groupID, active.Now, active.FeatureSince) {
			if err := s.publicGroupError(ctx, selection); err != nil {
				return "", err
			}
			if source == channelDetectionPublicManualSource {
				if err := s.contendedCooldown(ctx, config.ChannelDetectionConfig, latest, groupID, active.Now); err != nil {
					return "", err
				}
			}
			s.wakeScheduler()
			return "", ErrDetectionBusy
		}
	}
	return s.admit(ctx, selection, latest.guard(config), source)
}

func (latest channelDetectionSnapshot) recheckRunning(id int64, active ChannelDetectionActiveLeases) bool {
	run := latest.RunningByGroup[id]
	return run.ExcludedAccountID > 0 && run.Owner != "" && run.Owner == active.Groups[id]
}

func (c ChannelDetectionConfig) PublicCooldownEnd(completed time.Time) time.Time {
	if completed.IsZero() || c.PublicManualCooldownEnabled == nil || !*c.PublicManualCooldownEnabled || c.PublicManualCooldownMinutes == nil {
		return time.Time{}
	}
	return completed.Add(time.Duration(*c.PublicManualCooldownMinutes) * time.Minute)
}

func (c ChannelDetectionConfig) publicCooldownActive(latest channelDetectionSnapshot, id int64, now time.Time) bool {
	return c.PublicCooldownEnd(latest.PublicManualCompletedAt[id]).After(now)
}

func (c ChannelDetectionConfig) canRecheck(latest channelDetectionSnapshot, id int64, now time.Time) bool {
	proof := latest.Proofs[id]
	return proof.RecheckUntil != nil && proof.RecheckUntil.After(now) && proof.Attributable() &&
		c.publicManualOpen() && c.AllowsAccountSuspension() && c.publicCooldownActive(latest, id, now) &&
		!latest.NoSend[id] && latest.Samples[id].ManuallyDowngraded()
}

func (c ChannelDetectionConfig) publicCooldownBlocks(latest channelDetectionSnapshot, id int64, now time.Time) bool {
	return c.publicCooldownActive(latest, id, now) && !c.canRecheck(latest, id, now)
}

// Without admission's transactional account check, verify the suspension
// before telling a caller that a recheck is merely busy.
func (s *ChannelDetection) contendedCooldown(ctx context.Context, c ChannelDetectionConfig, latest channelDetectionSnapshot, id int64, now time.Time) error {
	if !c.publicCooldownActive(latest, id, now) {
		return nil
	}
	if !c.canRecheck(latest, id, now) {
		return errDetectionPublicCooldown
	}
	proof := latest.Proofs[id]
	active, err := s.coordinator.ActiveSuspensions(ctx, []int64{proof.AccountID})
	if err != nil {
		return err
	}
	if !active[proof.AccountID].Equal(*proof.RecheckUntil) {
		return errDetectionPublicCooldown
	}
	return nil
}

func (latest *channelDetectionSnapshot) recordPublicCompletion(id int64, now time.Time) {
	if latest.PublicManualCompletedAt == nil {
		latest.PublicManualCompletedAt = make(map[int64]time.Time)
	}
	latest.PublicManualCompletedAt[id] = now.UTC()
}

// A lease holder can prevent admission but cannot erase a cooldown already
// committed to the snapshot. Prefer that specific rejection while contended.
func (s *ChannelDetection) publicLeaseConflict(ctx context.Context, selection ChannelDetectionSelection) error {
	feature, config, latest, err := s.state(ctx, true)
	if err != nil {
		return err
	}
	if feature == "" || !config.publicManualOpen() || !slices.Contains(config.Groups, selection) {
		return errDetectionPublicManualDisabled
	}
	if err := s.publicGroupError(ctx, selection); err != nil {
		return err
	}
	if !*config.PublicManualCooldownEnabled || latest.PublicManualCompletedAt[selection.GroupID].IsZero() {
		return ErrDetectionBusy
	}
	active, err := s.coordinator.ActiveLeases(ctx)
	if err != nil {
		return err
	}
	if latest.recheckRunning(selection.GroupID, active) {
		return ErrDetectionBusy
	}
	if err := s.contendedCooldown(ctx, config.ChannelDetectionConfig, latest, selection.GroupID, active.Now); err != nil {
		return err
	}
	return ErrDetectionBusy
}

func (s *ChannelDetection) publicGroupError(ctx context.Context, selection ChannelDetectionSelection) error {
	_, err := s.probeGroup(ctx, selection)
	if errors.Is(err, errDetectionModel) {
		return errDetectionPublicManualDisabled
	}
	return err
}
