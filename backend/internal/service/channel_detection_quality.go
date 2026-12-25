package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

type channelDetectionQuality string
type channelDetectionReviewStatus string
type channelDetectionReviewSource string
type channelDetectionVisionFailure string

const (
	detectionQualityNormal    channelDetectionQuality = "normal"
	detectionQualitySuspected channelDetectionQuality = "suspected"
	detectionQualityObvious   channelDetectionQuality = "obvious"

	detectionReviewRunning         channelDetectionReviewStatus = "running"
	detectionReviewReviewing       channelDetectionReviewStatus = "reviewing"
	detectionReviewPending         channelDetectionReviewStatus = "pending"
	detectionReviewComplete        channelDetectionReviewStatus = "complete"
	detectionReviewFailed          channelDetectionReviewStatus = "review_failed"
	detectionReviewDetectionFailed channelDetectionReviewStatus = "detection_failed"
	detectionReviewUnreviewed      channelDetectionReviewStatus = "unreviewed"

	detectionReviewStructure channelDetectionReviewSource = "structure"
	detectionReviewVision    channelDetectionReviewSource = "vision"
	detectionReviewManual    channelDetectionReviewSource = "manual"

	detectionVisionNotConfigured channelDetectionVisionFailure = "not_configured"
	detectionVisionAccount       channelDetectionVisionFailure = "account_unavailable"
	detectionVisionRaster        channelDetectionVisionFailure = "raster_failed"
	detectionVisionRequest       channelDetectionVisionFailure = "upstream_failed"
	detectionVisionResponse      channelDetectionVisionFailure = "invalid_response"
	detectionVisionTimeout       channelDetectionVisionFailure = "timeout"
	detectionVisionInterrupted   channelDetectionVisionFailure = "interrupted"
	detectionVisionTransient     channelDetectionVisionFailure = "transient"
	detectionVisionBusy          channelDetectionVisionFailure = "busy"

	detectionReviewImageSize     = 480
	detectionReviewImageMaxBytes = 768 << 10
)

// ChannelDetectionReview describes only the current sample or attempt.
// The separately stored preview can be from an earlier successful generation.
type ChannelDetectionReview struct {
	CheckedAt time.Time                    `json:"checked_at"`
	Status    channelDetectionReviewStatus `json:"status"`
	Final     channelDetectionQuality      `json:"final,omitempty"`
	Source    channelDetectionReviewSource `json:"source,omitempty"`
}

var (
	detectionTransformOperation = regexp.MustCompile(`([A-Za-z]+)\(([^)]*)\)`)
	errDetectionRaster          = errors.New("SVG cannot be rasterized safely for review")
)

func detectionSVGOpacity(value string) float64 {
	number, percent := strings.CutSuffix(value, "%")
	opacity, _ := strconv.ParseFloat(number, 64)
	if percent {
		opacity /= 100
	}
	return math.Min(1, math.Max(0, opacity))
}

func (latest channelDetectionSnapshot) groupReview(id int64, preview *ChannelDetectionSample, active ChannelDetectionActiveLeases) (*ChannelDetectionReview, channelDetectionVisionFailure) {
	run := latest.RunningByGroup[id]
	if run.Owner != "" {
		held := active.Groups[id] == run.Owner || active.LegacyOwner == run.Owner
		started := latest.AttemptedAt[id]
		if run.PublicStartedAt != nil {
			started = *run.PublicStartedAt
		}
		switch {
		case run.ReviewStartedAt != nil && held:
			return &ChannelDetectionReview{CheckedAt: *run.ReviewStartedAt, Status: detectionReviewPending}, ""
		case run.ReviewStartedAt != nil:
			return &ChannelDetectionReview{CheckedAt: *run.ReviewStartedAt, Status: detectionReviewFailed}, detectionVisionInterrupted
		case held:
			return &ChannelDetectionReview{CheckedAt: started, Status: detectionReviewRunning}, ""
		default:
			// A lost generation lease carries no verdict, even for legacy
			// markers with no start time. Never reuse the previous verdict.
			return &ChannelDetectionReview{CheckedAt: started, Status: detectionReviewDetectionFailed}, ""
		}
	}
	if latest.NoSend[id] && !latest.AttemptedAt[id].IsZero() &&
		(latest.Samples[id] == nil || latest.Samples[id].Review == nil) {
		return &ChannelDetectionReview{CheckedAt: latest.AttemptedAt[id], Status: detectionReviewDetectionFailed}, ""
	}
	if sample := latest.Samples[id]; sample != nil {
		if sample.Review != nil {
			return sample.Review, sample.VisionFailure
		}
		if sample.Pelican == "error" || sample.Pelican == "untested" {
			return &ChannelDetectionReview{CheckedAt: sample.CheckedAt, Status: detectionReviewDetectionFailed}, ""
		}
		return &ChannelDetectionReview{CheckedAt: sample.CheckedAt, Status: detectionReviewUnreviewed}, ""
	}
	if preview != nil {
		return &ChannelDetectionReview{CheckedAt: preview.CheckedAt, Status: detectionReviewUnreviewed}, ""
	}
	return nil, ""
}

func renderDetectionPNG(ctx context.Context, input string) (result []byte, uniform bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	svg := sanitizeDetectionSVG(input)
	if svg == "" {
		return nil, false, errDetectionRaster
	}
	animated := strings.Contains(svg, "<animate") || strings.Contains(svg, "@keyframes")
	if strings.Contains(svg, "<style>") || animated || strings.Contains(svg, " style=") {
		svg = detectionStaticSVG(svg)
	}
	// The rendering library uses fixed-point arithmetic. Treat an unexpected
	// parser or drawing panic as a failed review while keeping the SVG preview.
	defer func() {
		if recover() != nil {
			result, uniform, err = nil, false, errDetectionRaster
		}
	}()
	if strings.Contains(svg, "<use ") || strings.Contains(svg, "url(#") || strings.Contains(svg, "<linearGradient") || strings.Contains(svg, "<radialGradient") {
		img, err := renderDetectionResources(svg)
		if err != nil {
			return nil, false, errDetectionRaster
		}
		return encodeDetectionReview(ctx, img, animated)
	}
	svg, steps, pathCount, err := prepareDetectionRasterInput(svg)
	if err != nil {
		return nil, false, errDetectionRaster
	}
	icon, err := oksvg.ReadIconStream(strings.NewReader(svg), oksvg.StrictErrorMode)
	if err != nil || pathCount == 0 || len(icon.SVGPaths) != pathCount {
		return nil, false, errDetectionRaster
	}
	box := icon.ViewBox
	scale := float64(detectionReviewImageSize) / math.Max(box.W, box.H)
	width := min(detectionReviewImageSize, max(1, int(math.Ceil(box.W*scale))))
	height := min(detectionReviewImageSize, max(1, int(math.Ceil(box.H*scale))))
	icon.Transform = rasterx.Identity.Scale(scale, scale).Translate(-box.X, -box.Y)

	bounds := image.Rect(0, 0, width, height)
	type layer struct {
		image  *image.RGBA
		raster *rasterx.Dasher
		alpha  color.Alpha
	}
	newLayer := func(alpha uint8) layer {
		img := image.NewRGBA(bounds)
		scanner := rasterx.NewScannerGV(width, height, img, bounds)
		return layer{img, rasterx.NewDasher(width, height, scanner), color.Alpha{A: alpha}}
	}
	layers := []layer{newLayer(255)}
	img := layers[0].image
	draw.Draw(img, bounds, image.NewUniform(color.White), image.Point{}, draw.Src)
	// Check both the decoded geometry (including accumulated relative path
	// coordinates) and the review deadline before rasterizing each shape.
	index := 0
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		switch step.kind {
		case detectionRasterBeginLayer:
			layers = append(layers, newLayer(step.alpha))
		case detectionRasterEndLayer:
			child := layers[len(layers)-1]
			layers[len(layers)-1] = layer{}
			layers = layers[:len(layers)-1]
			draw.DrawMask(layers[len(layers)-1].image, bounds, child.image, image.Point{}, image.NewUniform(child.alpha), image.Point{}, draw.Over)
		case detectionRasterDraw:
			path := icon.SVGPaths[index]
			index++
			screen := icon.Transform.Mult(step.matrix)
			if !boundedDetectionPath(path.Path, screen) || path.LineWidth*scale > 128 {
				return nil, false, errDetectionRaster
			}
			// oksvg multiplies inherited paint opacity by each override.
			// SVG inherits the nearest value, independently of group compositing.
			path.FillOpacity, path.LineOpacity = step.fillOpacity, step.strokeOpacity
			path.LineWidth *= scale
			path.DrawTransformed(layers[len(layers)-1].raster, 1, icon.Transform)
		}
	}
	return encodeDetectionReview(ctx, img, animated)
}

func encodeDetectionReview(ctx context.Context, img *image.RGBA, animated bool) ([]byte, bool, error) {
	// The root is a tightly packed, non-empty RGBA image on a white base.
	// Compare adjacent pixels across every row, including the last pixel.
	uniform := bytes.Equal(img.Pix[4:], img.Pix[:len(img.Pix)-4])
	if animated && uniform {
		// A blank base pose cannot establish that an animation is empty.
		return nil, false, errDetectionRaster
	}
	var data bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&data, img); err != nil || data.Len() > detectionReviewImageMaxBytes {
		return nil, false, errDetectionRaster
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	return data.Bytes(), uniform, nil
}

func boundedDetectionPath(path rasterx.Path, matrix rasterx.Matrix2D) bool {
	// Cap the compiled shape and its screen-space control points. Source
	// coordinate limits alone miss long runs of relative path commands and
	// magnification by the viewBox or inherited transforms.
	if len(path) > 1200 {
		return false
	}
	for len(path) > 0 {
		var count int
		switch rasterx.PathCommand(path[0]) {
		case rasterx.PathMoveTo, rasterx.PathLineTo:
			count = 2
		case rasterx.PathQuadTo:
			count = 4
		case rasterx.PathCubicTo:
			count = 6
		case rasterx.PathClose:
		default:
			return false
		}
		if len(path) <= count {
			return false
		}
		for i := 1; i <= count; i += 2 {
			x, y := matrix.Transform(float64(path[i])/64, float64(path[i+1])/64)
			if math.Abs(x) > 4096 || math.Abs(y) > 4096 {
				return false
			}
		}
		path = path[count+1:]
	}
	return true
}

type detectionRasterStepKind uint8

const (
	detectionRasterDraw detectionRasterStepKind = iota
	detectionRasterBeginLayer
	detectionRasterEndLayer
	detectionRasterMaxLayers = 24
)

type detectionRasterStep struct {
	kind                       detectionRasterStepKind
	matrix                     rasterx.Matrix2D
	alpha                      uint8
	fillOpacity, strokeOpacity float64
}

func prepareDetectionRasterInput(svg string) (string, []detectionRasterStep, int, error) {
	decoder := xml.NewDecoder(strings.NewReader(svg))
	var output strings.Builder
	writer := xml.NewEncoder(&output)
	type drawingState struct {
		matrix                     rasterx.Matrix2D
		stroke                     bool
		layer                      bool
		fillOpacity, strokeOpacity float64
	}
	states := []drawingState{{matrix: rasterx.Identity, fillOpacity: 1, strokeOpacity: 1}}
	var steps []detectionRasterStep
	coordinates, pathCount, layerCount := 0, 0, 0
	for {
		token, err := decoder.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, 0, errDetectionRaster
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "defs":
				// Styles and decorative shadows have already been consumed.
				// Never flatten hidden shapes from a non-empty definition.
				next, err := decoder.RawToken()
				if end, ok := next.(xml.EndElement); err != nil || !ok || end.Name != element.Name {
					return "", nil, 0, errDetectionRaster
				}
				continue
			case "linearGradient", "radialGradient", "stop":
				// The pinned renderer can misplace transformed gradients,
				// and gradient stops multiply the per-pixel work.
				return "", nil, 0, errDetectionRaster
			}
			state := states[len(states)-1]
			state.layer = false
			group := element.Name.Local == "g" || element.Name.Local == "svg"
			groupOpacity := -1
			opacity := 1.0
			for i := range element.Attr {
				attr := &element.Attr[i]
				switch attr.Name.Local {
				case "d", "points":
					count := len(detectionSVGNum.FindAllString(attr.Value, 801))
					coordinates += count
					if count > 800 || coordinates > 6000 {
						return "", nil, 0, errDetectionRaster
					}
				case "fill", "stroke":
					if strings.HasPrefix(attr.Value, "url(") {
						return "", nil, 0, errDetectionRaster
					}
					if attr.Name.Local == "stroke" {
						state.stroke = attr.Value != "none" && attr.Value != "transparent"
					}
				case "transform":
					local, ok := detectionRasterTransform(attr.Value)
					if !ok {
						return "", nil, 0, errDetectionRaster
					}
					state.matrix = state.matrix.Mult(local)
					// Canonicalize the transform list so single-argument scale
					// and comma-separated operations retain SVG semantics.
					values := []float64{local.A, local.B, local.C, local.D, local.E, local.F}
					components := make([]string, len(values))
					for i, value := range values {
						components[i] = strconv.FormatFloat(value, 'f', 9, 64)
					}
					attr.Value = "matrix(" + strings.Join(components, " ") + ")"
				case "stroke-dasharray":
					// Tiny or degenerate dash lengths amplify raster work
					// without affecting the separately retained preview.
					return "", nil, 0, errDetectionRaster
				case "fill-rule":
					if attr.Value == "evenodd" {
						// ScannerGV draws only the nonzero winding rule.
						return "", nil, 0, errDetectionRaster
					}
				case "fill-opacity":
					state.fillOpacity = detectionSVGOpacity(attr.Value)
				case "stroke-opacity":
					state.strokeOpacity = detectionSVGOpacity(attr.Value)
				case "opacity":
					if group {
						groupOpacity = i
					} else {
						opacity = detectionSVGOpacity(attr.Value)
					}
				case "stroke-width", "stroke-miterlimit":
					value, err := strconv.ParseFloat(attr.Value, 64)
					if err != nil || value > 64 {
						return "", nil, 0, errDetectionRaster
					}
				}
			}
			if groupOpacity >= 0 {
				opacity := detectionSVGOpacity(element.Attr[groupOpacity].Value)
				element.Attr = slices.Delete(element.Attr, groupOpacity, groupOpacity+1)
				if opacity < 1 {
					// Blend once after drawing all children, including overlaps.
					layerCount++
					if layerCount > detectionRasterMaxLayers {
						return "", nil, 0, errDetectionRaster
					}
					state.layer = true
					steps = append(steps, detectionRasterStep{kind: detectionRasterBeginLayer, alpha: uint8(math.Round(opacity * 255))})
				}
			}
			if !boundedDetectionMatrix(state.matrix) {
				return "", nil, 0, errDetectionRaster
			}
			switch element.Name.Local {
			case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
				if pathCount >= 150 || (state.stroke && !detectionPreservesStroke(state.matrix)) {
					return "", nil, 0, errDetectionRaster
				}
				pathCount++
				steps = append(steps, detectionRasterStep{
					kind: detectionRasterDraw, matrix: state.matrix,
					fillOpacity: state.fillOpacity * opacity, strokeOpacity: state.strokeOpacity * opacity,
				})
			}
			states = append(states, state)
			token = element
		case xml.EndElement:
			if states[len(states)-1].layer {
				steps = append(steps, detectionRasterStep{kind: detectionRasterEndLayer})
			}
			states = states[:len(states)-1]
		}
		if err := writer.EncodeToken(token); err != nil {
			return "", nil, 0, errDetectionRaster
		}
	}
	if err := writer.Flush(); err != nil {
		return "", nil, 0, errDetectionRaster
	}
	return output.String(), steps, pathCount, nil
}

func detectionPreservesStroke(m rasterx.Matrix2D) bool {
	// With this renderer a transform moves path points without transforming
	// the stroke pen. Translation, rotation and reflection preserve the pen.
	const tolerance = 1e-6
	return math.Abs(math.Hypot(m.A, m.B)-1) <= tolerance &&
		math.Abs(math.Hypot(m.C, m.D)-1) <= tolerance &&
		math.Abs(m.A*m.C+m.B*m.D) <= tolerance
}

func detectionRasterTransform(value string) (rasterx.Matrix2D, bool) {
	matrix := rasterx.Identity
	for _, operation := range detectionTransformOperation.FindAllStringSubmatch(value, -1) {
		raw := detectionSVGNum.FindAllString(operation[2], -1)
		values := make([]float64, len(raw))
		for i, part := range raw {
			values[i], _ = strconv.ParseFloat(part, 64)
		}
		switch operation[1] {
		case "matrix":
			if len(values) != 6 {
				return matrix, false
			}
			matrix = matrix.Mult(rasterx.Matrix2D{A: values[0], B: values[1], C: values[2], D: values[3], E: values[4], F: values[5]})
		case "translate":
			switch len(values) {
			case 1:
				matrix = matrix.Translate(values[0], 0)
			case 2:
				matrix = matrix.Translate(values[0], values[1])
			default:
				return matrix, false
			}
		case "scale":
			switch len(values) {
			case 1:
				matrix = matrix.Scale(values[0], values[0])
			case 2:
				matrix = matrix.Scale(values[0], values[1])
			default:
				return matrix, false
			}
		case "rotate":
			switch len(values) {
			case 1:
				matrix = matrix.Rotate(values[0] * math.Pi / 180)
			case 3:
				matrix = matrix.Translate(values[1], values[2]).Rotate(values[0]*math.Pi/180).Translate(-values[1], -values[2])
			default:
				return matrix, false
			}
		case "skewX":
			if len(values) != 1 {
				return matrix, false
			}
			matrix = matrix.SkewX(values[0] * math.Pi / 180)
		case "skewY":
			if len(values) != 1 {
				return matrix, false
			}
			matrix = matrix.SkewY(values[0] * math.Pi / 180)
		}
		if !boundedDetectionMatrix(matrix) {
			return matrix, false
		}
	}
	return matrix, true
}

func boundedDetectionMatrix(m rasterx.Matrix2D) bool {
	return math.Abs(m.A) <= 8 && math.Abs(m.B) <= 8 && math.Abs(m.C) <= 8 && math.Abs(m.D) <= 8 &&
		math.Abs(m.E) <= 8192 && math.Abs(m.F) <= 8192
}
