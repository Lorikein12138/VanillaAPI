package service

import (
	"encoding/xml"
	"regexp"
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

// Labels and simple shadows are omitted from both preview and review. Check
// even the omitted nodes and references before accepting the rest of the SVG.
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
	if !validDetectionDecorationAttrs(node, func(key, value string) bool {
		switch key {
		case "id":
			id = value
			return detectionSVGID.MatchString(value)
		case "x", "y", "width", "height":
			return validDetectionSVGAttribute(key, value)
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

func validDetectionShadowPrimitive(node xml.StartElement) bool {
	if node.Name.Local != "feDropShadow" && node.Name.Local != "feGaussianBlur" {
		return false
	}
	return validDetectionDecorationAttrs(node, func(key, value string) bool {
		switch key {
		case "dx", "dy":
			return validDetectionSVGAttribute("x", value)
		case "stdDeviation":
			return validDetectionSVGAttribute("r", value)
		case "flood-color":
			return validDetectionSVGAttribute("fill", value) && !strings.HasPrefix(value, "url(")
		case "flood-opacity":
			return validDetectionSVGAttribute("opacity", value)
		case "in":
			return value == "SourceGraphic" || value == "SourceAlpha"
		}
		return false
	})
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
