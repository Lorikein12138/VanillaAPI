package service

import (
	"encoding/xml"
	"image"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"

	raster "github.com/xo/okage/svg"
)

// Normalize legacy xlink references before encoding the standalone SVG. Only
// same-document fragments on specific elements have reference semantics.
func detectionResourceAttributes(node xml.StartElement, d *detectionSVGDecorations, parent string) ([]xml.Attr, bool) {
	tag := node.Name.Local
	var plain, resource []xml.Attr
	seen := map[string]bool{}
	if len(node.Attr) > 40 {
		return nil, false
	}
	for _, a := range node.Attr {
		k, v := a.Name.Local, strings.TrimSpace(a.Value)
		if seen[k] {
			return nil, false
		}
		seen[k] = true
		if strings.HasPrefix(tag, "fe") {
			if !validDetectionFilterAttribute(tag, k, v) {
				return nil, false
			}
			resource = append(resource, xml.Attr{Name: xml.Name{Local: k}, Value: v})
			continue
		}
		if (a.Name.Space == "xmlns" && k == "xlink" && v == "http://www.w3.org/1999/xlink") || (k == "xmlns" && v == detectionSVGNamespace) {
			continue
		}
		if a.Name.Space != "" && !(k == "href" && (a.Name.Space == "http://www.w3.org/1999/xlink" || a.Name.Space == "xlink")) {
			return nil, false
		}
		var ok bool
		switch k {
		case "href":
			ok = (tag == "use" || tag == "linearGradient" || tag == "radialGradient") && strings.HasPrefix(v, "#") && detectionSVGID.MatchString(v[1:])
		case "mask", "clip-path", "marker-start", "marker-end", "marker-mid":
			ok = v == "none" || v != "" && detectionCSSLocalURL.FindString(v) == v
		case "patternUnits", "patternContentUnits", "clipPathUnits", "maskUnits", "maskContentUnits":
			ok = validDetectionSVGAttribute("gradientUnits", v)
		case "filterUnits", "primitiveUnits":
			ok = v == "userSpaceOnUse" || v == "objectBoundingBox"
		case "patternTransform":
			ok = validDetectionSVGAttribute("transform", v)
		case "markerUnits":
			ok = v == "strokeWidth" || v == "userSpaceOnUse"
		case "orient":
			ok = v == "auto" || v == "auto-start-reverse" || validDetectionSVGAttribute("x", v)
		case "markerWidth", "markerHeight", "refX", "refY":
			ok = validDetectionSVGAttribute("x", v)
		case "clip-rule":
			ok = validDetectionSVGAttribute("fill-rule", v)
		case "mask-type":
			ok = v == "alpha" || v == "luminance"
		default:
			plain = append(plain, a)
			continue
		}
		if !ok {
			return nil, false
		}
		resource = append(resource, xml.Attr{Name: xml.Name{Local: k}, Value: v})
	}
	if strings.HasPrefix(tag, "fe") && !validDetectionFilterPlacement(tag, parent) {
		return nil, false
	}
	if tag == "use" && !seen["href"] {
		return nil, false
	}
	attrs, ok := detectionSVGAttributes(plain, tag == "svg", d)
	return append(attrs, resource...), ok
}

func validDetectionFilterPlacement(tag, parent string) bool {
	switch parent {
	case "filter":
		switch tag {
		case "feBlend", "feColorMatrix", "feComponentTransfer", "feComposite", "feConvolveMatrix", "feDiffuseLighting", "feDisplacementMap", "feDropShadow", "feFlood", "feGaussianBlur", "feMerge", "feMorphology", "feOffset", "feSpecularLighting", "feTile", "feTurbulence":
			return true
		}
	case "feComponentTransfer":
		return tag == "feFuncA" || tag == "feFuncB" || tag == "feFuncG" || tag == "feFuncR"
	case "feMerge":
		return tag == "feMergeNode"
	case "feDiffuseLighting", "feSpecularLighting":
		return tag == "feDistantLight" || tag == "fePointLight" || tag == "feSpotLight"
	}
	return false
}

func validDetectionFilterAttribute(tag, key, value string) bool {
	if key == "color-interpolation-filters" {
		return value == "auto" || value == "sRGB" || value == "linearRGB"
	}
	if key == "result" {
		return detectionSVGID.MatchString(value)
	}
	if key == "in" || key == "in2" {
		return value == "SourceGraphic" || value == "SourceAlpha" || value == "BackgroundImage" || value == "BackgroundAlpha" || value == "FillPaint" || value == "StrokePaint" || detectionSVGID.MatchString(value)
	}
	if key == "flood-color" || key == "lighting-color" {
		return validDetectionSVGAttribute("fill", value)
	}
	if key == "type" {
		switch tag {
		case "feColorMatrix":
			return value == "matrix" || value == "saturate" || value == "hueRotate" || value == "luminanceToAlpha"
		case "feFuncA", "feFuncB", "feFuncG", "feFuncR":
			return value == "identity" || value == "table" || value == "discrete" || value == "linear" || value == "gamma"
		}
	}
	if key == "mode" {
		return value == "normal" || value == "multiply" || value == "screen" || value == "darken" || value == "lighten"
	}
	if key == "operator" {
		return value == "over" || value == "in" || value == "out" || value == "atop" || value == "xor" || value == "arithmetic" || value == "erode" || value == "dilate"
	}
	if key == "edgeMode" {
		return value == "duplicate" || value == "wrap" || value == "none"
	}
	if key == "stitchTiles" {
		return value == "noStitch" || value == "stitch"
	}
	if key == "preserveAlpha" {
		return value == "true" || value == "false"
	}
	if key == "targetX" || key == "targetY" {
		return validDetectionSVGAttribute("x", value)
	}
	if key == "numOctaves" {
		n, err := strconv.Atoi(value)
		return err == nil && n >= 1 && n <= 8
	}
	if key == "stdDeviation" || key == "radius" {
		parts := strings.Fields(strings.ReplaceAll(value, ",", " "))
		if len(parts) < 1 || len(parts) > 2 {
			return false
		}
		for _, part := range parts {
			n, err := strconv.ParseFloat(part, 64)
			if err != nil || !detectionSVGSingle.MatchString(part) || n < 0 || n > 64 {
				return false
			}
		}
		return true
	}
	if key == "baseFrequency" || key == "kernelUnitLength" || key == "order" || key == "kernelMatrix" || key == "values" || key == "tableValues" || key == "keySplines" || key == "keyTimes" {
		if len(value) > 512 || !detectionSVGList.MatchString(value) {
			return false
		}
		return detectionSVGNumbersBounded(value)
	}
	if key == "flood-opacity" || key == "opacity" {
		return validDetectionSVGAttribute("opacity", value)
	}
	if key == "dx" || key == "dy" || key == "scale" || key == "seed" || key == "slope" || key == "intercept" || key == "amplitude" || key == "exponent" || key == "k1" || key == "k2" || key == "k3" || key == "k4" || key == "divisor" || key == "bias" || key == "azimuth" || key == "elevation" || key == "diffuseConstant" || key == "specularConstant" || key == "specularExponent" || key == "surfaceScale" || key == "pointsAtX" || key == "pointsAtY" || key == "pointsAtZ" || key == "limitingConeAngle" || key == "z" {
		return validDetectionSVGAttribute("x", value)
	}
	if key == "xChannelSelector" || key == "yChannelSelector" {
		return value == "R" || value == "G" || value == "B" || value == "A"
	}
	return false
}

// Count the expanded tree as well as the serialized nodes. Forward references
// are resolved only after collecting all IDs, including those outside defs.
func validateDetectionResources(svg string) string {
	type element struct {
		tag      string
		children []*element
		refs     []string
		active   bool
		cost     int
	}
	ids := map[string]*element{}
	root := &element{}
	stack := []*element{root}
	dec := xml.NewDecoder(strings.NewReader(svg))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "svg_xml"
		}
		parent := stack[len(stack)-1]
		switch n := tok.(type) {
		case xml.StartElement:
			e := &element{tag: n.Name.Local}
			parent.children = append(parent.children, e)
			stack = append(stack, e)
			for _, a := range n.Attr {
				switch a.Name.Local {
				case "id":
					if ids[a.Value] != nil {
						return "svg_reference"
					}
					ids[a.Value] = e
				case "href":
					e.refs = append(e.refs, a.Value[1:])
				default:
					for _, url := range detectionCSSLocalURL.FindAllString(a.Value, -1) {
						e.refs = append(e.refs, url[5:len(url)-1])
					}
				}
			}
		case xml.CharData:
			if parent.tag == "style" {
				for _, url := range detectionCSSLocalURL.FindAllString(string(n), -1) {
					parent.refs = append(parent.refs, url[5:len(url)-1])
				}
			}
		case xml.EndElement:
			if (parent.tag == "clipPath" || parent.tag == "mask") && len(parent.children) == 0 {
				return "svg_clipping"
			}
			stack = stack[:len(stack)-1]
		}
	}
	var visit func(*element, int) bool
	visit = func(e *element, depth int) bool {
		if e == nil || e.active || depth > 32 {
			return false
		}
		if e.cost != 0 {
			return true
		}
		e.active = true
		e.cost = 1
		for _, ref := range e.refs {
			target := ids[ref]
			if target == nil || target.tag == "svg" || target.tag == "style" || detectionSVGAnimationTag(target.tag) {
				return false
			}
			e.children = append(e.children, target)
		}
		for _, child := range e.children {
			if !visit(child, depth+1) {
				return false
			}
			e.cost += child.cost
			if e.cost > 2048 {
				return false
			}
		}
		e.active = false
		return true
	}
	if !visit(root, 0) {
		return "svg_reference"
	}
	return ""
}

func renderDetectionResources(svg string) (*image.RGBA, error) {
	renderer := raster.New(raster.WithWidth(detectionReviewImageSize), raster.WithHeight(detectionReviewImageSize), raster.WithScaleMode(raster.ScaleBestFit), raster.WithBackground(color.White), raster.WithLoadSystemFonts(false), raster.WithMaxDepth(32))
	doc, err := renderer.Parse([]byte(svg))
	if err != nil {
		return nil, errDetectionRaster
	}
	tree := doc.Tree()
	// Pattern tiles have their own allocations independent of the output size.
	if len(tree.Patterns()) != 0 {
		scale := float32(float64(detectionReviewImageSize) / math.Max(float64(tree.Size().Width()), float64(tree.Size().Height())))
		var check func(*raster.Group) bool
		check = func(g *raster.Group) bool {
			for _, node := range g.Children() {
				switch n := node.(type) {
				case *raster.Group:
					if !check(n) {
						return false
					}
				case *raster.Path:
					withinBudget := func(paint raster.Paint) bool {
						p, ok := paint.(*raster.Pattern)
						if !ok {
							return true
						}
						x, y := n.AbsTransform().PreConcat(p.Transform()).GetScale()
						return x*scale*p.Rect().Width() <= 1024 && y*scale*p.Rect().Height() <= 1024
					}
					if fill, ok := n.Fill(); ok && !withinBudget(fill.Paint()) {
						return false
					}
					if stroke, ok := n.Stroke(); ok && !withinBudget(stroke.Paint()) {
						return false
					}
				}
			}
			return true
		}
		if !check(tree.Root()) {
			return nil, errDetectionRaster
		}
	}
	img, err := doc.Render()
	if err != nil || img == nil || img.Bounds().Empty() || math.Max(float64(img.Bounds().Dx()), float64(img.Bounds().Dy())) > detectionReviewImageSize {
		return nil, errDetectionRaster
	}
	return img, nil
}
