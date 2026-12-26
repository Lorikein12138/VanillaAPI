package service

import (
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	detectionSVGNamespace = "http://www.w3.org/2000/svg"
	detectionSVGMaxBytes  = 64 << 10
)

var (
	detectionSVGTags = map[string]bool{
		"svg": true, "g": true, "path": true, "rect": true, "circle": true,
		"ellipse": true, "line": true, "polyline": true, "polygon": true,
		"defs": true, "linearGradient": true, "radialGradient": true, "stop": true,
		"style": true, "animate": true, "animateTransform": true, "animateMotion": true,
		"use": true, "symbol": true, "pattern": true, "marker": true, "clipPath": true, "mask": true, "filter": true,
		"feBlend": true, "feColorMatrix": true, "feComponentTransfer": true, "feComposite": true, "feConvolveMatrix": true,
		"feDiffuseLighting": true, "feDisplacementMap": true, "feDistantLight": true, "feDropShadow": true, "feFlood": true,
		"feFuncA": true, "feFuncB": true, "feFuncG": true, "feFuncR": true, "feGaussianBlur": true, "feMerge": true,
		"feMergeNode": true, "feMorphology": true, "feOffset": true, "fePointLight": true, "feSpecularLighting": true,
		"feSpotLight": true, "feTile": true, "feTurbulence": true,
	}
	detectionSVGPaints      = regexp.MustCompile(`^(?:[a-zA-Z]{1,24}|#[0-9a-fA-F]{3,8}|url\(#[a-zA-Z_][a-zA-Z_0-9-]{0,63}\)|(?:rgb|rgba|hsl|hsla)\([0-9.,% +\-]+\))$`)
	detectionSVGID          = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9-]{0,63}$`)
	detectionSVGNum         = regexp.MustCompile(detectionSVGNumber)
	detectionSVGSingle      = regexp.MustCompile(`^` + detectionSVGNumber + `%?$`)
	detectionSVGList        = regexp.MustCompile(`^[0-9.,eE%+\- \t\r\n]+$`)
	detectionSVGPath        = regexp.MustCompile(`^[MmZzLlHhVvCcSsQqTtAaEe0-9.,+\- \t\r\n]+$`)
	detectionSVGAspectRatio = regexp.MustCompile(`^(?:none|x(?:Min|Mid|Max)Y(?:Min|Mid|Max))(?:[ \t]+(?:meet|slice))?$`)
	detectionSVGTrans       = regexp.MustCompile(`^(?:\s*(?:matrix|translate|scale|rotate|skewX|skewY)\([0-9.,+\- \t\r\n]+\)\s*,?)+$`)
)

const detectionSVGNumber = `[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?`

// sanitizeDetectionSVG rebuilds a small drawing vocabulary. The result is
// transported as data and rendered only through an img element.
func sanitizeDetectionSVG(input string) string {
	svg, _ := parseDetectionSVG(input)
	return svg
}

func parseDetectionSVG(input string) (string, string) {
	return parseDetectionDrawing(input, false)
}

func parseStaticDetectionSVG(input string) (string, string) {
	return parseDetectionDrawing(input, true)
}

func parseDetectionDrawing(input string, staticOnly bool) (string, string) {
	input = strings.TrimSpace(input)
	if len(input) > detectionSVGMaxBytes {
		return "", "svg_policy"
	}
	for _, fence := range []string{"```html\n", "```html\r\n", "```svg\n", "```xml\n", "```\n", "```svg\r\n", "```xml\r\n", "```\r\n"} {
		if strings.HasPrefix(input, fence) && strings.HasSuffix(input, "```") {
			input = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(input, fence), "```"))
			break
		}
	}
	var documentCSS string
	if !strings.HasPrefix(input, "<svg") && !strings.HasPrefix(input, "<?xml") && !strings.HasPrefix(input, "<!DOCTYPE svg") {
		if staticOnly {
			return "", "svg_xml"
		}
		drawing, styles, selectors, ok := extractDetectionSVG(input)
		if !ok {
			return "", "svg_xml"
		}
		input = drawing
		var category string
		documentCSS, _, category = parseDetectionCSS(styles, selectors)
		if category != "" {
			return "", category
		}
	}
	in := xml.NewDecoder(strings.NewReader(input))
	var output strings.Builder
	out := xml.NewEncoder(&output)
	depth, nodes, omittedNodes := 0, 0, 0
	var decorations detectionSVGDecorations
	hasShape := false

	var parents []string
	for {
		token, err := in.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", "svg_xml"
		}
		switch elem := token.(type) {
		case xml.StartElement:
			nodes++
			tag := elem.Name.Local
			metadata := tag == "title" || tag == "desc"
			switch {
			case depth >= 16:
				return "", "svg_depth_limit"
			case nodes > 500:
				return "", "svg_node_limit"
			case (depth == 0 && (nodes != 1 || tag != "svg")) || (depth != 0 && tag == "svg"):
				return "", "svg_root"
			case elem.Name.Space != "" && elem.Name.Space != detectionSVGNamespace:
				return "", "svg_namespace"
			}
			parent := ""
			if depth > 0 {
				parent = parents[depth-1]
			}
			if staticOnly {
				switch tag {
				case "svg", "g", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon",
					"defs", "linearGradient", "radialGradient", "stop", "title", "desc":
				case "animate", "animateTransform", "animateMotion", "set":
					// Drop motion before interpreting its attributes. The base
					// drawing still goes through the normal SVG safety checks.
					text, err := readDetectionElementText(in)
					if err != nil || strings.TrimSpace(text) != "" {
						return "", "svg_policy"
					}
					omittedNodes++
					continue
				default:
					return "", detectionRejectedElement(tag)
				}
				for _, attr := range elem.Attr {
					switch attr.Name.Local {
					case "style", "class", "filter":
						return "", "svg_attribute"
					}
				}
			}
			if detectionSVGAnimationTag(parent) {
				return "", "svg_policy"
			}
			if strings.HasPrefix(tag, "fe") && !validDetectionFilterPlacement(tag, parent) {
				return "", "svg_filter"
			}
			if tag == "stop" && parent != "linearGradient" && parent != "radialGradient" {
				return "", "svg_gradient"
			}
			if tag == "filter" {
				if parent != "defs" || !decorations.addFilter(elem) {
					return "", "svg_filter"
				}
			}
			if tag == "text" {
				if !validDetectionLabel(elem) {
					return "", "svg_label"
				}
				if _, err := readDetectionElementText(in); err != nil {
					return "", "svg_label"
				}
				decorations.label = true
				continue
			}
			if metadata {
				// The embedding image supplies its own alt text.
				if _, ok := detectionSVGAttributes(elem.Attr, false, nil); !ok {
					return "", "svg_metadata"
				}
				if _, err := readDetectionElementText(in); err != nil {
					return "", "svg_metadata"
				}
				omittedNodes++
				continue
			}
			if tag == "style" {
				if (depth != 1 && parent != "defs") || (len(elem.Attr) != 0 && (len(elem.Attr) != 1 || elem.Attr[0].Name.Space != "" || elem.Attr[0].Name.Local != "type" || elem.Attr[0].Value != "text/css")) {
					return "", "svg_policy"
				}
				css, err := readDetectionElementText(in)
				if err != nil {
					return "", "svg_xml"
				}
				style, _, category := parseDetectionCSS(css, nil)
				if category != "" || !encodeDetectionStyle(out, style) {
					return "", "svg_inline_css"
				}
				continue
			}
			originalTag := tag
			if tag == "a" {
				tag = "g"
			}
			if !detectionSVGTags[tag] {
				return "", detectionRejectedElement(tag)
			}
			if tag != "g" && detectionAnimationTarget(elem) && !slices.Contains(parents, "defs") {
				hasShape = true
			}
			depth++
			parents = append(parents, tag)
			attributeElement := elem
			attributeElement.Name.Local = tag
			attributes, ok := detectionResourceAttributes(attributeElement, &decorations, parent)
			if detectionSVGAnimationTag(tag) {
				if depth < 2 || !validDetectionSVGAnimation(tag, elem.Attr) {
					return "", "svg_animation"
				}
				attributes, ok = elem.Attr, true
			}
			if !ok && strings.HasPrefix(tag, "fe") {
				return "", "svg_filter"
			}
			if !ok || out.EncodeToken(xml.StartElement{Name: xml.Name{Local: tag}, Attr: attributes}) != nil {
				if originalTag == "a" {
					return "", "svg_active_content"
				}
				return "", "svg_attribute"
			}
			if depth == 1 && documentCSS != "" {
				nodes++
				if !encodeDetectionStyle(out, documentCSS) {
					return "", "svg_policy"
				}
			}
		case xml.EndElement:
			parents = parents[:len(parents)-1]
			depth--
			tag := elem.Name.Local
			if tag == "a" {
				tag = "g"
			}
			if out.EncodeToken(xml.EndElement{Name: xml.Name{Local: tag}}) != nil {
				return "", "svg_policy"
			}
		case xml.CharData:
			if strings.TrimSpace(string(elem)) != "" {
				return "", "svg_policy"
			}
		case xml.Comment:
			// Comments carry no drawing data.
		case xml.ProcInst:
			if nodes != 0 || elem.Target != "xml" {
				return "", "svg_policy"
			}
		default:
			return "", "svg_policy"
		}
	}
	if staticOnly && !hasShape {
		return "", "svg_policy"
	}
	if !decorations.valid(hasShape) {
		return "", "svg_decoration"
	}
	if nodes-omittedNodes < 2 || depth != 0 || out.Flush() != nil || output.Len() > detectionSVGMaxBytes {
		return "", "svg_policy"
	}
	if reason := validateDetectionResources(output.String()); reason != "" {
		return "", reason
	}
	return output.String(), ""
}

func detectionSVGAttributes(input []xml.Attr, root bool, decorations *detectionSVGDecorations) ([]xml.Attr, bool) {
	if len(input) > 40 {
		return nil, false
	}
	out := make([]xml.Attr, 0, len(input)+2)
	seen := make(map[string]bool, len(input))
	for _, attr := range input {
		key, value := attr.Name.Local, strings.TrimSpace(attr.Value)
		if attr.Name.Space != "" || seen[key] {
			return nil, false
		}
		seen[key] = true
		if key == "xmlns" && root && value == detectionSVGNamespace {
			continue
		}
		switch key {
		case "filter":
			if decorations == nil || !decorations.reference(value) {
				return nil, false
			}
			out = append(out, attr)
			continue
		case "role", "aria-label", "aria-labelledby", "aria-describedby", "aria-hidden", "focusable":
			// Accessibility is supplied by the embedding image.
			continue
		}
		if !validDetectionSVGAttribute(key, value) {
			return nil, false
		}
		out = append(out, xml.Attr{Name: xml.Name{Local: key}, Value: value})
	}
	if root {
		if !seen["viewBox"] {
			out = append(out, xml.Attr{Name: xml.Name{Local: "viewBox"}, Value: "0 0 480 360"})
		}
		out = append(out, xml.Attr{Name: xml.Name{Local: "xmlns"}, Value: detectionSVGNamespace})
	}
	return out, true
}

func validDetectionSVGAttribute(key, value string) bool {
	switch key {
	case "fill", "stroke", "stop-color", "color":
		return detectionSVGPaints.MatchString(value) && len(value) <= 80
	case "id":
		return detectionSVGID.MatchString(value)
	case "class":
		names := strings.Fields(value)
		if len(names) == 0 || len(names) > 10 {
			return false
		}
		for _, name := range names {
			if !detectionSVGID.MatchString(name) {
				return false
			}
		}
		return true
	case "style":
		_, ok := parseDetectionCSSDeclarations(value, false)
		return ok
	case "d":
		return detectionSVGPath.MatchString(value) && detectionSVGNumbersBounded(value)
	case "transform", "gradientTransform":
		return len(value) <= 300 && detectionSVGTrans.MatchString(value) && detectionSVGNumbersBounded(value)
	case "viewBox":
		values := strings.Fields(strings.ReplaceAll(value, ",", " "))
		if len(values) != 4 {
			return false
		}
		for i, part := range values {
			number, err := strconv.ParseFloat(part, 64)
			if err != nil || detectionSVGNum.FindString(part) != part || number < -10000 || number > 10000 || (i >= 2 && number < 1) {
				return false
			}
		}
		return true
	case "preserveAspectRatio":
		return len(value) <= 32 && detectionSVGAspectRatio.MatchString(value)
	case "vector-effect":
		return value == "none" || value == "non-scaling-stroke"
	case "stroke-dasharray":
		return value == "none" || detectionSVGList.MatchString(value) && detectionSVGNumbersBounded(value)
	case "points":
		return detectionSVGList.MatchString(value) && detectionSVGNumbersBounded(value)
	case "x", "y", "x1", "x2", "y1", "y2", "width", "height", "rx", "ry",
		"cx", "cy", "fx", "fy", "r", "fr", "stroke-width", "stroke-miterlimit",
		"stroke-dashoffset", "opacity", "fill-opacity", "stroke-opacity", "stop-opacity", "offset":
		if !detectionSVGSingle.MatchString(value) {
			return false
		}
		number, err := strconv.ParseFloat(strings.TrimSuffix(value, "%"), 64)
		if err != nil || number < -10000 || number > 10000 {
			return false
		}
		switch key {
		case "width", "height", "r", "rx", "ry", "fr", "stroke-width":
			return number >= 0
		case "stroke-miterlimit":
			return !strings.HasSuffix(value, "%") && number >= 1
		default:
			return true
		}
	case "fill-rule":
		return value == "nonzero" || value == "evenodd"
	case "stroke-linecap":
		return value == "butt" || value == "round" || value == "square"
	case "stroke-linejoin":
		return value == "miter" || value == "round" || value == "bevel"
	case "gradientUnits":
		return value == "userSpaceOnUse" || value == "objectBoundingBox"
	case "spreadMethod":
		return value == "pad" || value == "reflect" || value == "repeat"
	default:
		return false
	}
}

func detectionSVGNumbersBounded(value string) bool {
	numbers := detectionSVGNum.FindAllString(value, 4097)
	if len(numbers) == 0 || len(numbers) > 4096 {
		return false
	}
	for _, part := range numbers {
		number, err := strconv.ParseFloat(part, 64)
		if err != nil || number < -10000 || number > 10000 {
			return false
		}
	}
	return true
}

func encodeDetectionStyle(out *xml.Encoder, css string) bool {
	name := xml.Name{Local: "style"}
	return out.EncodeToken(xml.StartElement{Name: name}) == nil &&
		out.EncodeToken(xml.CharData(css)) == nil &&
		out.EncodeToken(xml.EndElement{Name: name}) == nil
}
