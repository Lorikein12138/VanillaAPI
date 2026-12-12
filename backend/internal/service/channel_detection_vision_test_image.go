package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"time"
)

const detectionVisionChallengePrompt = "Read the eight colored squares in the image from left to right. Each is red, blue, green, or yellow. Reply with the eight lowercase color names separated by commas, with no other words."

type ChannelDetectionVisionTestInput struct {
	VisionReviewer ChannelDetectionVisionInput `json:"vision_reviewer"`
	Groups         []ChannelDetectionSelection `json:"groups"`
}

type ChannelDetectionVisionTestResult struct {
	Passed  bool                          `json:"passed"`
	Failure channelDetectionVisionFailure `json:"failure,omitempty"`
}

func (s *ChannelDetection) TestVision(ctx context.Context, input ChannelDetectionVisionTestInput) (ChannelDetectionVisionTestResult, error) {
	var result ChannelDetectionVisionTestResult
	if input.Groups == nil || len(input.Groups) > channelDetectionMaxGroups {
		return result, errDetectionConfig
	}
	groups := make([]ChannelDetectionSelection, 0, len(input.Groups)+channelDetectionMaxGroups)
	seen := make(map[int64]bool, cap(groups))
	for _, group := range input.Groups {
		if group.GroupID <= 0 || seen[group.GroupID] {
			return result, errDetectionConfig
		}
		seen[group.GroupID] = true
		groups = append(groups, group)
	}
	ctx, cancel := context.WithTimeout(ctx, detectionVisionTimeoutLimit)
	defer cancel()
	feature, config, _, err := s.state(ctx, false)
	if err != nil {
		return result, err
	}
	if feature == "" {
		return result, errDetectionDisabled
	}
	// A draft cannot omit a live detection group to bypass the isolation check.
	for _, group := range config.Groups {
		if !seen[group.GroupID] {
			groups = append(groups, group)
		}
	}
	viewer := input.VisionReviewer
	selection, target, err := s.vision.customTarget(ctx, viewer.ChannelDetectionVisionConfig, viewer.APIKey, config, groups)
	if err != nil {
		return result, err
	}
	if err := validateDetectionVisionPublicDestination(ctx, selection.BaseURL); err != nil {
		return result, err
	}
	pngBytes, expected, err := detectionVisionChallengeImage()
	if err != nil {
		result.Failure = detectionVisionRaster
		return result, nil
	}
	if s.vision.customBudget == nil {
		return ChannelDetectionVisionTestResult{Failure: detectionVisionAccount}, nil
	}
	wait, stop := context.WithTimeout(ctx, 5*time.Second)
	release, err := s.vision.customBudget.Acquire(wait, detectionVisionLease, *config.VisionConcurrency, time.Now())
	stop()
	if err != nil || release == nil {
		return ChannelDetectionVisionTestResult{Failure: detectionVisionBusy}, nil
	}
	defer release()
	answer, failure := s.vision.runCustom(ctx, target, groups, pngBytes, detectionVisionChallengePrompt, func(ctx context.Context) bool {
		currentFeature, current, _, err := s.state(ctx, false)
		return err == nil && currentFeature == feature && current.Revision == config.Revision
	})
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		failure = detectionVisionTimeout
	}
	if failure == detectionVisionTransient {
		failure = detectionVisionRequest
	}
	if failure != "" {
		result.Failure = failure
		return result, nil
	}
	parts := strings.Split(strings.ToLower(answer), ",")
	for index := range parts {
		parts[index] = strings.TrimSpace(parts[index])
	}
	result.Passed = strings.Join(parts, ",") == expected
	if !result.Passed {
		result.Failure = "challenge_mismatch"
	}
	return result, nil
}

func detectionVisionChallengeImage() ([]byte, string, error) {
	palette := [...]struct {
		name string
		fill color.RGBA
	}{
		{"red", color.RGBA{R: 237, G: 30, B: 38, A: 255}},
		{"blue", color.RGBA{R: 24, G: 87, B: 225, A: 255}},
		{"green", color.RGBA{R: 0, G: 168, B: 57, A: 255}},
		{"yellow", color.RGBA{R: 248, G: 218, B: 19, A: 255}},
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return nil, "", err
	}
	const size, gap = 52, 8
	canvas := image.NewRGBA(image.Rect(0, 0, 8*(size+gap)+gap, size+2*gap))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	names := make([]string, len(random))
	for index, value := range random {
		picked := palette[int(value)%len(palette)]
		x := gap + index*(size+gap)
		draw.Draw(canvas, image.Rect(x, gap, x+size, gap+size), image.NewUniform(picked.fill), image.Point{}, draw.Src)
		names[index] = picked.name
	}
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, canvas); err != nil {
		return nil, "", err
	}
	return imageBytes.Bytes(), strings.Join(names, ","), nil
}
