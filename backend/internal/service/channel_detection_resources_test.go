package service

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelDetectionResources(t *testing.T) {
	for name, body := range map[string]string{
		"use":          `<defs><symbol id="bike" viewBox="0 0 50 50"><circle cx="25" cy="25" r="24"/></symbol></defs><use xlink:href="#bike" width="50" height="50"><animate attributeName="x" values="0;10" dur="1s"/></use>`,
		"clip":         `<clipPath id="c"><rect width="50" height="50"/></clipPath><rect width="100" height="100" clip-path="url(#c)"/>`,
		"mask":         `<mask id="m"><rect fill="white" width="50" height="50"/></mask><rect width="100" height="100" mask="url(#m)"/>`,
		"marker":       `<defs><marker id="m" refX="5" refY="5" markerWidth="10" markerHeight="10"><circle cx="5" cy="5" r="4"/></marker></defs><path d="M5 25 L25 25" marker-end="url(#m)"/>`,
		"pattern":      `<pattern id="tile" patternUnits="userSpaceOnUse" width="10" height="10"><circle cx="5" cy="5" r="4"/></pattern><rect width="50" height="50" fill="url(#tile)"/>`,
		"gradient":     `<defs><linearGradient id="g"><stop offset="0" stop-color="black"/><stop offset="1" stop-color="red"/></linearGradient></defs><rect width="50" height="50" fill="url(#g)"/>`,
		"css-gradient": `<defs><linearGradient id="g"><stop offset="0" stop-color="black"/><stop offset="1" stop-color="red"/></linearGradient></defs><style>.paint{fill:url(#g)}</style><rect class="paint" width="50" height="50"/>`,
		"filter":       `<defs><filter id="shadow" filterUnits="userSpaceOnUse" x="-5" y="-5" width="70" height="70"><feGaussianBlur in="SourceAlpha" stdDeviation="2" result="blur"/><feOffset in="blur" dx="2" dy="2" result="offset"/><feFlood flood-color="#555" flood-opacity=".5" result="color"/><feComposite in="color" in2="offset" operator="in" result="shadow"/><feMerge><feMergeNode in="shadow"/><feMergeNode in="SourceGraphic"/></feMerge></filter></defs><rect x="10" y="10" width="50" height="50" filter="url(#shadow)"/>`,
		"css-clip":     `<defs><clipPath id="c"><circle cx="25" cy="25" r="20"/></clipPath></defs><style>.crop{clip-path:url(#c)}</style><rect class="crop" width="50" height="50"/>`,
	} {
		t.Run(name, func(t *testing.T) {
			svg, reason := parseDetectionSVG(`<svg xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 100 100">` + body + `</svg>`)
			require.Empty(t, reason)
			require.Equal(t, svg, sanitizeDetectionSVG(svg))
			if name == "use" {
				require.True(t, detectionSVGHasAnimation(svg))
			}
			data, blank, err := renderDetectionPNG(t.Context(), svg)
			require.NoError(t, err)
			require.False(t, blank)
			img, err := png.Decode(bytes.NewReader(data))
			require.NoError(t, err)
			_, g, _, _ := img.At(120, 120).RGBA()
			require.Less(t, g, uint32(30000))
			_, g, _, _ = img.At(360, 360).RGBA()
			require.Equal(t, uint32(65535), g)
			switch name {
			case "gradient", "css-gradient":
				left, _, _, _ := img.At(30, 120).RGBA()
				right, _, _, _ := img.At(210, 120).RGBA()
				require.Greater(t, right, left+30000)
			case "pattern", "css-clip":
				_, gap, _, _ := img.At(2, 2).RGBA()
				require.Equal(t, uint32(65535), gap)
			case "filter":
				_, shadow, _, _ := img.At(294, 120).RGBA()
				require.Less(t, shadow, uint32(64000))
			}
		})
	}
	for _, body := range []string{`<use href="https://example.invalid/x"/>`, `<g id="a"><use href="#a"/></g>`, `<pattern id="a"><rect fill="url(#a)"/></pattern>`, `<use href="#missing"/>`, `<mask id="x"><path mask="url(#x)"/></mask>`, `<image href="data:image/svg+xml;base64,PHN2Zy8+"/>`, `<feImage href="#shape"/>`} {
		require.Empty(t, sanitizeDetectionSVG(`<svg>`+body+`</svg>`))
	}
}

func TestChannelDetectionResourcesMotion(t *testing.T) {
	const base = `<svg viewBox="0 0 100 100"><defs><circle id="wheel" cx="50" cy="50" r="10"><animate attributeName="r" values="10;20;10" dur="1s" repeatCount="indefinite"/></circle><symbol id="bike"><use href="#wheel"/></symbol></defs><rect width="10" height="10"/>`
	selection, _, err := detectionVisionEndpoint(nil, ChannelDetectionVisionConfig{BaseURL: "https://example.net/v1", Protocol: detectionVisionOpenAI, Model: "vision"})
	require.NoError(t, err)
	encryptor := detectionTestVisionEncryptor{}
	key, err := encryptor.Encrypt("fixture")
	require.NoError(t, err)
	r := channelDetectionVisionReviewer{encryptor: encryptor, accounts: detectionTestVisionAccounts{}, upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,tail,pair,joined,pedal,seen,mounted,both,grip"}}]}`))}, nil
	})}
	for _, tc := range []struct {
		instance string
		score    int
	}{{`<use href="#wheel"/>`, 30}, {`<use href="#bike"/>`, 30}, {`<use href="#wheel" opacity="0"/>`, 24}, {``, 24}} {
		svg := base + tc.instance + `</svg>`
		result, failure := r.reviewConfigured(t.Context(), selection, key, nil, svg, detectionTestCurrent, detectionCrocodileSubject)
		require.Empty(t, failure, tc.instance)
		require.Equal(t, tc.score, result.score.FinalScore, tc.instance)
	}
}

func TestChannelDetectionResourcesLegacyGradient(t *testing.T) {
	const svg = `<svg viewBox="0 0 100 100"><linearGradient id="g"><stop offset="0" stop-color="black"/><stop offset="1" stop-color="red"/></linearGradient><rect width="50" height="50" fill="url(#g)"/></svg>`
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	require.NoError(t, s.Save(t.Context(), s.cfg))
	_, _, latest, err := s.state(t.Context(), true)
	require.NoError(t, err)
	latest.Images[1] = channelDetectionImage{Model: s.cfg.Groups[0].Model, ChannelDetectionSample: ChannelDetectionSample{Pelican: "generated", SVG: svg}}
	data, err := json.Marshal(latest)
	require.NoError(t, err)
	require.NoError(t, s.storage.Set(t.Context(), SettingKeyChannelDetectionLatest, string(data)))
	groups, err := s.PublicGroups(t.Context())
	require.NoError(t, err)
	require.NotNil(t, groups[0].Sample)
	_, blank, err := renderDetectionPNG(t.Context(), groups[0].Sample.SVG)
	require.NoError(t, err)
	require.False(t, blank)
}

func TestChannelDetectionResourcesScale(t *testing.T) {
	const base = `<svg viewBox="0 0 100 100"><pattern id="tile" patternUnits="userSpaceOnUse" width="10" height="10"><circle cx="5" cy="5" r="4"/></pattern><rect width="50" height="50" fill="url(#tile)"/><rect width="1" height="1" transform="scale(30)" `
	_, _, err := renderDetectionPNG(t.Context(), base+`fill="blue"/></svg>`)
	require.NoError(t, err)
	for _, attr := range []string{`fill="url(#tile)"`, `stroke="url(#tile)"`} {
		_, _, err = renderDetectionPNG(t.Context(), base+attr+`/></svg>`)
		require.ErrorIs(t, err, errDetectionRaster)
	}
}

func TestChannelDetectionResourcesLimits(t *testing.T) {
	const fixture = `<svg><defs><filter id="f" width="120%"><feGaussianBlur stdDeviation="2"/><feTurbulence numOctaves="2"/></filter></defs><rect width="50" height="50" filter="url(#f)"/></svg>`
	require.NotEmpty(t, sanitizeDetectionSVG(fixture))
	for from, to := range map[string]string{`stdDeviation="2"`: `stdDeviation="512"`, `numOctaves="2"`: `numOctaves="9"`, `120%`: `10000`} {
		_, why := parseDetectionSVG(strings.Replace(fixture, from, to, 1))
		require.Equal(t, "svg_filter", why, to)
	}
	// Three root nodes, a four-node group and 408 five-node instances cost 2047.
	const start = `<svg><defs><g id="a"><circle r="1"/><circle r="2"/><circle r="3"/></g></defs>`
	near := start + strings.Repeat(`<use href="#a"/>`, 408)
	require.NotEmpty(t, sanitizeDetectionSVG(near+`</svg>`))
	_, why := parseDetectionSVG(near + `<use href="#a"/></svg>`)
	require.Equal(t, "svg_reference", why)
}
