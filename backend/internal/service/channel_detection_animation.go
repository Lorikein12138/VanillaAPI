package service

import (
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Extract a single complete SVG from HTML or a Markdown answer. Preserve its
// original XML spelling and collect document styles for the standalone image.
func extractDetectionSVG(input string) (string, string, bool) {
	tokenizer := html.NewTokenizer(strings.NewReader(input))
	var drawing, styles strings.Builder
	depth, count := 0, 0
	inStyle := false
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			return drawing.String(), styles.String(), tokenizer.Err() == io.EOF && depth == 0 && count == 1
		}
		raw := string(tokenizer.Raw())
		if kind == html.StartTagToken || kind == html.EndTagToken || kind == html.SelfClosingTagToken {
			tag, _ := tokenizer.TagName()
			if string(tag) == "svg" {
				if kind == html.StartTagToken {
					if depth == 0 {
						count++
					}
					depth++
				} else if kind == html.EndTagToken {
					_, _ = drawing.WriteString(raw)
					depth--
					if depth < 0 {
						return "", "", false
					}
					continue
				} else if depth == 0 {
					count++
					_, _ = drawing.WriteString(raw)
					continue
				}
			}
			if depth == 0 && string(tag) == "style" {
				inStyle = kind == html.StartTagToken
			}
		}
		if depth > 0 {
			_, _ = drawing.WriteString(raw)
		} else if inStyle && kind == html.TextToken {
			_, _ = styles.WriteString(raw)
			_ = styles.WriteByte('\n')
		}
	}
}

var (
	detectionCSSSelector  = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9-]*|[.#][a-zA-Z_][a-zA-Z0-9_-]{0,63})$`)
	detectionCSSFrame     = regexp.MustCompile(`^(?:from|to|[0-9]{1,3}(?:\.[0-9]+)?%)$`)
	detectionCSSTransform = regexp.MustCompile(`^(?:\s*(?:matrix|translate|translateX|translateY|scale|scaleX|scaleY|rotate|skewX|skewY)\([0-9.,+\- \t%pxdeg]+\)\s*)+$`)
	detectionCSSAnimation = regexp.MustCompile(`^[a-zA-Z0-9_.,%+() \t\-]+$`)
	detectionCSSTime      = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?m?s$`)
	detectionCSSOrigin    = regexp.MustCompile(`^(?:(?:[+-]?[0-9]+(?:\.[0-9]+)?(?:px|%)?|left|right|top|bottom|center)\s*){1,2}$`)
	detectionCSSComment   = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

type detectionCSSDeclaration struct {
	key, value string
}

type detectionCSSRule struct {
	selector     string
	declarations []detectionCSSDeclaration
}

func detectionCSSValue(key, value string) bool {
	switch key {
	case "animation", "animation-name", "animation-duration", "animation-delay", "animation-timing-function",
		"animation-iteration-count", "animation-direction", "animation-fill-mode", "animation-play-state":
		// These properties take identifiers, finite numeric values, and easing
		// functions. Disallow CSS functions except the standard timing functions.
		if !detectionCSSAnimation.MatchString(value) || len(value) > 240 {
			return false
		}
		for _, function := range detectionTransformOperation.FindAllStringSubmatch(value, -1) {
			if function[1] != "steps" && function[1] != "cubic-bezier" && function[1] != "linear" {
				return false
			}
		}
		return !strings.Contains(value, "(") || len(detectionTransformOperation.FindAllString(value, -1)) == strings.Count(value, "(")
	case "transform":
		return len(value) <= 300 && (value == "none" || detectionCSSTransform.MatchString(value) && detectionSVGNumbersBounded(value))
	case "transform-origin":
		return detectionCSSOrigin.MatchString(value)
	case "transform-box":
		return value == "fill-box" || value == "view-box" || value == "stroke-box"
	case "fill", "stroke", "stop-color", "color", "stroke-width", "stroke-linecap", "stroke-linejoin",
		"stroke-miterlimit", "stroke-dasharray", "stroke-dashoffset", "fill-rule", "fill-opacity", "stroke-opacity", "stop-opacity", "opacity", "vector-effect":
		return validDetectionSVGAttribute(key, value)
	default:
		return false
	}
}

func parseDetectionCSSDeclarations(input string, documentLayout bool) ([]detectionCSSDeclaration, bool) {
	var declarations []detectionCSSDeclaration
	for _, entry := range strings.Split(input, ";") {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		key, value, ok := strings.Cut(entry, ":")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if ok && documentLayout && detectionDocumentLayoutProperty(key) {
			continue
		}
		if !ok || len(declarations) >= 30 || !detectionCSSValue(key, value) {
			return nil, false
		}
		declarations = append(declarations, detectionCSSDeclaration{key, value})
	}
	return declarations, len(declarations) > 0 || documentLayout
}

// A deliberately small CSS grammar: simple SVG selectors, presentation
// properties and keyframes. No URL-bearing properties, imports, escapes,
// custom properties or arbitrary at-rules are passed through.
func parseDetectionCSS(input string, documentStyles bool) (string, []detectionCSSRule, bool) {
	input = strings.TrimSpace(detectionCSSComment.ReplaceAllString(input, ""))
	var output strings.Builder
	var rules []detectionCSSRule
	for input != "" {
		header, rest, ok := strings.Cut(input, "{")
		header = strings.TrimSpace(header)
		if !ok || len(rules) > 100 || output.Len() > 16<<10 {
			return "", nil, false
		}
		if name, keyframes := strings.CutPrefix(header, "@keyframes "); keyframes {
			if !detectionSVGID.MatchString(strings.TrimSpace(name)) {
				return "", nil, false
			}
			_, _ = output.WriteString(header + "{")
			frames := 0
			for !strings.HasPrefix(strings.TrimSpace(rest), "}") {
				frame, declarations, ok := strings.Cut(rest, "{")
				if !ok || frames >= 30 {
					return "", nil, false
				}
				for _, selector := range strings.Split(frame, ",") {
					if !detectionCSSFrame.MatchString(strings.TrimSpace(selector)) {
						return "", nil, false
					}
				}
				body, next, ok := strings.Cut(declarations, "}")
				if _, valid := parseDetectionCSSDeclarations(body, false); !ok || !valid {
					return "", nil, false
				}
				_, _ = output.WriteString(strings.TrimSpace(frame) + "{" + body + "}")
				rest = next
				frames++
			}
			if frames == 0 {
				return "", nil, false
			}
			_ = output.WriteByte('}')
			input = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), "}"))
			continue
		}
		body, next, ok := strings.Cut(rest, "}")
		if !ok || strings.Contains(body, "{") {
			return "", nil, false
		}
		input = strings.TrimSpace(next)
		// Layout styling for the surrounding HTML is not part of the SVG.
		if documentStyles && (header == "body" || header == "html" || header == "html, body" || header == "body, html") {
			continue
		}
		declarations, valid := parseDetectionCSSDeclarations(body, documentStyles)
		if !valid {
			return "", nil, false
		}
		if len(declarations) == 0 {
			continue
		}
		for _, selector := range strings.Split(header, ",") {
			selector = strings.TrimSpace(selector)
			if !detectionCSSSelector.MatchString(selector) || len(rules) >= 100 {
				return "", nil, false
			}
			rules = append(rules, detectionCSSRule{selector, declarations})
		}
		_, _ = output.WriteString(header + "{")
		for _, declaration := range declarations {
			_, _ = output.WriteString(declaration.key + ":" + declaration.value + ";")
		}
		_ = output.WriteByte('}')
	}
	return output.String(), rules, output.Len() <= 16<<10
}

func validDetectionSVGTiming(value string) bool {
	_, ok := detectionSVGTimingSeconds(value)
	return ok
}

func detectionSVGTimingSeconds(value string) (float64, bool) {
	if !detectionCSSTime.MatchString(value) {
		return 0, false
	}
	number := strings.TrimSuffix(value, "s")
	millis := strings.HasSuffix(number, "m")
	n, err := strconv.ParseFloat(strings.TrimSuffix(number, "m"), 64)
	if millis {
		n /= 1000
	}
	return n, err == nil && n >= 0 && n <= 3600
}

func validDetectionSVGAnimation(tag string, attrs []xml.Attr) bool {
	if len(attrs) > 40 {
		return false
	}
	values := make(map[string]string, len(attrs))
	for _, attr := range attrs {
		if attr.Name.Space != "" {
			return false
		}
		key := attr.Name.Local
		if _, ok := values[key]; ok {
			return false
		}
		values[key] = strings.TrimSpace(attr.Value)
	}
	target := values["attributeName"]
	switch tag {
	case "animateTransform":
		if target != "transform" {
			return false
		}
		switch values["type"] {
		case "translate", "scale", "rotate", "skewX", "skewY":
		default:
			return false
		}
	case "animateMotion":
		if target != "" || values["path"] == "" {
			return false
		}
	case "animate":
		switch target {
		case "fill", "stroke", "opacity", "fill-opacity", "stroke-opacity", "x", "y", "cx", "cy", "rx", "ry", "r", "width", "height", "d", "points", "stroke-dashoffset":
		default:
			return false
		}
	}
	if !positiveDetectionSVGTiming(values["dur"]) {
		return false
	}
	for key, value := range values {
		switch key {
		case "attributeName", "dur":
		case "attributeType":
			if tag == "animateMotion" || (value != "auto" && value != "CSS" && value != "XML") {
				return false
			}
		case "additive":
			if value != "replace" && value != "sum" {
				return false
			}
		case "accumulate":
			if value != "none" && value != "sum" {
				return false
			}
		case "type":
			if tag != "animateTransform" {
				return false
			}
		case "from", "to", "by", "values":
			parts := []string{value}
			if key == "values" {
				parts = strings.Split(value, ";")
			}
			if len(parts) > 40 {
				return false
			}
			for _, part := range parts {
				part = strings.TrimSpace(part)
				if tag == "animateTransform" || tag == "animateMotion" {
					if !detectionSVGList.MatchString(part) || !detectionSVGNumbersBounded(part) {
						return false
					}
				} else if !validDetectionSVGAttribute(target, part) {
					return false
				}
			}
		case "begin", "end", "repeatDur":
			if !validDetectionSVGTiming(value) {
				return false
			}
		case "repeatCount":
			if value != "indefinite" && (!detectionSVGSingle.MatchString(value) || !detectionSVGNumbersBounded(value)) {
				return false
			}
		case "fill":
			if value != "freeze" && value != "remove" {
				return false
			}
		case "calcMode":
			if value != "linear" && value != "discrete" && value != "paced" && value != "spline" {
				return false
			}
		case "keyTimes", "keySplines", "keyPoints":
			if !detectionSVGList.MatchString(strings.ReplaceAll(value, ";", " ")) || !detectionSVGNumbersBounded(value) {
				return false
			}
		case "path":
			if tag != "animateMotion" || !validDetectionSVGAttribute("d", value) {
				return false
			}
		case "rotate":
			if tag != "animateMotion" || (value != "auto" && value != "auto-reverse" && (!detectionSVGSingle.MatchString(value) || !detectionSVGNumbersBounded(value))) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func detectionSVGAnimationTag(tag string) bool {
	return tag == "animate" || tag == "animateTransform" || tag == "animateMotion"
}

// Keep the base pose for the static reviewer. Apply ordinary presentation
// styles using the CSS cascade (tag, class, id, inline). Motion is omitted;
// the original animation continues to play in the data image.
func detectionStaticSVG(input string) string {
	decoder := xml.NewDecoder(strings.NewReader(input))
	var rules []detectionCSSRule
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ""
		}
		if node, ok := token.(xml.StartElement); ok && node.Name.Local == "style" {
			var style string
			if decoder.DecodeElement(&style, &node) != nil {
				return ""
			}
			_, parsed, valid := parseDetectionCSS(style, false)
			if !valid {
				return ""
			}
			rules = append(rules, parsed...)
		}
	}
	decoder = xml.NewDecoder(strings.NewReader(input))
	var output strings.Builder
	encoder := xml.NewEncoder(&output)
	for {
		token, err := decoder.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ""
		}
		switch node := token.(type) {
		case xml.StartElement:
			if node.Name.Local == "style" || detectionSVGAnimationTag(node.Name.Local) {
				skip := 1
				for skip > 0 {
					child, err := decoder.RawToken()
					if err != nil {
						return ""
					}
					switch child.(type) {
					case xml.StartElement:
						skip++
					case xml.EndElement:
						skip--
					}
				}
				continue
			}
			attrs := make(map[string]string)
			var id, class, inline string
			var cssTransform, origin, box string
			for _, attr := range node.Attr {
				switch attr.Name.Local {
				case "id":
					id = attr.Value
				case "class":
					class = attr.Value
				case "style":
					inline = attr.Value
				default:
					attrs[attr.Name.Local] = attr.Value
				}
			}
			apply := func(declarations []detectionCSSDeclaration) {
				for _, style := range declarations {
					switch style.key {
					case "transform":
						cssTransform = style.value
					case "transform-origin":
						origin = style.value
					case "transform-box":
						box = style.value
					default:
						if validDetectionSVGAttribute(style.key, style.value) {
							attrs[style.key] = style.value
						}
					}
				}
			}
			for _, kind := range []byte{'t', '.', '#'} {
				for _, rule := range rules {
					switch kind {
					case 't':
						if rule.selector == node.Name.Local {
							apply(rule.declarations)
						}
					case '.':
						if strings.HasPrefix(rule.selector, ".") {
							for _, name := range strings.Fields(class) {
								if rule.selector == "."+name {
									apply(rule.declarations)
								}
							}
						}
					case '#':
						if rule.selector == "#"+id {
							apply(rule.declarations)
						}
					}
				}
			}
			if inline != "" {
				declarations, ok := parseDetectionCSSDeclarations(inline, false)
				if !ok {
					return ""
				}
				apply(declarations)
			}
			if cssTransform == "" && attrs["transform"] != "" && (origin != "" || box != "") {
				return ""
			}
			if cssTransform != "" {
				if cssTransform == "none" {
					delete(attrs, "transform")
				} else {
					transform, ok := detectionStaticCSSTransform(cssTransform, origin, box, node.Name.Local == "svg")
					if !ok {
						return ""
					}
					attrs["transform"] = transform
				}
			}
			node.Attr = node.Attr[:0]
			keys := make([]string, 0, len(attrs))
			for key := range attrs {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				node.Attr = append(node.Attr, xml.Attr{Name: xml.Name{Local: key}, Value: attrs[key]})
			}
			if encoder.EncodeToken(node) != nil {
				return ""
			}
		default:
			if encoder.EncodeToken(token) != nil {
				return ""
			}
		}
	}
	if encoder.Flush() != nil {
		return ""
	}
	return output.String()
}

func readDetectionElementText(decoder *xml.Decoder) (string, error) {
	var text strings.Builder
	for {
		token, err := decoder.Token()
		if err != nil {
			return "", err
		}
		switch elem := token.(type) {
		case xml.CharData:
			_, _ = text.Write(elem)
		case xml.Comment:
		case xml.EndElement:
			return text.String(), nil
		default:
			return "", errors.New("expected plain element text")
		}
	}
}

func detectionDocumentLayoutProperty(property string) bool {
	switch property {
	case "box-sizing", "display", "width", "height", "max-width", "max-height", "min-width", "min-height",
		"margin", "margin-top", "margin-bottom", "margin-left", "margin-right", "padding",
		"align-items", "justify-content", "text-align", "font-family", "background", "background-color",
		"overflow", "border", "border-radius", "box-shadow", "position", "top", "bottom", "left", "right",
		"aspect-ratio", "place-items", "align-content", "justify-items", "gap", "row-gap", "column-gap":
		return true
	default:
		return false
	}
}

func detectionCSSAbsoluteNumber(value, unit string) (string, bool) {
	number, hasUnit := strings.CutSuffix(value, unit)
	if !detectionSVGNum.MatchString(number) || detectionSVGNum.FindString(number) != number || !detectionSVGNumbersBounded(number) {
		return "", false
	}
	n, _ := strconv.ParseFloat(number, 64)
	return number, unit == "" || hasUnit || n == 0
}

func detectionStaticCSSTransform(value, origin, box string, root bool) (string, bool) {
	if box != "" && box != "view-box" {
		return "", false
	}
	x, y := "0", "0"
	if origin != "" {
		parts := strings.Fields(origin)
		if len(parts) != 2 {
			return "", false
		}
		var ok bool
		x, ok = detectionCSSAbsoluteNumber(parts[0], "px")
		if !ok {
			return "", false
		}
		y, ok = detectionCSSAbsoluteNumber(parts[1], "px")
		if !ok {
			return "", false
		}
	} else if root {
		return "", false
	}
	var operations []string
	for _, operation := range detectionTransformOperation.FindAllStringSubmatch(value, -1) {
		name := operation[1]
		args := strings.Fields(strings.ReplaceAll(operation[2], ",", " "))
		unit, minArgs, maxArgs := "", 1, 1
		switch name {
		case "matrix":
			minArgs, maxArgs = 6, 6
		case "translate":
			unit, maxArgs = "px", 2
		case "translateX", "translateY":
			unit = "px"
		case "scale":
			maxArgs = 2
		case "scaleX", "scaleY":
		case "rotate", "skewX", "skewY":
			unit = "deg"
		default:
			return "", false
		}
		if len(args) < minArgs || len(args) > maxArgs {
			return "", false
		}
		for i, arg := range args {
			number, ok := detectionCSSAbsoluteNumber(arg, unit)
			if !ok {
				return "", false
			}
			args[i] = number
		}
		switch name {
		case "translateX":
			name = "translate"
		case "translateY":
			name = "translate"
			args = append([]string{"0"}, args...)
		case "scaleX":
			name = "scale"
			args = append(args, "1")
		case "scaleY":
			name = "scale"
			args = append([]string{"1"}, args...)
		}
		operations = append(operations, name+"("+strings.Join(args, " ")+")")
	}
	if len(operations) == 0 {
		return "", false
	}
	transform := "translate(" + x + " " + y + ") " + strings.Join(operations, " ") + " translate(" + negateDetectionCSSNumber(x) + " " + negateDetectionCSSNumber(y) + ")"
	return transform, validDetectionSVGAttribute("transform", transform)
}

func negateDetectionCSSNumber(value string) string {
	if strings.HasPrefix(value, "-") {
		return value[1:]
	}
	return "-" + strings.TrimPrefix(value, "+")
}

func detectionDrawingPresent(answer string) bool {
	answer = strings.ToLower(answer)
	return detectionDrawingMarker.MatchString(answer) || strings.Contains(answer, "```svg") || strings.Contains(answer, "```html")
}

var detectionDrawingMarker = regexp.MustCompile(`(?:<|&lt;)\s*(?:[a-z_][a-z0-9_-]*:)?(?:svg|html|head|body|canvas|script|!doctype)(?:\s|/|>|&gt;|$)`)
var detectionKeyframeName = regexp.MustCompile(`@keyframes\s+([a-zA-Z_][a-zA-Z_0-9-]*)\s*\{`)

func positiveDetectionSVGTiming(value string) bool {
	seconds, ok := detectionSVGTimingSeconds(value)
	return ok && seconds > 0
}

func detectionAnimationTarget(node xml.StartElement) bool {
	switch node.Name.Local {
	case "g", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
		return true
	default:
		return false
	}
}

func detectionElementAttributes(node xml.StartElement) map[string]string {
	attrs := make(map[string]string, len(node.Attr))
	for _, attr := range node.Attr {
		attrs[attr.Name.Local] = strings.TrimSpace(attr.Value)
	}
	return attrs
}

func detectionAnimationValue(value string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(value, ",", " ")), " ")
}

func detectionSMILChanges(node, parent xml.StartElement) bool {
	attrs := detectionElementAttributes(node)
	if !positiveDetectionSVGTiming(attrs["dur"]) {
		return false
	}
	if count := attrs["repeatCount"]; count != "" && count != "indefinite" {
		n, err := strconv.ParseFloat(count, 64)
		if err != nil || n <= 0 {
			return false
		}
	}
	if duration := attrs["repeatDur"]; duration != "" && !positiveDetectionSVGTiming(duration) {
		return false
	}
	if end := attrs["end"]; end != "" {
		endTime, _ := detectionSVGTimingSeconds(end)
		beginTime, _ := detectionSVGTimingSeconds(attrs["begin"])
		if !positiveDetectionSVGTiming(end) || endTime <= beginTime {
			return false
		}
	}
	if values := strings.Split(attrs["values"], ";"); len(values) > 1 {
		first := detectionAnimationValue(values[0])
		for _, value := range values[1:] {
			if first != detectionAnimationValue(value) {
				return true
			}
		}
		return false
	}
	from, to := attrs["from"], attrs["to"]
	if from == "" && node.Name.Local == "animate" {
		from = detectionElementAttributes(parent)[attrs["attributeName"]]
	}
	if from != "" && to != "" && detectionAnimationValue(from) != detectionAnimationValue(to) {
		return true
	}
	if by := attrs["by"]; by != "" {
		for _, number := range detectionSVGNum.FindAllString(by, -1) {
			n, _ := strconv.ParseFloat(number, 64)
			if n != 0 {
				return true
			}
		}
	}
	if node.Name.Local == "animateMotion" {
		// A simple path with a nonzero line segment establishes motion.
		// Curves and undisambiguated paths are left unconfirmed.
		path := detectionMotionLine.FindStringSubmatch(attrs["path"])
		if path != nil {
			x, _ := strconv.ParseFloat(path[1], 64)
			y, _ := strconv.ParseFloat(path[2], 64)
			endX, _ := strconv.ParseFloat(path[4], 64)
			endY, _ := strconv.ParseFloat(path[5], 64)
			if path[3] == "l" {
				return endX != 0 || endY != 0
			}
			return x != endX || y != endY
		}
	}
	return false
}

var detectionMotionLine = regexp.MustCompile(`^\s*[Mm]\s*(` + detectionSVGNumber + `)[,\s]+(` + detectionSVGNumber + `)\s*([Ll])\s*(` + detectionSVGNumber + `)[,\s]+(` + detectionSVGNumber + `)`)

type detectionKeyframeEvidence struct {
	changed  bool
	implicit []detectionCSSDeclaration
}

func detectionChangedKeyframes(css string) map[string]detectionKeyframeEvidence {
	changed := make(map[string]detectionKeyframeEvidence)
	for {
		match := detectionKeyframeName.FindStringSubmatchIndex(css)
		if match == nil {
			break
		}
		name := css[match[2]:match[3]]
		rest := css[match[1]:]
		first := make(map[string]map[float64]string)
		for !strings.HasPrefix(strings.TrimSpace(rest), "}") {
			header, tail, ok := strings.Cut(rest, "{")
			if !ok {
				break
			}
			body, next, ok := strings.Cut(tail, "}")
			if !ok {
				break
			}
			declarations, valid := parseDetectionCSSDeclarations(body, false)
			if !valid {
				break
			}
			for _, frame := range strings.Split(header, ",") {
				frame = strings.TrimSpace(frame)
				var offset float64
				switch frame {
				case "from":
					offset = 0
				case "to":
					offset = 100
				default:
					offset, _ = strconv.ParseFloat(strings.TrimSuffix(frame, "%"), 64)
				}
				for _, declaration := range declarations {
					if first[declaration.key] == nil {
						first[declaration.key] = make(map[float64]string)
					}
					first[declaration.key][offset] = detectionAnimationValue(declaration.value)
				}
			}
			rest = next
		}
		evidence := detectionKeyframeEvidence{}
		for key, values := range first {
			var initial string
			for _, value := range values {
				if initial == "" {
					initial = value
				}
				if initial != value {
					evidence.changed = true
					break
				}
			}
			_, starts := values[0]
			_, ends := values[100]
			if initial != "" && (!starts || !ends) {
				evidence.implicit = append(evidence.implicit, detectionCSSDeclaration{key, initial})
			}
		}
		changed[name] = evidence
		css = strings.TrimPrefix(strings.TrimSpace(rest), "}")
	}
	return changed
}

func detectionElementCSS(node xml.StartElement, rules []detectionCSSRule) []detectionCSSDeclaration {
	attrs := detectionElementAttributes(node)
	var matched []detectionCSSDeclaration
	for _, kind := range []byte{'t', '.', '#'} {
		for _, rule := range rules {
			match := false
			switch kind {
			case 't':
				match = rule.selector == node.Name.Local
			case '.':
				for _, class := range strings.Fields(attrs["class"]) {
					match = match || rule.selector == "."+class
				}
			case '#':
				match = rule.selector == "#"+attrs["id"]
			}
			if match {
				matched = append(matched, rule.declarations...)
			}
		}
	}
	if inline := attrs["style"]; inline != "" {
		declarations, _ := parseDetectionCSSDeclarations(inline, false)
		matched = append(matched, declarations...)
	}
	return matched
}

func detectionCSSAnimationChanges(node xml.StartElement, declarations []detectionCSSDeclaration, keyframes map[string]detectionKeyframeEvidence) bool {
	base := detectionElementAttributes(node)
	var name, duration, state, count string
	for _, declaration := range declarations {
		switch declaration.key {
		case "animation":
			name, duration, state, count = declaration.value, declaration.value, declaration.value, declaration.value
		case "animation-name":
			name = declaration.value
		case "animation-duration":
			duration = declaration.value
		case "animation-play-state":
			state = declaration.value
		case "animation-iteration-count":
			count = declaration.value
		default:
			base[declaration.key] = declaration.value
		}
	}
	if strings.Contains(state, "paused") {
		return false
	}
	for _, value := range strings.Fields(strings.ReplaceAll(count, ",", " ")) {
		if n, err := strconv.ParseFloat(value, 64); err == nil && n <= 0 {
			return false
		}
	}
	// Multiple animations and timing functions are left unconfirmed if their
	// duration cannot be associated reliably with the named keyframe.
	if strings.Contains(duration, ",") || strings.Contains(name, ",") {
		return false
	}
	positive := false
	for _, value := range strings.Fields(duration) {
		if validDetectionSVGTiming(value) {
			positive = positiveDetectionSVGTiming(value)
			break
		}
	}
	if !positive {
		return false
	}
	for _, value := range strings.Fields(name) {
		evidence, exists := keyframes[value]
		if !exists {
			continue
		}
		if evidence.changed {
			return true
		}
		for _, endpoint := range evidence.implicit {
			if detectionImplicitCSSChanges(base, endpoint) {
				return true
			}
		}
	}
	return false
}

// Establish that the sanitized SVG declares a nontrivial animation on a
// drawing target. This is a structural check, not a playback quality score.
func detectionSVGHasAnimation(svg string) bool {
	decoder := xml.NewDecoder(strings.NewReader(sanitizeDetectionSVG(svg)))
	var parents, elements []xml.StartElement
	var rules []detectionCSSRule
	keyframes := make(map[string]detectionKeyframeEvidence)
	definitions := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return false
		}
		switch node := token.(type) {
		case xml.StartElement:
			if node.Name.Local == "style" {
				css, err := readDetectionElementText(decoder)
				if err != nil {
					return false
				}
				_, parsed, ok := parseDetectionCSS(css, false)
				if !ok {
					return false
				}
				rules = append(rules, parsed...)
				for name, changes := range detectionChangedKeyframes(css) {
					keyframes[name] = changes
				}
				continue
			}
			if node.Name.Local == "defs" {
				definitions++
			}
			if definitions == 0 {
				if detectionSVGAnimationTag(node.Name.Local) && len(parents) > 0 {
					parent := parents[len(parents)-1]
					if detectionAnimationTarget(parent) && detectionSMILChanges(node, parent) {
						return true
					}
				}
				if detectionAnimationTarget(node) {
					elements = append(elements, node)
				}
			}
			parents = append(parents, node)
		case xml.EndElement:
			if node.Name.Local == "defs" {
				definitions--
			}
			parents = parents[:len(parents)-1]
		}
	}
	for _, element := range elements {
		if detectionCSSAnimationChanges(element, detectionElementCSS(element, rules), keyframes) {
			return true
		}
	}
	return false
}

// A missing endpoint is animated from the underlying computed value.
// For uncomplicated transform/opacity values the difference can be
// established without reconstructing a full browser style engine.
func detectionImplicitCSSChanges(base map[string]string, endpoint detectionCSSDeclaration) bool {
	value := base[endpoint.key]
	switch endpoint.key {
	case "opacity":
		if value == "" {
			value = "1"
		}
		return detectionSVGOpacity(value) != detectionSVGOpacity(endpoint.value)
	case "transform":
		if value == "" || value == "none" {
			return detectionCSSNonIdentityTransform(endpoint.value)
		}
		if endpoint.value == "none" {
			return detectionCSSNonIdentityTransform(value)
		}
		_, baseOK := detectionStaticCSSTransform(value, "", "", false)
		_, endOK := detectionStaticCSSTransform(endpoint.value, "", "", false)
		return baseOK && endOK && detectionAnimationValue(value) != detectionAnimationValue(endpoint.value)
	}
	return false
}

func detectionCSSNonIdentityTransform(value string) bool {
	if value == "none" {
		return false
	}
	if _, ok := detectionStaticCSSTransform(value, "", "", false); !ok {
		return false
	}
	for _, operation := range detectionTransformOperation.FindAllStringSubmatch(value, -1) {
		numbers := detectionSVGNum.FindAllString(operation[2], -1)
		for i, number := range numbers {
			n, _ := strconv.ParseFloat(number, 64)
			expected := float64(0)
			if strings.HasPrefix(operation[1], "scale") || operation[1] == "matrix" && (i == 0 || i == 3) {
				expected = 1
			}
			if n != expected {
				return true
			}
		}
	}
	return false
}
