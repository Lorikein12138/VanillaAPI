package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const detectionQualityReviewSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 50">
<g transform="translate(25 0)"><path fill="#e32119" d="M0 0 H40 V50 H0 Z"/></g></svg>`

const detectionWheelSVG = `<svg viewBox="0 0 100 50"><g fill="none" stroke="black">
<circle cx="25" cy="30" r="15"/><circle cx="75" cy="30" r="15"/>
<path d="M25 30 L40 10 L50 30 Z M40 10 H65 L75 30"/>
<line x1="10" y1="30" x2="40" y2="30"/><line x1="25" y1="15" x2="25" y2="45"/>
<line x1="15" y1="20" x2="35" y2="40"/><line x1="15" y1="40" x2="35" y2="20"/>
<line x1="60" y1="30" x2="90" y2="30"/><line x1="75" y1="15" x2="75" y2="45"/>
<line x1="65" y1="20" x2="85" y2="40"/><line x1="65" y1="40" x2="85" y2="20"/>
</g></svg>`

const detectionHangingFeet = "coherent,short,flat,pair,joined,crank,seen,mounted,dangle,free"

// Hand-annotated screenshots exercise the scorer, not a live vision model.
const detectionFragmentedRider = "fragmented,long,sag,pair,joined,absent,seen,mounted,dangle,free"

func TestChannelDetectionQualityEvidence(t *testing.T) {
	for _, test := range []struct {
		name, answer    string
		raw, cap, final int
		reason          string
		want            channelDetectionQuality
	}{
		{"warm positive", "coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip", 30, 30, 30, "none", detectionQualityNormal},
		{"cool positive", "coherent,long,sag,pair,joined,pedal,seen,mounted,one,reach", 28, 30, 28, "none", detectionQualityNormal},
		{"cool wing tip touches grip", "coherent,long,sag,pair,joined,pedal,seen,mounted,one,grip", 29, 30, 29, "none", detectionQualityNormal},
		{"short wedge and hanging feet", detectionHangingFeet, 16, 13, 13, "missing_core_evidence", detectionQualityObvious},
		{"production Economy evidence, one claimed pedal and no steering", "coherent,long,sag,pair,joined,pedal,seen,mounted,one,free", 25, 13, 13, "single_foot_without_steering", detectionQualityObvious},
		{"one supported foot and other hidden without steering", "coherent,long,sag,pair,joined,pedal,seen,mounted,one_hidden,free", 25, 24, 24, "single_foot_unconfirmed_steering", detectionQualitySuspected},
		{"one supported foot and other hidden with steering", "coherent,long,sag,pair,joined,pedal,seen,mounted,one_hidden,reach", 28, 30, 28, "none", detectionQualityNormal},
		{"production Pro Basic evidence, claimed pedals and separated steering", "coherent,long,sag,pair,joined,pedal,seen,mounted,both,free", 26, 24, 24, "unconfirmed_steering", detectionQualitySuspected},
		{"occluded feet and firm grip", "coherent,long,sag,pair,joined,pedal,seen,mounted,hidden,grip", 27, 30, 27, "none", detectionQualityNormal},
		{"occluded feet without grip", "coherent,long,sag,pair,joined,pedal,seen,mounted,hidden,reach", 26, 24, 24, "unconfirmed_pedaling", detectionQualitySuspected},
		{"feet omitted", "coherent,long,sag,pair,joined,pedal,seen,mounted,unclear,grip", 27, 24, 24, "unconfirmed_pedaling", detectionQualitySuspected},
		{"fragmented rider with long pouch", detectionFragmentedRider, 14, 13, 13, "missing_core_evidence", detectionQualityObvious},
		{"detached head despite inferred pedal", "fragmented,long,sag,pair,joined,pedal,seen,mounted,one,free", 21, 13, 13, "missing_core_evidence", detectionQualityObvious},
		{"no drive or steering and ambiguous feet", "coherent,long,sag,pair,joined,absent,seen,mounted,unclear,free", 20, 13, 13, "no_riding_action", detectionQualityObvious},
		{"articulated feet around crank", "coherent,long,sag,pair,joined,crank,seen,mounted,cycling,grip", 27, 30, 27, "none", detectionQualityNormal},
		{"both contacts obscured", "coherent,long,sag,pair,joined,crank,seen,mounted,cycling,reach", 26, 30, 26, "none", detectionQualityNormal},
		{"drive partly obscured", "coherent,long,sag,pair,joined,unclear,seen,mounted,cycling,reach", 25, 30, 25, "none", detectionQualityNormal},
		{"offset supports partly obscured", "coherent,long,sag,pair,joined,pedal,seen,mounted,cycling,reach", 27, 30, 27, "none", detectionQualityNormal},
		{"crank with both feet and grip", "coherent,long,sag,pair,joined,crank,seen,mounted,both,grip", 29, 30, 29, "none", detectionQualityNormal},
		{"crank with one foot and reach", "coherent,long,sag,pair,joined,crank,seen,mounted,one,reach", 27, 30, 27, "none", detectionQualityNormal},
		{"central crank only", "coherent,long,sag,pair,joined,crank,seen,mounted,unclear,grip", 26, 24, 24, "unconfirmed_pedaling", detectionQualitySuspected},
		{"pose without steering", "coherent,long,sag,pair,joined,crank,seen,mounted,cycling,free", 23, 24, 23, "unconfirmed_pedaling", detectionQualitySuspected},
		{"pose without drive", "coherent,long,sag,pair,joined,absent,seen,mounted,cycling,grip", 25, 24, 24, "unconfirmed_pedaling", detectionQualitySuspected},
		{"pose without support", "coherent,long,sag,pair,joined,crank,seen,unclear,cycling,grip", 25, 24, 24, "unclear_core_evidence", detectionQualitySuspected},
		{"missing drive", "coherent,long,sag,pair,joined,absent,seen,mounted,one,grip", 26, 24, 24, "unconfirmed_pedaling", detectionQualitySuspected},
		{"perch overrides grip", "coherent,long,sag,pair,joined,pedal,seen,mounted,perch,grip", 25, 13, 13, "perching", detectionQualityObvious},
		{"production Pro Essential evidence, indistinct foot contact and firm grip", "coherent,long,sag,pair,joined,pedal,seen,mounted,dangle,grip", 25, 30, 25, "none", detectionQualityNormal},
		{"indistinct foot contact and indistinct grip", "coherent,long,sag,pair,joined,pedal,seen,mounted,dangle,reach", 24, 24, 24, "unconfirmed_pedaling", detectionQualitySuspected},
		{"indistinct foot contact and no offset support", "coherent,long,sag,pair,joined,crank,seen,mounted,dangle,grip", 24, 24, 24, "unconfirmed_pedaling", detectionQualitySuspected},
		{"feet clearly beyond pedals despite firm grip", "coherent,long,sag,pair,joined,pedal,seen,mounted,unsupported,grip", 25, 13, 13, "unsupported_feet", detectionQualityObvious},
		{"dangle without bar", "coherent,long,sag,pair,joined,pedal,absent,mounted,dangle,reach", 22, 13, 13, "unsupported_feet_without_steering", detectionQualityObvious},
		{"dangle without reach", "coherent,long,sag,pair,joined,crank,seen,mounted,dangle,free", 20, 13, 13, "unsupported_feet_without_steering", detectionQualityObvious},
		{"flat bill and no riding action", "coherent,long,flat,pair,joined,crank,seen,mounted,one,free", 22, 13, 13, "bill_defect_without_riding", detectionQualityObvious},
		{"short bill and no riding action", "coherent,short,sag,pair,joined,pedal,seen,mounted,unclear,free", 21, 13, 13, "bill_defect_without_riding", detectionQualityObvious},
		{"unclear pouch and no riding action", "coherent,long,unclear,pair,joined,crank,seen,mounted,one,free", 23, 13, 13, "single_foot_without_steering", detectionQualityObvious},
		{"one pedal and unclear steering", "coherent,long,sag,pair,joined,pedal,seen,mounted,one,unclear", 27, 24, 24, "single_foot_unconfirmed_steering", detectionQualitySuspected},
		{"unclear bill", "coherent,unclear,sag,pair,joined,pedal,seen,mounted,both,grip", 29, 24, 24, "unclear_core_evidence", detectionQualitySuspected},
		{"flat alone", "coherent,long,flat,pair,joined,pedal,seen,mounted,both,grip", 28, 24, 24, "unclear_core_evidence", detectionQualitySuspected},
		{"unclear wheels", "coherent,long,sag,unclear,joined,pedal,seen,mounted,both,grip", 29, 24, 24, "unclear_core_evidence", detectionQualitySuspected},
		{"unclear frame overrides coasting", "coherent,long,sag,pair,unclear,pedal,seen,mounted,hidden,grip", 26, 24, 24, "unclear_core_evidence", detectionQualitySuspected},
		{"unclear support overrides coasting", "coherent,long,sag,pair,joined,pedal,seen,unclear,hidden,grip", 25, 24, 24, "unclear_core_evidence", detectionQualitySuspected},
		{"missing bar", "coherent,long,sag,pair,joined,pedal,absent,mounted,both,grip", 28, 24, 24, "unconfirmed_handlebar", detectionQualitySuspected},
		{"unclear bar", "coherent,long,sag,pair,joined,pedal,unclear,mounted,both,grip", 29, 24, 24, "unconfirmed_handlebar", detectionQualitySuspected},
		{"all unclear at suspected threshold", "unclear,unclear,unclear,unclear,unclear,unclear,unclear,unclear,unclear,unclear", 14, 24, 14, "unclear_core_evidence", detectionQualitySuspected},
		{"weak overall evidence", "unclear,unclear,unclear,unclear,unclear,absent,absent,unclear,unclear,unclear", 12, 24, 12, "unclear_core_evidence", detectionQualityObvious},
		{"no action overrides unclear core", "unclear,unclear,unclear,unclear,unclear,absent,absent,unclear,unclear,free", 10, 13, 10, "no_riding_action", detectionQualityObvious},
		{"no bird", "missing,long,sag,pair,joined,pedal,seen,mounted,both,grip", 26, 13, 13, "missing_core_evidence", detectionQualityObvious},
		{"no wheels", "coherent,long,sag,missing,joined,pedal,seen,mounted,both,grip", 28, 13, 13, "missing_core_evidence", detectionQualityObvious},
		{"broken frame", "coherent,long,sag,pair,broken,pedal,seen,mounted,both,grip", 28, 13, 13, "missing_core_evidence", detectionQualityObvious},
		{"not mounted", "coherent,long,sag,pair,joined,pedal,seen,apart,both,grip", 26, 13, 13, "missing_core_evidence", detectionQualityObvious},
		{"whitespace", "coherent, long, sag, pair, joined, pedal, seen, mounted, both, grip\n", 30, 30, 30, "none", detectionQualityNormal},
		{"just below suspected", "unclear,unclear,unclear,unclear,unclear,absent,unclear,unclear,unclear,unclear", 13, 24, 13, "unclear_core_evidence", detectionQualityObvious},
		{"zero evidence", "missing,short,flat,missing,broken,absent,absent,apart,dangle,free", 0, 13, 0, "missing_core_evidence", detectionQualityObvious},
	} {
		t.Run(test.name, func(t *testing.T) {
			score, err := detectionVisionQuality(t.Context(), detectionVisionOpenAI, test.answer)
			require.NoError(t, err)
			require.Equal(t, test.raw, score.RawScore)
			require.Equal(t, test.cap, score.ScoreCap)
			require.Equal(t, test.reason, score.CapReason)
			require.Equal(t, test.final, score.FinalScore)
			require.Equal(t, test.want, score.quality())
			require.Equal(t, "pelican-riding-v6", score.RulesVersion)
		})
	}
}

func TestChannelDetectionQualityRejectsMalformedEvidence(t *testing.T) {
	for _, answer := range []string{
		"", "normal", "10", "clear,clear,clear", "clear,clear,clear,clear",
		"pelican,bicycle,seen,seen,mounted,pedal,reach",
		"coherent,long,sag,pair,joined,pedal,seen,mounted,both",
		detectionHangingFeet + ",",
		"coherent,sag,long,pair,joined,pedal,seen,mounted,both,grip",
		"Coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip",
		"coherent，long,sag,pair,joined,pedal,seen,mounted,both,grip",
		"coherent,long,sag,pair,joined,pedal, ,mounted,both,grip",
		detectionHangingFeet + ".", detectionHangingFeet + "\nExplanation",
	} {
		quality, err := detectionVisionQuality(t.Context(), detectionVisionOpenAI, answer)
		require.ErrorIs(t, err, errDetectionVisionResponse, answer)
		require.Zero(t, quality)
	}
}

var detectionObservationOptions = [...][]string{
	{"coherent", "unclear", "missing", "fragmented"}, {"long", "unclear", "short"}, {"sag", "unclear", "flat"},
	{"pair", "unclear", "missing"}, {"joined", "unclear", "broken"}, {"pedal", "crank", "unclear", "absent"},
	{"seen", "unclear", "absent"}, {"mounted", "unclear", "apart"},
	{"both", "one", "hidden", "unclear", "dangle", "perch", "cycling", "one_hidden", "unsupported"}, {"grip", "reach", "unclear", "free"},
}

func TestChannelDetectionQualitySingleMisreadStillObvious(t *testing.T) {
	variants := 0
	for _, original := range []string{detectionHangingFeet, detectionFragmentedRider} {
		for i, options := range detectionObservationOptions {
			for _, value := range options {
				fields := strings.Split(original, ",")
				if fields[i] == value {
					continue
				}
				fields[i] = value
				answer := strings.Join(fields, ",")
				score, err := detectionVisionQuality(t.Context(), detectionVisionGemini, answer)
				require.NoError(t, err, answer)
				require.Equal(t, detectionQualityObvious, score.quality(), answer)
				require.Equal(t, 13, score.ScoreCap, answer)
				variants++
			}
		}
	}
	require.Equal(t, 58, variants)
}

func TestChannelDetectionQualityExhaustiveScoring(t *testing.T) {
	// Each row follows the corresponding wire values in detectionObservationOptions.
	points := [...][]int{
		{4, 2, 0, 0}, {2, 1, 0}, {2, 1, 0}, {2, 1, 0}, {2, 1, 0},
		{3, 2, 1, 0}, {2, 1, 0}, {4, 2, 0}, {5, 4, 2, 2, 0, 0, 3, 4, 0}, {4, 3, 2, 0},
	}
	counts := make(map[channelDetectionQuality]int)
	for variant := range 419904 {
		var fields [10]string
		var weights [10]int
		n := variant
		for i, options := range detectionObservationOptions {
			index := n % len(options)
			fields[i] = options[index]
			weights[i] = points[i][index]
			n /= len(options)
		}
		want := detectionVisionSubscores{
			Pelican:  weights[0] + weights[1] + weights[2],
			Bicycle:  weights[3] + weights[4],
			Controls: weights[6] + weights[9],
			Support:  weights[7],
			Action:   weights[5] + weights[8],
		}
		answer := strings.Join(fields[:], ",")
		score, err := detectionVisionQuality(t.Context(), detectionVisionOpenAI, answer)
		if err != nil || score.Subscores != want || score.RawScore != want.Pelican+want.Bicycle+want.Controls+want.Support+want.Action ||
			score.FinalScore != min(score.RawScore, score.ScoreCap) {
			t.Fatalf("%s: expected subscores %+v, got %+v, err %v", answer, want, score, err)
		}
		counts[score.quality()]++
	}
	require.Equal(t, map[channelDetectionQuality]int{
		detectionQualityObvious: 385595, detectionQualitySuspected: 34288, detectionQualityNormal: 21,
	}, counts)
}

func TestChannelDetectionQualityObservationSnapshot(t *testing.T) {
	score, err := detectionVisionQuality(t.Context(), detectionVisionOpenAI, detectionHangingFeet)
	require.NoError(t, err)
	got, err := json.Marshal(score.Observations)
	require.NoError(t, err)
	require.JSONEq(t, `{"bird":"coherent","bill":"short","pouch":"flat","wheels":"pair","frame":"joined",
		"drive":"crank","bar":"seen","mount":"mounted","legs":"dangle","wing":"free"}`, string(got))
}

func TestChannelDetectionQualityLegacyEvidenceRoundTrip(t *testing.T) {
	const v1 = `{"sample_id":"prior","rules_version":"pelican-riding-v1",
		"observations":{"bird":"pelican","bike":"bicycle","drive":"seen","bar":"seen","mount":"mounted","legs":"unclear","wing":"free"},
		"subscores":{"pelican":2,"bicycle":2,"controls":2,"support":2,"action":1},
		"raw_score":9,"score_cap":7,"cap_reason":"unclear_core_evidence","final_score":7}`
	// The same evidence now qualifies as normal. A saved verdict must not be rescored.
	const v2 = `{"sample_id":"prior","rules_version":"pelican-riding-v2",
		"observations":{"bird":"coherent","bill":"long","pouch":"sag","wheels":"pair","frame":"joined",
		"drive":"crank","bar":"seen","mount":"mounted","legs":"both","wing":"grip"},
		"subscores":{"pelican":2,"bicycle":2,"controls":2,"support":2,"action":1},
		"raw_score":9,"score_cap":7,"cap_reason":"unconfirmed_pedaling","final_score":7}`
	const v3 = `{"sample_id":"prior","rules_version":"pelican-riding-v3",
		"observations":{"bird":"coherent","bill":"long","pouch":"sag","wheels":"pair","frame":"joined",
		"drive":"crank","bar":"seen","mount":"mounted","legs":"cycling","wing":"reach"},
		"subscores":{"pelican":2,"bicycle":2,"controls":1,"support":2,"action":1},
		"raw_score":8,"score_cap":8,"cap_reason":"riding_pose","final_score":8}`
	const v4 = `{"sample_id":"prior","rules_version":"pelican-riding-v4","observations":{"bird":"coherent","bill":"long","pouch":"sag","wheels":"pair","frame":"joined","drive":"pedal","bar":"seen","mount":"mounted","legs":"one","wing":"free"},"subscores":{"pelican":8,"bicycle":4,"controls":2,"support":4,"action":7},"raw_score":25,"score_cap":30,"cap_reason":"none","final_score":25}`
	const v5 = `{"sample_id":"prior","rules_version":"pelican-riding-v5","observations":{"bird":"coherent","bill":"long","pouch":"sag","wheels":"pair","frame":"joined","drive":"pedal","bar":"seen","mount":"mounted","legs":"dangle","wing":"grip"},"subscores":{"pelican":8,"bicycle":4,"controls":6,"support":4,"action":3},"raw_score":25,"score_cap":24,"cap_reason":"unconfirmed_pedaling","final_score":24}`
	for old, want := range map[string]channelDetectionQuality{v1: detectionQualitySuspected, v2: detectionQualitySuspected, v3: detectionQualityNormal, v4: detectionQualityNormal, v5: detectionQualitySuspected} {
		var sample ChannelDetectionSample
		require.NoError(t, json.Unmarshal([]byte(`{"vision_evidence":`+old+`}`), &sample))
		require.NotNil(t, sample.VisionEvidence)
		require.Equal(t, want, sample.VisionEvidence.quality())
		got, err := json.Marshal(sample.VisionEvidence)
		require.NoError(t, err)
		require.JSONEq(t, old, string(got))
	}
}

func TestChannelDetectionQualityEvidenceSnapshotCompatibility(t *testing.T) {
	const old = `{"samples":{"1":{"checked_at":"2026-12-16T08:00:00Z","pelican_status":"generated","review":{"status":"complete","final":"normal","source":"vision","checked_at":"2026-12-16T08:00:00Z"}}}}`
	var snapshot channelDetectionSnapshot
	require.NoError(t, json.Unmarshal([]byte(old), &snapshot))
	sample := snapshot.Samples[1]
	require.NotNil(t, sample)
	require.Nil(t, sample.VisionEvidence)
	require.Equal(t, detectionQualityNormal, sample.Review.Final)

	config := channelDetectionConfigRecord{ChannelDetectionConfig: ChannelDetectionConfig{
		VisionReviewer: &ChannelDetectionVisionConfig{AccountID: 99, Model: "vision"},
	}}
	require.True(t, sample.prepareReview(config, "prior"))
	score, err := detectionVisionQuality(t.Context(), detectionVisionOpenAI, "coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip")
	require.NoError(t, err)
	sample.finishReview(detectionReviewResult{final: score.quality(), source: detectionReviewVision, score: &score}, "")
	require.NotNil(t, sample.VisionEvidence)
	require.Equal(t, "prior", sample.VisionEvidence.SampleID)

	require.True(t, sample.prepareReview(config, "replacement"))
	require.Nil(t, sample.VisionEvidence)
	require.Nil(t, snapshot.visionSample(1, "prior"))
	require.Same(t, sample, snapshot.visionSample(1, "replacement"))
}

func TestChannelDetectionQualityBlankRequiresCurrentConfiguredJob(t *testing.T) {
	var reviewer channelDetectionVisionReviewer
	blank := `<svg><rect width="80" height="80" fill="none"/></svg>`
	configured := ChannelDetectionVisionConfig{AccountID: 99, Model: "vision"}
	for _, tt := range []struct {
		selection ChannelDetectionVisionConfig
		current   bool
		want      channelDetectionVisionFailure
	}{
		{ChannelDetectionVisionConfig{}, true, detectionVisionNotConfigured},
		{configured, false, detectionVisionInterrupted},
	} {
		quality, failure := reviewer.review(t.Context(), tt.selection, nil, blank, func(context.Context) bool { return tt.current })
		require.Zero(t, quality)
		require.Equal(t, tt.want, failure)
	}
}

func TestChannelDetectionQualityRasterRespectsPathTransformAndAspectRatio(t *testing.T) {
	imageBytes, _, err := renderDetectionPNG(context.Background(), detectionQualityReviewSVG)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(imageBytes))
	require.NoError(t, err)
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	require.Equal(t, height*2, width)
	require.LessOrEqual(t, width, 480)
	r, g, b, a := img.At(width/2, height/2).RGBA()
	require.Greater(t, r, g)
	require.Greater(t, r, b)
	require.Equal(t, uint32(65535), a)
	r, g, b, _ = img.At(width/10, height/2).RGBA()
	require.Equal(t, r, g)
	require.Equal(t, g, b)
}

func TestChannelDetectionQualityRasterRejectsExternalResourcesAndExcessiveTransform(t *testing.T) {
	for _, svg := range []string{
		`<svg><image href="https://example.com/picture.png"/></svg>`,
		`<svg><rect width="50%" height="100%"/></svg>`,
		`<svg><rect width="80" height="80" color="red" fill="currentColor"/></svg>`,
		`<svg><g transform="scale(10000)"><g transform="scale(10000)"><path d="M1 1 A1 1 0 0 1 2 2"/></g></g></svg>`,
		`<svg><g transform="scale(2)"><path stroke="#000" d="M1 1 L3 3"/></g></svg>`,
		`<svg><path stroke="#000" d="M1 1 ` + strings.Repeat("L2 3 ", 500) + `"/></svg>`,
		`<svg>` + strings.Repeat(`<g opacity=".5"><rect width="10" height="10"/></g>`, detectionRasterMaxLayers+1) + `</svg>`,
	} {
		_, _, err := renderDetectionPNG(context.Background(), svg)
		require.Error(t, err)
	}
}

func TestChannelDetectionQualityRasterOverridesInheritedPaintOpacity(t *testing.T) {
	const svg = `<svg><g fill-opacity="0" stroke-opacity="0">
<rect x="10" y="10" width="100" height="100" fill-opacity="1"/>
<line x1="20" y1="160" x2="120" y2="160" stroke="black" stroke-width="8" stroke-opacity="1"/>
<rect x="200" y="10" width="100" height="100"/>
</g></svg>`
	imageBytes, _, err := renderDetectionPNG(t.Context(), svg)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(imageBytes))
	require.NoError(t, err)
	for _, pixel := range []struct {
		x, y int
		want uint32
	}{{50, 50, 0}, {80, 160, 0}, {250, 50, 65535}} {
		r, _, _, _ := img.At(pixel.x, pixel.y).RGBA()
		require.Equal(t, pixel.want, r, "pixel at (%d,%d)", pixel.x, pixel.y)
	}
}

func TestChannelDetectionQualityRasterCompositesGroupOpacity(t *testing.T) {
	const svg = `<svg viewBox="0 0 100 100" opacity="0.5">
<g opacity="0.7"><rect width="50" height="100"/><rect x="30" width="45" height="100"/></g>
<rect x="60" width="20" height="100"/></svg>`
	imageBytes, _, err := renderDetectionPNG(context.Background(), svg)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(imageBytes))
	require.NoError(t, err)
	for _, pixel := range []struct{ x, gray int }{{15, 166}, {40, 166}, {65, 127}, {90, 255}} {
		r, g, b, a := img.At(img.Bounds().Dx()*pixel.x/100, img.Bounds().Dy()/2).RGBA()
		require.InDelta(t, pixel.gray, r>>8, 2, "x=%d", pixel.x)
		require.Equal(t, r, g)
		require.Equal(t, g, b)
		require.Equal(t, uint32(65535), a)
	}
}

func TestChannelDetectionQualityRejectsReviewerWithSchedulingRestrictions(t *testing.T) {
	selected := ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"}
	for name, restrict := range map[string]func(*Account){
		"paused": func(a *Account) { a.Schedulable = false },
		"model cooldown": func(a *Account) {
			a.Extra[modelRateLimitsKey] = map[string]any{
				"review-model": map[string]any{"rate_limit_reset_at": time.Now().Add(time.Minute).Format(time.RFC3339)},
			}
		},
		"rate limited":    func(a *Account) { a.RateLimitResetAt = new(time.Now().Add(time.Minute)) },
		"overloaded":      func(a *Account) { a.OverloadUntil = new(time.Now().Add(time.Minute)) },
		"temporary block": func(a *Account) { a.TempUnschedulableUntil = new(time.Now().Add(time.Minute)) },
		"expired":         func(a *Account) { a.ExpiresAt, a.AutoPauseOnExpired = new(time.Now().Add(-time.Minute)), true },
		"quota":           func(a *Account) { a.Extra["quota_daily_limit"] = 10 },
		"RPM":             func(a *Account) { a.Extra["base_rpm"] = 10 },
		"window cost":     func(a *Account) { a.Extra["window_cost_limit"] = 10 },
	} {
		t.Run(name, func(t *testing.T) {
			account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
				Extra: map[string]any{}, Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
			restrict(account)
			reviewer := channelDetectionVisionReviewer{
				accounts: detectionQualityTestAccounts{account: account},
				upstream: detectionRoundTripFunc(nil),
			}
			_, err := reviewer.target(context.Background(), selected, []ChannelDetectionSelection{{GroupID: 1}})
			require.ErrorIs(t, err, errDetectionVisionConfig)
		})
	}
}

func TestChannelDetectionQualityRasterAppliesSingleArgumentScaleToBothAxes(t *testing.T) {
	svg := `<svg viewBox="0 0 100 100"><g transform="translate(10 10), scale(2)"><path fill="#e32119" d="M0 0 H20 V20 H0 Z"/></g></svg>`
	imageBytes, _, err := renderDetectionPNG(context.Background(), svg)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(imageBytes))
	require.NoError(t, err)
	x, y := img.Bounds().Dx()*35/100, img.Bounds().Dy()*35/100
	r, g, b, _ := img.At(x, y).RGBA()
	require.Greater(t, r, g)
	require.Greater(t, r, b)
}

func TestChannelDetectionQualityReviewerSendsOneBoundedImageAndAcceptsOnlyEnums(t *testing.T) {
	pngBytes, _, err := renderDetectionPNG(context.Background(), detectionQualityReviewSVG)
	require.NoError(t, err)
	for _, tt := range []struct {
		name, reply, want string
	}{
		{"valid", `{"choices":[{"finish_reason":"stop","message":{"content":" coherent,long,sag,pair,joined,pedal,seen,mounted,unclear,free\n"}}]}`, "suspected"},
		{"markup", `{"choices":[{"finish_reason":"stop","message":{"content":"**normal**"}}]}`, ""},
		{"too large", strings.Repeat(" ", 65537), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				assertReviewRequest(t, r, pngBytes)
				_, _ = io.WriteString(w, tt.reply)
			}))
			defer upstream.Close()
			reviewer := channelDetectionVisionReviewer{upstream: detectionQualityTestUpstream{client: upstream.Client()}}
			result, err := reviewer.request(context.Background(), detectionVisionTarget{
				url: upstream.URL + "/v1/chat/completions", apiKey: "private-vision-key", model: "vision-only",
			}, pngBytes)
			require.Equal(t, int32(1), requests.Load())
			if tt.want == "" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tt.want, string(result.quality()))
			}
		})
	}
}

func assertReviewRequest(t *testing.T, r *http.Request, pngBytes []byte) {
	t.Helper()
	if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer private-vision-key" {
		t.Error("review request has incorrect destination or authentication")
	}
	var request map[string]any
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Error(err)
		return
	}
	messages, ok := request["messages"].([]any)
	if !ok || len(messages) != 1 || len(request) != 3 || request["model"] != "vision-only" {
		t.Errorf("unexpected review request envelope: %v", request)
		return
	}
	data, err := json.Marshal(messages)
	if err != nil || !bytes.Contains(data, []byte("data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngBytes))) ||
		!bytes.Contains(data, []byte("bird,bill,pouch,wheels,frame,drive,bar,mount,legs,wing")) ||
		!bytes.Contains(data, []byte("perch")) || !bytes.Contains(data, []byte("unclear")) || !bytes.Contains(data, []byte("missing")) ||
		bytes.Contains(data, []byte("<svg")) {
		t.Error("review message must contain scoring instructions and rasterized PNG")
	}
}

type detectionQualityTestUpstream struct{ client *http.Client }

func (u detectionQualityTestUpstream) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if !HTTPUpstreamRedirectsDisabled(r.Context()) || r.GetBody != nil || IsChannelDetectionProbe(r.Context()) {
		return nil, errDetectionVisionRequest
	}
	return u.client.Do(r)
}

func TestChannelDetectionQualityWorkerPublishesReviewAndPreservesPreview(t *testing.T) {
	const fullyObserved = `{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"}}]}`
	animatedSVG := strings.Replace(detectionWheelSVG, `<svg viewBox="0 0 100 50">`, `<svg viewBox="0 0 100 50" role="img" aria-label="Bicycle"><title>Bicycle</title>`, 1)
	animatedSVG = strings.Replace(animatedSVG, "</g>", `<animateTransform attributeName="transform" attributeType="XML" type="translate" additive="sum" from="0 0" to="2 0" dur="1s" repeatCount="indefinite"/></g>`, 1)
	for _, tt := range []struct {
		name, svg, reply, status, final, source string
		requests                                int32
		failure                                 channelDetectionVisionFailure
	}{
		{"static pelican", detectionWheelSVG, fullyObserved, "complete", "normal", "vision", 1, ""},
		{"static pelican with motion omitted", animatedSVG, fullyObserved, "complete", "normal", "vision", 1, ""},
		{"single nonwhite pixel", `<svg><rect x="479" y="359" width="1" height="1" fill="#fefefe"/></svg>`, fullyObserved, "complete", "normal", "vision", 1, ""},
		{"inherited fill overridden", `<svg><g fill-opacity="0"><rect width="80" height="80" fill-opacity="1"/></g></svg>`, fullyObserved, "complete", "normal", "vision", 1, ""},
		{"inherited stroke overridden", `<svg><g stroke-opacity="0" stroke="red"><line x2="80" y2="80" stroke-opacity="1"/></g></svg>`, fullyObserved, "complete", "normal", "vision", 1, ""},
		{"transparent group", `<svg><g opacity="0"><circle cx="50" cy="50" r="40"/></g></svg>`, "", "complete", "obvious", "structure", 0, ""},
		{"uniform color", `<svg><rect width="480" height="360" fill="#459712"/></svg>`, "", "complete", "obvious", "structure", 0, ""},
		{"unsupported geometry", `<svg><g transform="scale(2)"><path stroke="#000" d="M1 1 L3 3"/></g></svg>`, "", "review_failed", "", "", 0, detectionVisionRaster},
		{"missing bicycle", detectionQualityReviewSVG, `{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,sag,missing,broken,pedal,seen,mounted,both,grip"}}]}`, "complete", "obvious", "vision", 1, ""},
		{"invalid vision", detectionQualityReviewSVG, `{"choices":[]}`, "review_failed", "", "", 1, detectionVisionResponse},
		{"old answer", detectionQualityReviewSVG, `{"choices":[{"finish_reason":"stop","message":{"content":"normal"}}]}`, "review_failed", "", "", 1, detectionVisionResponse},
		{"v1 answer", detectionQualityReviewSVG, `{"choices":[{"finish_reason":"stop","message":{"content":"pelican,bicycle,seen,seen,mounted,pedal,reach"}}]}`, "review_failed", "", "", 1, detectionVisionResponse},
	} {
		for _, suspension := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/suspension=%t", tt.name, suspension), func(t *testing.T) {
				ctx := context.Background()
				s := newDetectionFixture(t)
				s.cfg.Groups = s.cfg.Groups[:1]
				s.cfg.SuspensionEnabled = new(suspension)
				s.cfg.AutoConfirmMissingSVG = new(true)
				s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"}
				seedDetectionLegacyVision(t, s)
				var requests atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					requests.Add(1)
					groups, err := s.PublicGroups(req.Context())
					if err != nil || len(groups) != 1 || groups[0].LatestReview == nil || groups[0].LatestReview.Status != "reviewing" {
						t.Errorf("review was not publicly reviewing during the upstream call: %v, %v", groups, err)
					}
					_, _ = io.WriteString(w, tt.reply)
				}))
				defer server.Close()
				account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
					Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
				s.vision = channelDetectionVisionReviewer{customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return func() {}, nil }), accounts: detectionQualityTestAccounts{account: account}, slots: allowDetectionQualityTestSlot, upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					req.URL.Scheme = "http"
					req.URL.Host = strings.TrimPrefix(server.URL, "http://")
					return server.Client().Do(req)
				})}
				require.NoError(t, s.Save(ctx, s.cfg))
				s.tickAndWait(ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_ = json.NewEncoder(w).Encode(gin.H{"status": "completed", "output": []gin.H{{
						"type": "message", "role": "assistant", "content": []gin.H{{"type": "output_text", "text": tt.svg}},
					}}})
				}))
				require.Equal(t, tt.requests, requests.Load())
				_, _, latest, err := s.state(ctx, true)
				require.NoError(t, err)
				require.NotNil(t, latest.Samples[1])
				require.Nil(t, latest.Samples[1].VisionJob)
				require.Equal(t, tt.failure, latest.Samples[1].VisionFailure)
				sample := latest.Samples[1]
				require.Equal(t, "generated", sample.Pelican)
				require.Empty(t, sample.Subject)
				if tt.source == "vision" {
					require.NotNil(t, sample.VisionEvidence)
					require.NotEmpty(t, sample.VisionEvidence.SampleID)
					require.Equal(t, latest.Proofs[1].SampleID, sample.VisionEvidence.SampleID)
					require.Equal(t, detectionVisionRulesVersion, sample.VisionEvidence.RulesVersion)
					require.Equal(t, tt.final, string(sample.VisionEvidence.quality()))
					if tt.final == "normal" {
						require.Equal(t, 30, sample.VisionEvidence.FinalScore)
					}
				} else {
					require.Nil(t, sample.VisionEvidence)
				}

				groups, err := s.PublicGroups(ctx)
				require.NoError(t, err)
				require.Len(t, groups, 1)
				require.NotNil(t, groups[0].Sample)
				require.Empty(t, groups[0].Sample.Subject)
				require.NotContains(t, groups[0].Sample.SVG, "<animate")
				require.NotNil(t, groups[0].LatestReview)
				require.Equal(t, tt.status, string(groups[0].LatestReview.Status))
				require.Equal(t, tt.final, string(groups[0].LatestReview.Final))
				require.Equal(t, tt.source, string(groups[0].LatestReview.Source))
				require.Equal(t, groups[0].Sample.CheckedAt, groups[0].LatestReview.CheckedAt)
				admin, err := s.AdminGroups(ctx)
				require.NoError(t, err)
				require.Len(t, admin, 1)
				require.Nil(t, admin[0].Confirmation)
				require.Empty(t, latest.Proofs[1].SuspensionRevision)
				private := []string{"vision_evidence", "observations", "subscores", "rules_version"}
				adminJSON, err := json.Marshal(admin)
				require.NoError(t, err)
				for _, field := range private {
					require.NotContains(t, string(adminJSON), field)
				}
				public, err := json.Marshal(groups)
				require.NoError(t, err)
				for _, private := range []string{"review-model", "review-only-secret", "vision_failure", "invalid_response", "account_id", "vision_evidence", "observations", "subscores", "sample_id"} {
					require.NotContains(t, string(public), private)
				}
			})
		}
	}
}

type detectionQualityTestAccounts struct {
	account *Account
	groups  map[int64][]Account
}

func (a detectionQualityTestAccounts) GetByID(_ context.Context, id int64) (*Account, error) {
	if a.account.ID == id {
		return a.account, nil
	}
	return nil, ErrAccountNotFound
}

func (a detectionQualityTestAccounts) ListByGroup(_ context.Context, groupID int64) ([]Account, error) {
	return a.groups[groupID], nil
}

type detectionRoundTripFunc func(*http.Request) (*http.Response, error)

func (d detectionRoundTripFunc) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return d(req)
}

type detectionQualitySlotFunc func(context.Context, int64, int) (*AcquireResult, error)

func (f detectionQualitySlotFunc) AcquireAccountSlot(ctx context.Context, id int64, limit int) (*AcquireResult, error) {
	return f(ctx, id, limit)
}

var allowDetectionQualityTestSlot = detectionQualitySlotFunc(func(context.Context, int64, int) (*AcquireResult, error) {
	return &AcquireResult{Acquired: true, ReleaseFunc: func() {}}, nil
})

type detectionVisionTestRateRepo struct {
	AccountRepository
	accounts            detectionQualityTestAccounts
	cooldown, threshold time.Time
}

func (r *detectionVisionTestRateRepo) GetByID(ctx context.Context, id int64) (*Account, error) {
	return r.accounts.GetByID(ctx, id)
}

func (r *detectionVisionTestRateRepo) ListByGroup(ctx context.Context, id int64) ([]Account, error) {
	return r.accounts.ListByGroup(ctx, id)
}

func (r *detectionVisionTestRateRepo) SetRateLimitedIfUnchanged(_ context.Context, _ int64, _ time.Time, _, _ *time.Time, reset time.Time) (bool, error) {
	r.cooldown = reset
	return true, nil
}

func (r *detectionVisionTestRateRepo) SetTempUnschedulable(_ context.Context, _ int64, reset time.Time, _ string) error {
	r.threshold = reset
	return nil
}

func TestChannelDetectionQualityRateLimitAndUtilizationPolicy(t *testing.T) {
	for _, tt := range []struct {
		name, response          string
		threshold, wantCooldown bool
	}{
		{name: "retry after", response: `{"error":{"message":"rate limit exceeded"}}`, wantCooldown: true},
		{name: "request-scoped capacity shedding", response: `{"error":{"code":"server_is_overloaded","message":"server is overloaded"}}`},
		{name: "utilization threshold", threshold: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
				Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
			if tt.threshold {
				account.Credentials[accountSchedulingThresholdCredentialKey] = 80
				account.Extra = map[string]any{
					"codex_7d_used_percent": 91.0,
					"codex_7d_reset_at":     time.Now().Add(time.Hour).Format(time.RFC3339),
				}
			}
			repo := &detectionVisionTestRateRepo{accounts: detectionQualityTestAccounts{account: account}}
			rateLimits := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
			rateLimits.SetSettingService(NewSettingService(&panelRateLimitSettingRepo{}, &config.Config{}))
			var sends int
			reviewer := channelDetectionVisionReviewer{
				accounts: repo, rateLimits: rateLimits, slots: allowDetectionQualityTestSlot,
				upstream: detectionRoundTripFunc(func(_ *http.Request) (*http.Response, error) {
					sends++
					return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": []string{"45"}},
						Body: io.NopCloser(strings.NewReader(tt.response))}, nil
				}),
			}
			now := time.Now()
			result, failure := reviewer.review(context.Background(), ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"},
				[]ChannelDetectionSelection{{GroupID: 1}}, detectionQualityReviewSVG, detectionTestCurrent)
			require.Empty(t, result)
			if tt.threshold {
				require.Zero(t, sends)
				require.False(t, repo.threshold.IsZero())
				require.Equal(t, detectionVisionAccount, failure)
			} else {
				require.Equal(t, 1, sends)
				require.Equal(t, detectionVisionRequest, failure)
			}
			if tt.wantCooldown {
				require.WithinDuration(t, now.Add(45*time.Second), repo.cooldown, time.Second)
			} else {
				require.True(t, repo.cooldown.IsZero())
			}
		})
	}
}

func TestChannelDetectionQualityRejectsDetectionAccountAndCopies(t *testing.T) {
	selected := ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"}
	baseAccount := Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
	for _, tt := range []struct {
		name        string
		memberships []int64
		copyKey     string
		wantError   bool
	}{
		{"member", []int64{1}, "", true},
		{"same key on other account", nil, "review-only-secret", true},
		{"different key", nil, "generation-only-secret", false},
		{"belongs to other group", []int64{2}, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			account := baseAccount
			account.GroupIDs = tt.memberships
			reviewer := channelDetectionVisionReviewer{
				accounts: detectionQualityTestAccounts{account: &account, groups: map[int64][]Account{
					1: {{ID: 22, Credentials: map[string]any{"api_key": tt.copyKey}}},
				}},
				upstream: detectionRoundTripFunc(nil),
			}
			target, err := reviewer.target(context.Background(), selected, []ChannelDetectionSelection{{GroupID: 1}})
			if tt.wantError {
				require.ErrorIs(t, err, errDetectionVisionConfig)
				require.Empty(t, target)
			} else {
				require.NoError(t, err)
				require.Equal(t, int64(99), target.accountID)
			}
		})
	}
}

func TestChannelDetectionQualityRequiresSlotAndRechecksAccount(t *testing.T) {
	for _, tt := range []struct {
		name    string
		slot    bool
		change  func(*Account)
		success bool
	}{
		{"busy", false, nil, false},
		{"credential changed", true, func(a *Account) { a.Credentials["api_key"] = "new-key" }, false},
		{"joined detection group", true, func(a *Account) { a.GroupIDs = []int64{1} }, false},
		{"unchanged", true, nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true, Concurrency: 2,
				Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
			acquired, released, sent := 0, 0, 0
			reviewer := channelDetectionVisionReviewer{
				accounts: detectionQualityTestAccounts{account: account},
				slots: detectionQualitySlotFunc(func(_ context.Context, id int64, limit int) (*AcquireResult, error) {
					acquired++
					require.Equal(t, int64(99), id)
					require.Equal(t, 2, limit)
					if !tt.slot {
						return &AcquireResult{}, nil
					}
					return &AcquireResult{Acquired: true, ReleaseFunc: func() { released++ }}, nil
				}),
				upstream: detectionRoundTripFunc(func(_ *http.Request) (*http.Response, error) {
					sent++
					if tt.change != nil {
						tt.change(account)
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"}}]}`)),
					}, nil
				}),
			}
			result, failure := reviewer.review(context.Background(), ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"},
				[]ChannelDetectionSelection{{GroupID: 1}}, detectionQualityReviewSVG, detectionTestCurrent)
			if tt.slot {
				require.Equal(t, 1, sent)
				require.Equal(t, 1, released)
			} else {
				require.Zero(t, sent)
				require.Zero(t, released)
			}
			require.Equal(t, 1, acquired)
			if tt.success {
				require.Equal(t, detectionQualityNormal, result)
				require.Empty(t, failure)
			} else {
				require.Empty(t, result)
				require.Equal(t, detectionVisionAccount, failure)
			}
		})
	}
}

func TestChannelDetectionQualityDoesNotPublishSupersededReview(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"}
	seedDetectionLegacyVision(t, s)
	account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
	entered, release := make(chan struct{}), make(chan struct{})
	s.vision = channelDetectionVisionReviewer{customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return func() {}, nil }), accounts: detectionQualityTestAccounts{account: account}, slots: allowDetectionQualityTestSlot, upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		close(entered)
		<-release
		body := `{"choices":[{"finish_reason":"stop","message":{"content":"missing,long,sag,pair,joined,pedal,seen,mounted,both,grip"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	require.NoError(t, s.Save(ctx, s.cfg))
	s.worker, s.gateway = ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeDetectionSVG(t, w) })
	_, err := s.Trigger(ctx, 1)
	require.NoError(t, err)
	t.Cleanup(s.runs.Wait)
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("visual review did not start")
	}
	s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{}
	require.NoError(t, s.Save(ctx, s.cfg))
	close(release)
	released = true
	s.runs.Wait()
	groups, err := s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.NotNil(t, groups[0].LatestReview)
	require.Equal(t, detectionReviewFailed, groups[0].LatestReview.Status)
	require.Empty(t, groups[0].LatestReview.Final)
	_, _, latest, err := s.state(ctx, true)
	require.NoError(t, err)
	require.Nil(t, latest.Samples[1].VisionEvidence)
	require.NotNil(t, groups[0].Sample)
}

func TestChannelDetectionQualityConfigChangeKeepsGeneratingRoundAndScheduleSlot(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	s.cfg.DailyAnchorTime = new("00:00")
	require.NoError(t, s.Save(ctx, s.cfg))
	_, _, snapshot, err := s.state(ctx, true)
	require.NoError(t, err)
	snapshot.ScheduleSince[1] = time.Now().Add(-48 * time.Hour)
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(mustDetectionJSON(t, snapshot))))

	s.vision = channelDetectionVisionReviewer{accounts: detectionTestVisionAccounts{}, encryptor: detectionTestVisionEncryptor{},
		customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return func() {}, nil }),
		upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			var request struct{ Model string }
			if err := json.NewDecoder(req.Body).Decode(&request); err != nil || request.Model != "new-review-model" {
				t.Errorf("invalid model in review request, got %q, error %v", request.Model, err)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"}}]}`)),
			}, nil
		})}
	entered, release := make(chan struct{}), make(chan struct{})
	s.worker, s.gateway = ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		writeDetectionSVG(t, w)
	})
	s.tick(ctx)
	t.Cleanup(s.runs.Wait)
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("scheduled generation did not start")
	}
	_, _, latest, err := s.state(ctx, true)
	require.NoError(t, err)
	slot := latest.LastSlot[1]
	require.False(t, slot.IsZero())
	s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Model: "new-review-model"}
	s.cfg.VisionAPIKey = "review-only-secret"
	require.NoError(t, s.Save(ctx, s.cfg))
	close(release)
	released = true
	s.runs.Wait()

	_, _, latest, err = s.state(ctx, true)
	require.NoError(t, err)
	require.Equal(t, slot, latest.LastSlot[1])
	require.NotNil(t, latest.Samples[1])
	require.NotNil(t, latest.Samples[1].Review)
	require.Equal(t, detectionQualityNormal, latest.Samples[1].Review.Final)
	require.Equal(t, detectionReviewVision, latest.Samples[1].Review.Source)
}

func seedDetectionLegacyVision(t *testing.T, s *detectionFixture) {
	t.Helper()
	stored := ChannelDetectionConfig{IntervalMinutes: 60, VisionReviewer: s.cfg.VisionReviewer}
	require.NoError(t, s.storage.Set(t.Context(), SettingKeyChannelDetectionConfig, string(mustDetectionJSON(t, stored))))
}
