package service

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
)

const (
	detectionVisionQueueWait     = 25 * time.Second
	detectionVisionAttemptBudget = detectionVisionTimeoutLimit + 6*time.Second
	detectionVisionLease         = detectionVisionAttemptBudget + 4*time.Second
	detectionVisionWorkerBudget  = detectionVisionQueueWait + detectionVisionLease + 5*time.Second
	detectionVisionGroupLease    = detectionVisionWorkerBudget + 5*time.Second
	detectionVisionAttempts      = 3
)

// The job and sanitized preview are committed together. Redis only queues
// live waiters. After a restart tick can rejoin without replaying generation.
type detectionVisionJob struct {
	ID         string    `json:"id"`
	Subject    string    `json:"subject,omitempty"`
	Source     string    `json:"source,omitempty"`
	PublicSent bool      `json:"public_sent,omitempty"`
	Revision   string    `json:"revision"`
	ReadyAt    time.Time `json:"ready_at"`
	Attempts   int       `json:"attempts"`
}

func (sample *ChannelDetectionSample) prepareReview(config channelDetectionConfigRecord, id string) bool {
	review := &ChannelDetectionReview{CheckedAt: sample.CheckedAt}
	sample.Review = review
	sample.VisionEvidence = nil
	if !config.VisionReviewer.configured() {
		review.Status, sample.VisionFailure = detectionReviewFailed, detectionVisionNotConfigured
		return false
	}
	review.Status = detectionReviewPending
	sample.VisionJob = &detectionVisionJob{ID: id, Subject: sample.Subject, Revision: config.VisionRevision, ReadyAt: time.Now().UTC()}
	return true
}

func (sample *ChannelDetectionSample) finishReview(result detectionReviewResult, failure channelDetectionVisionFailure) {
	job := sample.VisionJob
	sample.VisionEvidence = nil
	switch failure {
	case detectionVisionTransient, detectionVisionTimeout, detectionVisionTokenLimit, detectionVisionInvalidVerdict:
		if job.Attempts < detectionVisionAttempts {
			job.ReadyAt = time.Now().UTC().Add(time.Second << job.Attempts)
			sample.Review.Status = detectionReviewPending
			return
		}
	}
	sample.VisionJob = nil
	if failure != "" {
		if failure == detectionVisionTransient {
			failure = detectionVisionRequest
		}
		sample.Review.Status, sample.VisionFailure = detectionReviewFailed, failure
		return
	}
	sample.Review.Status, sample.Review.Final, sample.Review.Source = detectionReviewComplete, result.final, result.source
	if result.score != nil {
		sample.VisionEvidence = &detectionVisionEvidence{SampleID: job.ID, detectionVisionScore: *result.score}
	}
}

func (latest *channelDetectionSnapshot) interruptVisionJobs(shouldInterrupt func(string) bool) {
	for _, sample := range latest.Samples {
		if sample != nil && sample.VisionJob != nil && shouldInterrupt(sample.VisionJob.Source) {
			sample.finishReview(detectionReviewResult{}, detectionVisionInterrupted)
		}
	}
}

func (latest channelDetectionSnapshot) visionSample(id int64, jobID string) *ChannelDetectionSample {
	sample := latest.Samples[id]
	if sample == nil || sample.VisionJob == nil || sample.VisionJob.ID != jobID || sample.Review == nil {
		return nil
	}
	return sample
}

func (s *ChannelDetection) processVisionJob(ctx context.Context, selection ChannelDetectionSelection, jobID string) {
	for ctx.Err() == nil {
		retryAt := s.visionAttempt(ctx, selection, jobID)
		if retryAt.IsZero() {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(retryAt)):
		}
	}
}

// Group ownership fences each attempt, including recovery of a worker that
// disappeared after claiming a sample. Capacity is acquired before the
// attempt counter advances or the upstream timeout starts.
func (s *ChannelDetection) visionAttempt(parent context.Context, selection ChannelDetectionSelection, jobID string) (retryAt time.Time) {
	ctx, cancel := context.WithTimeout(parent, detectionVisionWorkerBudget)
	defer cancel()
	id := selection.GroupID
	owner := uuid.NewString()
	acquired, err := s.coordinator.TryAcquire(ctx, id, owner, detectionVisionGroupLease)
	if err != nil || !acquired {
		return
	}
	defer func() {
		if err := s.release(ctx, id, owner); err != nil {
			slog.Warn("channel_detection.vision_release_failed", "group_id", id, "error", err)
		}
	}()
	feature, config, latest, err := s.state(ctx, true)
	sample := latest.visionSample(id, jobID)
	if err != nil || feature == "" || sample == nil || !config.allowsRun(sample.VisionJob.Source) ||
		!slices.Contains(config.Groups, selection) {
		return
	}
	job := *sample.VisionJob
	run := channelDetectionRun{GroupID: id, Owner: owner, SampleID: jobID, Source: job.Source}
	write := func(change func(*ChannelDetectionSample, *channelDetectionSnapshot)) bool {
		writeCtx, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		applied, err := s.updateRunSnapshot(writeCtx, run, latest.guard(config), false, func(_ channelDetectionConfigRecord, state *channelDetectionSnapshot) bool {
			item := state.visionSample(id, jobID)
			if item == nil {
				return false
			}
			change(item, state)
			return true
		})
		return err == nil && applied
	}
	finish := func(result detectionReviewResult, failure channelDetectionVisionFailure) bool {
		var publicCompletedAt time.Time
		if job.Source == channelDetectionPublicManualSource && job.PublicSent {
			active, err := s.coordinator.ActiveLeases(ctx)
			if err != nil {
				slog.Warn("channel_detection.public_completion_clock_failed", "group_id", id, "error", err)
				return false
			}
			publicCompletedAt = active.Now
		}
		return write(func(item *ChannelDetectionSample, state *channelDetectionSnapshot) {
			item.finishReview(result, failure)
			if item.VisionJob != nil {
				retryAt = item.VisionJob.ReadyAt
			} else if !publicCompletedAt.IsZero() {
				state.recordPublicCompletion(id, publicCompletedAt)
			}
		})
	}
	image := latest.Images[id]
	if job.Revision != config.VisionRevision || image.Model != selection.Model || !image.CheckedAt.Equal(sample.CheckedAt) || image.SVG == "" || job.Subject != image.Subject || sample.Subject != job.Subject {
		write(func(item *ChannelDetectionSample, _ *channelDetectionSnapshot) {
			item.finishReview(detectionReviewResult{}, detectionVisionInterrupted)
		})
		return
	}
	if job.Attempts >= detectionVisionAttempts {
		finish(detectionReviewResult{}, detectionVisionInterrupted)
		return
	}
	if sample.Review.Status == detectionReviewReviewing && !write(func(item *ChannelDetectionSample, _ *channelDetectionSnapshot) {
		item.Review.Status = detectionReviewPending
	}) {
		return
	}
	if time.Now().Before(job.ReadyAt) {
		return job.ReadyAt
	}
	if s.vision.customBudget == nil {
		return
	}
	wait, stop := context.WithTimeout(ctx, detectionVisionQueueWait)
	release, err := s.vision.customBudget.Acquire(wait, detectionVisionLease, *config.VisionConcurrency, job.ReadyAt)
	stop()
	if err != nil && !errors.Is(err, ErrDetectionVisionBusy) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		slog.WarnContext(ctx, "channel_detection.vision_budget_failed", "group_id", id)
	}
	if err != nil || release == nil {
		return
	}
	defer release()
	attemptCtx, end := context.WithTimeout(ctx, detectionVisionAttemptBudget)
	defer end()
	if !write(func(item *ChannelDetectionSample, _ *channelDetectionSnapshot) {
		item.VisionJob.Attempts++
		item.Review.Status = detectionReviewReviewing
	}) {
		return
	}
	current := func(check context.Context) bool {
		activeFeature, plan, state, err := s.state(check, true)
		if err != nil || activeFeature != feature || !plan.allowsRun(job.Source) || plan.VisionRevision != job.Revision || state.visionSample(id, jobID) == nil {
			return false
		}
		held, err := s.coordinator.Holds(check, id, owner)
		if err != nil || !held {
			return false
		}
		_, err = s.probeGroup(check, selection)
		return err == nil
	}
	result, failure := s.vision.reviewConfigured(attemptCtx, *config.VisionReviewer, config.VisionKeyCiphertext, config.Groups, image.SVG, current, job.Subject)
	if parent.Err() != nil {
		return
	}
	// A concurrent plan change can preserve this job (e.g. a concurrency
	// adjustment). Re-read its guard without repeating the upstream call.
	featureNow, plan, state, err := s.state(ctx, true)
	if err != nil || featureNow != feature || plan.VisionRevision != job.Revision || state.visionSample(id, jobID) == nil {
		return
	}
	config, latest = plan, state
	if !finish(result, failure) {
		return time.Time{}
	}
	return
}
