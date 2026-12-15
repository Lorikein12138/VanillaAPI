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
	"golang.org/x/image/colornames"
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
	detectionPathCommands       = regexp.MustCompile(`[MmZzLlHhVvCcSsQqTtAa]`)
	detectionTransformOperation = regexp.MustCompile(`([A-Za-z]+)\(([^)]*)\)`)
	errDetectionRaster          = errors.New("SVG cannot be rasterized safely for review")
)

func classifyDetectionStructure(svg string) channelDetectionQuality {
	input := xml.NewDecoder(strings.NewReader(svg))
	var commands, curves, coordinates, definitions int
	lines := make(map[[4]int]struct{})
	styles := []detectionLineStyle{{opacity: 1, strokeOpacity: 1, strokeWidth: 1, transform: rasterx.Identity, validTransform: true}}
	viewBox := [4]float64{}
	for {
		token, err := input.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return detectionQualitySuspected
		}
		switch element := token.(type) {
		case xml.StartElement:
			style := styles[len(styles)-1].apply(element.Attr)
			styles = append(styles, style)
			switch element.Name.Local {
			case "svg":
				for _, attr := range element.Attr {
					if attr.Name.Local == "viewBox" {
						for i, value := range detectionSVGNum.FindAllString(attr.Value, len(viewBox)) {
							viewBox[i], _ = strconv.ParseFloat(value, 64)
						}
					}
				}
			case "defs":
				definitions++
			case "line":
				if definitions == 0 {
					if line, visible := style.visibleLine(element.Attr, viewBox); visible {
						lines[line] = struct{}{}
					}
				}
			case "path":
				if definitions != 0 {
					continue
				}
				for _, attr := range element.Attr {
					if attr.Name.Local == "d" {
						coordinates += len(detectionSVGNum.FindAllString(attr.Value, -1))
						for _, command := range detectionPathCommands.FindAllString(attr.Value, -1) {
							commands++
							if strings.Contains("CcSsQqTtAa", command) {
								curves++
							}
						}
					}
				}
			}
		case xml.EndElement:
			styles = styles[:len(styles)-1]
			if element.Name.Local == "defs" {
				definitions--
			}
		}
	}
	switch {
	// The development replay found visibly crude combinations of sparse
	// path detail and many individually drawn lines. Conflicting signals,
	// including a short SVG with no such lines, still get visual review.
	case commands <= 75 && coordinates <= 190 && len(lines) >= 8:
		return detectionQualityObvious
	case commands >= 98 && curves >= 15 && len(lines) == 0:
		return detectionQualityNormal
	default:
		return detectionQualitySuspected
	}
}

type detectionLineStyle struct {
	opacity, strokeOpacity, strokeWidth float64
	stroke                              bool
	transform                           rasterx.Matrix2D
	validTransform                      bool
}

func (style detectionLineStyle) apply(attributes []xml.Attr) detectionLineStyle {
	for _, attr := range attributes {
		switch attr.Name.Local {
		case "stroke":
			style.stroke = visibleDetectionStroke(attr.Value)
		case "opacity":
			style.opacity *= detectionSVGOpacity(attr.Value)
		case "stroke-opacity":
			style.strokeOpacity = detectionSVGOpacity(attr.Value)
		case "stroke-width":
			style.strokeWidth, _ = strconv.ParseFloat(attr.Value, 64)
		case "transform":
			m, valid := detectionRasterTransform(attr.Value)
			style.transform = style.transform.Mult(m)
			style.validTransform = style.validTransform && valid && boundedDetectionMatrix(style.transform)
		}
	}
	return style
}

func visibleDetectionStroke(value string) bool {
	if value, hex := strings.CutPrefix(value, "#"); hex {
		switch len(value) {
		case 3, 6:
			return true
		case 4:
			return value[3] != '0'
		case 8:
			return value[6:] != "00"
		default:
			return false
		}
	}
	// Only use recognized opaque paints as evidence. An uncertain paint still
	// goes through visual review if other evidence is insufficient.
	return colornames.Map[strings.ToLower(value)].A > 0
}

func detectionSVGOpacity(value string) float64 {
	number, percent := strings.CutSuffix(value, "%")
	opacity, _ := strconv.ParseFloat(number, 64)
	if percent {
		opacity /= 100
	}
	return math.Min(1, math.Max(0, opacity))
}

func (style detectionLineStyle) visibleLine(attributes []xml.Attr, viewBox [4]float64) ([4]int, bool) {
	if !style.stroke || !style.validTransform || style.opacity*style.strokeOpacity < 0.05 || style.strokeWidth <= 0 {
		return [4]int{}, false
	}
	var x1, y1, x2, y2 float64
	for _, attr := range attributes {
		var coordinate *float64
		switch attr.Name.Local {
		case "x1":
			coordinate = &x1
		case "y1":
			coordinate = &y1
		case "x2":
			coordinate = &x2
		case "y2":
			coordinate = &y2
		default:
			continue
		}
		value, err := strconv.ParseFloat(attr.Value, 64)
		if err != nil {
			return [4]int{}, false
		}
		*coordinate = value
	}
	x1, y1 = style.transform.Transform(x1, y1)
	x2, y2 = style.transform.Transform(x2, y2)
	return detectionViewportLine(x1-viewBox[0], y1-viewBox[1], x2-viewBox[0], y2-viewBox[1], viewBox[2], viewBox[3])
}

func detectionViewportLine(x1, y1, x2, y2, width, height float64) ([4]int, bool) {
	if width <= 0 || height <= 0 {
		return [4]int{}, false
	}
	dx, dy := x2-x1, y2-y1
	// Clip the centerline to the review viewport before counting visible
	// pixels. Coordinates outside the viewport cannot add visible length.
	start, end := 0.0, 1.0
	for _, axis := range [][3]float64{{x1, dx, width}, {y1, dy, height}} {
		origin, delta, extent := axis[0], axis[1], axis[2]
		if delta == 0 {
			if origin < 0 || origin > extent {
				return [4]int{}, false
			}
			continue
		}
		a, b := -origin/delta, (extent-origin)/delta
		start = math.Max(start, math.Min(a, b))
		end = math.Min(end, math.Max(a, b))
	}
	scale := float64(detectionReviewImageSize) / math.Max(width, height)
	if end <= start || math.Hypot(dx, dy)*(end-start)*scale < 1 {
		return [4]int{}, false
	}
	// Use the same subpixel precision as the renderer and canonicalize the
	// direction for coincident lines with reversed endpoint order.
	point := func(v float64) int { return int(math.Round(v * scale * 64)) }
	x0, y0 := point(x1+dx*start), point(y1+dy*start)
	xn, yn := point(x1+dx*end), point(y1+dy*end)
	if x0 > xn || (x0 == xn && y0 > yn) {
		x0, y0, xn, yn = xn, yn, x0, y0
	}
	return [4]int{x0, y0, xn, yn}, true
}

func (latest channelDetectionSnapshot) groupReview(id int64, preview *ChannelDetectionSample, active ChannelDetectionActiveLeases) (*ChannelDetectionReview, channelDetectionVisionFailure) {
	run := latest.RunningByGroup[id]
	if run.Owner != "" {
		held := active.Groups[id] == run.Owner || active.LegacyOwner == run.Owner
		switch {
		case run.ReviewStartedAt != nil && held:
			return &ChannelDetectionReview{CheckedAt: *run.ReviewStartedAt, Status: detectionReviewPending}, ""
		case run.ReviewStartedAt != nil:
			return &ChannelDetectionReview{CheckedAt: *run.ReviewStartedAt, Status: detectionReviewFailed}, detectionVisionInterrupted
		case held:
			return &ChannelDetectionReview{CheckedAt: latest.AttemptedAt[id], Status: detectionReviewRunning}, ""
		case !latest.AttemptedAt[id].IsZero():
			return &ChannelDetectionReview{CheckedAt: latest.AttemptedAt[id], Status: detectionReviewDetectionFailed}, ""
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

func renderDetectionPNG(ctx context.Context, input string) (result []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	svg := sanitizeDetectionSVG(input)
	if svg == "" {
		return nil, errDetectionRaster
	}
	svg, steps, pathCount, err := prepareDetectionRasterInput(svg)
	if err != nil {
		return nil, errDetectionRaster
	}
	// The rendering library uses fixed-point arithmetic. Treat an unexpected
	// parser or drawing panic as a failed review while keeping the SVG preview.
	defer func() {
		if recover() != nil {
			result, err = nil, errDetectionRaster
		}
	}()
	icon, err := oksvg.ReadIconStream(strings.NewReader(svg), oksvg.StrictErrorMode)
	if err != nil || pathCount == 0 || len(icon.SVGPaths) != pathCount {
		return nil, errDetectionRaster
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
			return nil, err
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
				return nil, errDetectionRaster
			}
			path.LineWidth *= scale
			path.DrawTransformed(layers[len(layers)-1].raster, 1, icon.Transform)
		}
	}
	var data bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&data, img); err != nil || data.Len() > detectionReviewImageMaxBytes {
		return nil, errDetectionRaster
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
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
	kind   detectionRasterStepKind
	matrix rasterx.Matrix2D
	alpha  uint8
}

func prepareDetectionRasterInput(svg string) (string, []detectionRasterStep, int, error) {
	decoder := xml.NewDecoder(strings.NewReader(svg))
	var output strings.Builder
	writer := xml.NewEncoder(&output)
	type drawingState struct {
		matrix rasterx.Matrix2D
		stroke bool
		layer  bool
	}
	states := []drawingState{{matrix: rasterx.Identity}}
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
			case "defs", "linearGradient", "radialGradient", "stop":
				// The pinned renderer can misplace transformed gradients,
				// and gradient stops multiply the per-pixel work.
				return "", nil, 0, errDetectionRaster
			}
			state := states[len(states)-1]
			state.layer = false
			group := element.Name.Local == "g" || element.Name.Local == "svg"
			groupOpacity := -1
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
				case "opacity":
					if group {
						groupOpacity = i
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
				steps = append(steps, detectionRasterStep{kind: detectionRasterDraw, matrix: state.matrix})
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
