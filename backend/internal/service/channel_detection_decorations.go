package service

import (
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
)

// Keep categories finite. Never copy a provider's tag name or value to logs.
func detectionRejectedElement(tag string) string {
	switch tag {
	case "script", "foreignObject", "iframe", "image", "a":
		return "svg_active_content"
	case "use", "symbol", "pattern", "marker":
		return "svg_reference"
	case "clipPath", "mask":
		return "svg_clipping"
	default:
		return "svg_element"
	}
}

// Labels are omitted. Retained filters must resolve within this drawing.
type detectionSVGDecorations struct {
	label      bool
	filters    map[string]bool
	references []string
}

func (d *detectionSVGDecorations) valid(hasShape bool) bool {
	if !hasShape && (d.label || len(d.filters) != 0) {
		return false
	}
	for _, ref := range d.references {
		if !d.filters[ref] {
			return false
		}
	}
	return true
}

func (d *detectionSVGDecorations) reference(value string) bool {
	id, ok := strings.CutPrefix(value, "url(#")
	if !ok || !strings.HasSuffix(id, ")") {
		return false
	}
	id = strings.TrimSuffix(id, ")")
	if !detectionSVGID.MatchString(id) {
		return false
	}
	d.references = append(d.references, id)
	return true
}

func (d *detectionSVGDecorations) addFilter(node xml.StartElement) bool {
	var id string
	userSpace := detectionElementAttributes(node)["filterUnits"] == "userSpaceOnUse"
	if !validDetectionDecorationAttrs(node, func(key, value string) bool {
		switch key {
		case "id":
			id = value
			return detectionSVGID.MatchString(value)
		case "x", "y", "width", "height":
			limit := 4.0 // Default filter units are fractions of the bounding box.
			if strings.HasSuffix(value, "%") {
				limit = 400
			} else if userSpace {
				limit = 4096
			}
			n, err := strconv.ParseFloat(strings.TrimSuffix(value, "%"), 64)
			return err == nil && n >= -limit && n <= limit && validDetectionSVGAttribute(key, value)
		case "filterUnits", "primitiveUnits":
			return value == "userSpaceOnUse" || value == "objectBoundingBox"
		case "color-interpolation-filters":
			return value == "auto" || value == "sRGB" || value == "linearRGB"
		}
		return false
	}) || id == "" || d.filters[id] {
		return false
	}
	if d.filters == nil {
		d.filters = make(map[string]bool)
	}
	d.filters[id] = true
	return true
}

var detectionLabelFont = regexp.MustCompile(`^[a-zA-Z0-9 ,'"_-]{1,128}$`)

func validDetectionLabel(node xml.StartElement) bool {
	return validDetectionDecorationAttrs(node, func(key, value string) bool {
		switch key {
		case "font-family", "font-weight", "font-style", "text-anchor", "dominant-baseline":
			return detectionLabelFont.MatchString(value)
		case "font-size", "letter-spacing", "dx", "dy":
			return validDetectionSVGAttribute("x", strings.TrimSuffix(value, "px"))
		case "id", "class", "x", "y", "transform", "fill", "stroke", "stroke-width", "opacity", "fill-opacity", "stroke-opacity":
			return validDetectionSVGAttribute(key, value)
		}
		return false
	})
}

func validDetectionDecorationAttrs(node xml.StartElement, valid func(string, string) bool) bool {
	if len(node.Attr) > 40 {
		return false
	}
	seen := make(map[string]bool, len(node.Attr))
	for _, attr := range node.Attr {
		key := attr.Name.Local
		if attr.Name.Space != "" || seen[key] || !valid(key, strings.TrimSpace(attr.Value)) {
			return false
		}
		seen[key] = true
	}
	return true
}
