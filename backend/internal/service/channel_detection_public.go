package service

import (
	"context"
	"errors"
	"slices"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	errDetectionPublicManualDisabled = infraerrors.NotFound("CHANNEL_DETECTION_PUBLIC_MANUAL_DISABLED", "Public manual detection is not available")
	errDetectionPublicCooldown       = infraerrors.TooManyRequests("CHANNEL_DETECTION_PUBLIC_COOLDOWN", "This group was checked recently. Try again later.")
)

func (s *ChannelDetection) TriggerPublic(ctx context.Context, groupID int64) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	feature, config, latest, err := s.state(ctx, true)
	if err != nil {
		return "", err
	}
	if feature == "" || !config.publicManualOpen() {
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
		if detectionGroupDue(config, latest, groupID, active.Now, active.FeatureSince) {
			if err := s.publicGroupError(ctx, selection); err != nil {
				return "", err
			}
			if config.publicCooldownActive(latest, groupID, active.Now) {
				return "", errDetectionPublicCooldown
			}
			s.wakeScheduler()
			return "", ErrDetectionBusy
		}
	}
	return s.admit(ctx, selection, latest.guard(config), channelDetectionPublicManualSource)
}

func (c ChannelDetectionConfig) publicCooldownActive(latest channelDetectionSnapshot, id int64, now time.Time) bool {
	completed := latest.PublicManualCompletedAt[id]
	return *c.PublicManualCooldownEnabled && !completed.IsZero() &&
		completed.Add(time.Duration(*c.PublicManualCooldownMinutes)*time.Minute).After(now)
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
	if config.publicCooldownActive(latest, selection.GroupID, active.Now) {
		return errDetectionPublicCooldown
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
