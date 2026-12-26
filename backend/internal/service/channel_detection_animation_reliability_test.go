package service

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"
)

const detectionDecoratedHTML = `<!DOCTYPE html><html><head><style>
:root { --page-bg: #eef; }
body,html { margin:0; background:var(--page-bg); }
.caption { font: 14px sans-serif; letter-spacing: 1px; }
.wrapper > svg { width:100%; max-width:840px; height:auto; }
.wheel { fill:#e61a10; animation:spin .8s linear infinite; transform-origin:35px 35px; }
@keyframes spin { to { transform:rotate(360deg) } }
</style></head><body><div class="wrapper"><svg viewBox="0 0 100 100">
<defs><filter id="shadow" x="-20%" y="-20%" width="140%" height="140%">
<feDropShadow dx="1" dy="3" stdDeviation="2" flood-color="#222" flood-opacity=".2"/>
</filter></defs>
<g filter="url(#shadow)"><rect class="wheel" x="30" y="15" width="10" height="40"/></g>
<text x="50" y="90" font-family="Arial, sans-serif" font-size="12" font-weight="bold" text-anchor="middle" fill="#123">private caption</text>
</svg><p class="caption">private html</p></div></body></html>`

func TestChannelDetectionDecorationsKeepReviewableMotion(t *testing.T) {
	for _, tc := range []struct{ name, input string }{
		{"document", detectionDecoratedHTML},
		{"defs style", `<svg><defs><style>.wheel{fill:red;animation:spin 1s infinite}@keyframes spin{to{transform:rotate(360deg)}}</style></defs><rect class="wheel" x="50" y="50" width="10" height="50"/></svg>`},
		{"label", `<svg><text x="10" y="10" font-size="12px">private</text><circle cx="60" cy="60" r="25"><animate attributeName="cx" values="60;100;60" dur=".8s" repeatCount="indefinite"/></circle></svg>`},
		{"shadow", `<svg><defs><filter id="shadow"><feGaussianBlur stdDeviation="2"/></filter></defs><circle filter="url(#shadow)" cx="60" cy="60" r="25"><animate attributeName="cx" values="60;100;60" dur="1s"/></circle></svg>`},
		{"named defs", `<svg><defs id="effects"><filter id="shadow"><feGaussianBlur stdDeviation="2"/></filter></defs><circle filter="url(#shadow)" cx="60" cy="60" r="25"><animate attributeName="cx" values="60;100;60" dur="1s"/></circle></svg>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg, category := parseDetectionSVG(tc.input)
			require.Empty(t, category)
			require.NotEmpty(t, svg)
			if strings.Contains(tc.input, "<filter") {
				require.Contains(t, svg, `filter="url(#shadow)"`)
			}
			for _, dropped := range []string{"private", "<text", ".caption", "--page-bg"} {
				require.NotContains(t, svg, dropped)
			}
			require.Equal(t, svg, sanitizeDetectionSVG(svg))
			require.True(t, detectionSVGHasAnimation(svg))
			data, uniform, err := renderDetectionPNG(t.Context(), svg)
			require.NoError(t, err)
			require.False(t, uniform)
			_, err = png.Decode(bytes.NewReader(data))
			require.NoError(t, err)
		})
	}
}

func TestChannelDetectionIgnoredContentDoesNotProveAnimation(t *testing.T) {
	for _, svg := range []string{
		`<svg><circle r="12"/><g><text>caption</text><animateTransform attributeName="transform" type="rotate" from="0" to="360" dur="1s"/></g></svg>`,
		`<svg><circle r="12"/><g opacity="0"><rect width="5" height="5"><animate attributeName="x" values="0;10" dur="1s"/></rect></g></svg>`,
		`<svg><circle r="12"/><style>.hidden{opacity:0;animation:spin 1s infinite}@keyframes spin{to{transform:rotate(360deg)}}</style><g class="hidden"><rect width="5" height="5"/></g></svg>`,
	} {
		require.NotEmpty(t, sanitizeDetectionSVG(svg))
		require.False(t, detectionSVGHasAnimation(svg))
	}
	_, _, err := renderDetectionPNG(t.Context(), `<svg><defs><circle cx="30" cy="30" r="20"/></defs><rect width="10" height="10"/></svg>`)
	require.ErrorIs(t, err, errDetectionRaster)
	_, uniform, err := renderDetectionPNG(t.Context(), `<svg><defs><filter id="s"><feDropShadow dx="1"/></filter></defs><rect filter="url(#s)" width="25" height="25"/></svg>`)
	require.NoError(t, err)
	require.False(t, uniform)
}

func TestChannelDetectionTransparentElementsCountOnlyWhenOpacityCanChange(t *testing.T) {
	for _, tc := range []struct {
		name string
		svg  string
		want bool
	}{
		{"SMIL fade-in target", `<svg><rect width="15" height="15"/><circle cx="60" cy="60" r="10" opacity="0"><animate attributeName="opacity" values="0;1;0" dur="1s" repeatCount="indefinite"/></circle></svg>`, true},
		{"SMIL fade-in ancestor", `<svg><rect width="15" height="15"/><g opacity="0"><animate attributeName="opacity" values="0;1;0" dur="1s" repeatCount="indefinite"/><circle cx="60" cy="60" r="10"/></g></svg>`, true},
		{"CSS fade-in target", `<svg><style>.fade{opacity:0;animation:fade 1s infinite}@keyframes fade{from{opacity:0}to{opacity:1}}</style><rect width="15" height="15"/><circle class="fade" cx="60" cy="60" r="10"/></svg>`, true},
		{"CSS fade-in ancestor", `<svg><style>.fade{opacity:0;animation:fade 1s infinite}@keyframes fade{from{opacity:0}to{opacity:1}}</style><rect width="15" height="15"/><g class="fade"><circle cx="60" cy="60" r="10"/></g></svg>`, true},
		{"CSS paused forever-transparent target", `<svg><style>.fade{opacity:0;animation:fade 1s infinite paused}@keyframes fade{from{opacity:0}to{opacity:1}}</style><rect width="15" height="15"/><circle class="fade" cx="60" cy="60" r="10"/></svg>`, false},
		{"unrelated SMIL motion on transparent target", `<svg><rect width="15" height="15"/><circle cx="60" cy="60" r="10" opacity="0"><animate attributeName="cx" values="60;90" dur="1s" repeatCount="indefinite"/></circle></svg>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg, category := parseDetectionSVG(tc.svg)
			require.Empty(t, category)
			require.NotEmpty(t, svg)
			require.Equal(t, tc.want, detectionSVGHasAnimation(svg))
		})
	}
}

func TestChannelDetectionDecorationPolicy(t *testing.T) {
	for _, content := range []string{
		`<text onclick="bad()">caption</text>`,
		`<text><script>bad()</script></text>`,
		`<text style="fill:url(https://example.invalid)">caption</text>`,
		`<text><animate attributeName="x" from="1" to="2" dur="1s"/></text>`,
		`<defs><filter id="a"><feImage href="https://example.invalid"/></filter></defs>`,
		`<defs><filter id="a"><feDropShadow onload="bad()"/></filter></defs>`,
		`<defs><filter id="a"><feGaussianBlur stdDeviation="20000"/></filter></defs>`,
		`<g filter="url(https://example.invalid)"/>`,
		`<g filter="url(#missing)"/>`,
		`<defs><filter id="a"><feDropShadow><script/></feDropShadow></filter></defs>`,
		strings.Repeat(`<text>caption</text>`, 500),
	} {
		require.Empty(t, sanitizeDetectionSVG(`<svg>`+content+`<circle r="10"/></svg>`))
	}
	for _, input := range []string{
		`<svg><g><text>caption only</text></g></svg>`,
		`<svg><defs><filter id="a"><feGaussianBlur stdDeviation="1"/></filter></defs></svg>`,
		`<html><style>.caption{background:url(https://example.invalid)}</style><svg><circle r="10"/></svg></html>`,
		`<html><style>.caption{fill:url(https://example.invalid)}</style><svg><circle r="10"/></svg></html>`,
		`<html><style>.wheel{animation:var(--bad)}</style><svg><circle class="wheel" r="10"/></svg></html>`,
	} {
		require.Empty(t, sanitizeDetectionSVG(input))
	}
}

func TestChannelDetectionRejectionDetails(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`<svg><foreignObject/></svg>`, "svg_active_content"},
		{`<svg><use href="#private"/></svg>`, "svg_reference"},
		{`<svg><clipPath/></svg>`, "svg_clipping"},
		{`<svg><privateTag/></svg>`, "svg_element"},
		{`<svg>` + strings.Repeat(`<circle r="1"/>`, 500) + `</svg>`, "svg_node_limit"},
		{`<html><style>.wheel{private-prop:privateValue}</style><svg><circle class="wheel" r="10"/></svg></html>`, "svg_document_declaration"},
	} {
		svg, category := parseDetectionSVG(tc.input)
		require.Empty(t, svg)
		require.Equal(t, tc.want, category)
	}
}

func TestChannelDetectionStaticRequestAndPartialResponse(t *testing.T) {
	for _, tc := range []struct{ name, fields, status string }{
		{"token limit", `"incomplete_details":{"reason":"max_output_tokens"},`, "completed"},
		{"item incomplete", "", "incomplete"},
		{"response error", `"error":{"message":"private"},`, "completed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newDetectionFixture(t)
				calls := 0
				gateway := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					var request struct {
						Input, Instructions string
						Limit               int `json:"max_output_tokens"`
					}
					require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
					require.Contains(t, request.Input, "Draw a recognizable pelican riding a bicycle.")
					require.Contains(t, request.Input, "embedded assets or animation.")
					require.Equal(t, 4096, request.Limit)
					require.Empty(t, request.Instructions)
					<-r.Context().Done()
					_, _ = io.WriteString(w, `{"status":"completed",`+tc.fields+`"output":[{"type":"message","role":"assistant","status":"`+tc.status+`","content":[{"type":"output_text","text":"<svg><circle r='1'/></svg>"}]}]}`)
				})
				sample := s.runSample(t.Context(), gateway, s.cfg.Groups[0], detectionTestCurrent, &detectionRoundBudget{})
				require.Equal(t, 1, calls)
				require.Equal(t, "error", sample.Pelican)
				require.Equal(t, "invalid_response", sample.GenerationFailure)
				require.Empty(t, sample.SVG)
				require.False(t, sample.generationTimedOut)
				require.False(t, sample.completedMissingSVG)
			})
		})
	}
}

const detectionSelectorHTML = `<html><head><style>
.panel .caption,footer > span {color:purple}
rect {fill:red}
.wheel {animation:spin 1s linear infinite}
@keyframes spin {to{transform:rotate(360deg)}}
</style></head><body><svg viewBox="0 0 100 100"><g id="bike"><g class="wheels">
<rect x="10" y="10" width="30" height="30" class="wheel front"/>
</g></g></svg></body></html>`

const detectionInertAnchorSVG = `<svg viewBox="0 0 100 100"><a><rect x="10" y="10" width="30" height="30" fill="red">
<animateTransform attributeName="transform" type="translate" values="0 0;10 0;0 0" dur="1s" repeatCount="indefinite"/>
</rect></a></svg>`

func TestChannelDetectionStandaloneDrawing(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		moving      bool
	}{
		{"HTML cascade", detectionSelectorHTML, true},
		{"ignored wrapper pseudo", `<html><style>svg > circle:hover{fill:red}</style><svg><circle fill="red" r="10"/></svg></html>`, false},
		{"inert grouping", detectionInertAnchorSVG, true},
		{"inline wins", strings.Replace(detectionSelectorHTML, `<rect `, `<rect style="animation-play-state:paused" `, 1), false},
		{"page ancestry", strings.Replace(detectionSelectorHTML, "rect {fill:red}", "body {fill:red}", 1), true},
		{"equal specificity", strings.Replace(detectionSelectorHTML, ".wheel {animation:spin 1s linear infinite}", ".wheel {animation:spin 1s linear infinite}.wheel {fill:blue;animation-play-state:paused}", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg, category := parseDetectionSVG(tc.input)
			require.Empty(t, category)
			require.NotEmpty(t, svg)
			require.Equal(t, svg, sanitizeDetectionSVG(svg))
			require.NotContains(t, svg, ".caption")
			require.NotContains(t, svg, "<a>")
			require.Equal(t, tc.moving, detectionSVGHasAnimation(svg))
			data, uniform, err := renderDetectionPNG(t.Context(), svg)
			require.NoError(t, err)
			require.False(t, uniform)
			frame, err := png.Decode(bytes.NewReader(data))
			require.NoError(t, err)
			r, _, b, _ := frame.At(96, 96).RGBA()
			switch tc.name {
			case "equal specificity":
				require.Greater(t, b, r)
			case "HTML cascade", "inert grouping":
				require.Greater(t, r, b)
			}
		})
	}
}

func TestChannelDetectionStandaloneDrawingRejections(t *testing.T) {
	for _, input := range []string{
		`<svg><a href="#bike"><circle id="bike" r="10"/></a></svg>`,
		`<svg><a href="https://example.invalid/"><circle r="10"/></a></svg>`,
		`<svg><a><script/></a><circle r="10"/></svg>`,
		`<svg><image href="https://example.invalid/image.png"/><circle r="10"/></svg>`,
		`<svg><foreignObject/><circle r="10"/></svg>`,
		`<html><style>` + strings.Repeat("svg > circle{fill:red}", 101) + `</style><svg><circle r="10"/></svg></html>`,
		`<html><style>.panel .caption{fill:url(https://example.invalid/)}</style><svg><circle r="10"/></svg></html>`,
		strings.TrimSuffix(detectionInertAnchorSVG, "</svg>"),
		detectionInertAnchorSVG + detectionInertAnchorSVG,
		`<svg><g/></svg>`,
		`<svg><g><animateTransform attributeName="transform" type="translate" from="0 0" to="10 10" dur="1s"/></g></svg>`,
		`<svg><circle r="10"><animate attributeName="r"><script/></animate></circle></svg>`,
		`<svg><style>.wheel{animation:spin 1s infinite}@keyframes spin{to{transform:rotate(360deg)}}</style><rect class="wheel" width="50" height="10"/></svg>`,
		`<svg><rect width="50" height="10" style="animation:spin 1s infinite"/></svg>`,
	} {
		s := newDetectionFixture(t)
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			answer, err := json.Marshal(input)
			require.NoError(t, err)
			_, _ = io.WriteString(w, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":`+string(answer)+`}]}]}`)
		})
		sample := s.runSample(t.Context(), handler, s.cfg.Groups[0], detectionTestCurrent, &detectionRoundBudget{})
		require.Empty(t, sample.SVG, input)
		require.Equal(t, "svg_rejected", sample.GenerationFailure)
		require.True(t, sample.localDrawingRejected)
		require.False(t, sample.generationTimedOut)
		require.False(t, sample.completedMissingSVG)
		require.Nil(t, sample.VisionEvidence)
	}
}
