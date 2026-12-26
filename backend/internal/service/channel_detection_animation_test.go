package service

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelDetectionAnimatedHTML(t *testing.T) {
	html := "Here is the animation:\n" + "```html\n" + `<!DOCTYPE html><html><head><style>
body { margin: 0; }
.wheel { fill: red; animation: spin 2s linear infinite; transform-origin: 20px 20px; }
@keyframes spin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }
</style></head><body><svg viewBox="0 0 100 100"><circle class="wheel" cx="20" cy="20" r="10"/>
<g transform="translate(20 20)"><rect width="15" height="10" fill="green"/>
<animateTransform attributeName="transform" type="rotate" from="0" to="360" dur="2s" repeatCount="indefinite"/>
</g></svg></body></html>` + "\n```"
	svg := sanitizeDetectionSVG(html)
	require.NotEmpty(t, svg)
	require.Contains(t, svg, "@keyframes spin")
	require.Contains(t, svg, "animateTransform")
	require.Contains(t, svg, "class=\"wheel\"")
	require.NotContains(t, svg, "<html")
	require.Equal(t, svg, sanitizeDetectionSVG(svg))
	data, uniform, err := renderDetectionPNG(t.Context(), svg)
	require.NoError(t, err)
	require.False(t, uniform)
	image, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	r, g, b, _ := image.At(72, 72).RGBA()
	require.Greater(t, r, g)
	require.Greater(t, r, b)
}

func TestChannelDetectionAnimationRejectsUnsafeContent(t *testing.T) {
	for _, input := range []string{
		`<svg><circle r="1"><animate attributeName="href" values="https://example.invalid" dur="1s"/></circle></svg>`,
		`<svg><circle r="1"><animate attributeName="fill" values="red;url(https://example.invalid)" dur="1s"/></circle></svg>`,
		`<svg><circle r="1"><animate attributeName="r" from="1" to="2" begin="other.click" dur="1s"/></circle></svg>`,
		`<svg><style>@import url(https://example.invalid);</style><circle r="1"/></svg>`,
		`<svg><style>.a{fill:u\72l(https://example.invalid)}</style><circle class="a" r="1"/></svg>`,
		`<svg><style>@keyframes spin{to{background-image:url(https://example.invalid)}}</style><circle r="1"/></svg>`,
		`<svg><circle style="animation:spin 2s infinite;fill:url(https://example.invalid)" r="1"/></svg>`,
		`<html><svg><script>alert(1)</script></svg></html>`,
		`<html><svg><circle r="1"/></svg><svg><circle r="2"/></svg></html>`,
	} {
		require.Empty(t, sanitizeDetectionSVG(input), input)
	}
}

func TestChannelDetectionCrocodileScoring(t *testing.T) {
	for _, test := range []struct {
		answer string
		want   channelDetectionQuality
	}{
		{"coherent,long,tail,pair,joined,pedal,seen,mounted,both,grip", detectionQualityNormal},
		{"coherent,long,tail,pair,joined,pedal,seen,mounted,both,free", detectionQualityNormal},
		{"coherent,long,tail,pair,joined,pedal,seen,mounted,dangle,grip", detectionQualitySuspected},
		{"missing,long,tail,pair,joined,pedal,seen,mounted,both,grip", detectionQualityObvious},
		{"coherent,long,unclear,pair,joined,pedal,seen,mounted,both,grip", detectionQualitySuspected},
	} {
		score, err := detectionCrocodileVisionQuality(t.Context(), detectionVisionOpenAI, test.answer)
		require.NoError(t, err)
		require.Equal(t, test.want, score.quality())
		require.Equal(t, "crocodile-riding-v1", score.RulesVersion)
		require.NotEmpty(t, score.Observations.Crocodile)
		require.Empty(t, score.Observations.Bird)
		require.NotNil(t, score.Subscores.Crocodile)
	}
	_, err := detectionCrocodileVisionQuality(t.Context(), detectionVisionOpenAI, "coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip")
	require.ErrorIs(t, err, errDetectionVisionResponse)
	_, err = detectionCrocodileVisionQuality(t.Context(), detectionVisionOpenAI, "coherent,long,tail,pair,joined,pedal,seen,mounted,unsupported,grip")
	require.ErrorIs(t, err, errDetectionVisionResponse)
}

func TestChannelDetectionAnimationMotionAndUnsafeNestedStyle(t *testing.T) {
	svg := sanitizeDetectionSVG(`<svg><circle cx="50" cy="50" r="10" fill="red"><animateMotion path="M0 0 L100 0" dur="3s" repeatCount="indefinite"/><animate attributeName="r" values="10;20;10" dur="1s" repeatCount="indefinite"/></circle></svg>`)
	require.Contains(t, svg, "<animateMotion")
	require.Contains(t, svg, "values=\"10;20;10\"")
	require.Equal(t, svg, sanitizeDetectionSVG(svg))
	_, uniform, err := renderDetectionPNG(t.Context(), svg)
	require.NoError(t, err)
	require.False(t, uniform)
	require.Empty(t, sanitizeDetectionSVG(`<svg><style><script>bad</script></style><circle r="1"/></svg>`))
	require.Empty(t, sanitizeDetectionSVG(`<svg><circle r="1"><animateMotion path="M0 0 L1 1" rotate="foo123" dur="2s"/></circle></svg>`))
}
func TestChannelDetectionBlankBasePoseIsNotAnObviousFailure(t *testing.T) {
	svg := `<svg><circle cx="40" cy="40" r="25" opacity="0"><animate attributeName="opacity" from="0" to="1" dur="2s" repeatCount="indefinite"/></circle></svg>`
	_, _, err := renderDetectionPNG(t.Context(), svg)
	require.ErrorIs(t, err, errDetectionRaster)
}
func TestChannelDetectionCSSBaseTransform(t *testing.T) {
	svg := `<svg viewBox="0 0 100 100"><style>.moving { fill:red; transform: translate(40px, 20px) rotate(90deg); transform-origin: 10px 10px; transform-box: view-box; }</style><rect class="moving" x="10" y="10" width="12" height="5"/></svg>`
	data, uniform, err := renderDetectionPNG(t.Context(), svg)
	require.NoError(t, err)
	require.False(t, uniform)
	image, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	// Rotation about (10,10), then translation places the rectangle
	// at x=45..50, y=30..42 in the viewBox.
	r, g, b, _ := image.At(230, 170).RGBA()
	require.Greater(t, r, g)
	require.Greater(t, r, b)
	r, g, b, _ = image.At(55, 55).RGBA()
	require.Equal(t, r, g)
	require.Equal(t, r, b)
	_, _, err = renderDetectionPNG(t.Context(), `<svg><rect class="shape" width="20" height="30"/><style>.shape{transform:rotate(30deg);transform-box:fill-box;transform-origin:center}</style></svg>`)
	require.ErrorIs(t, err, errDetectionRaster)
}

func TestChannelDetectionWrapperLayoutIgnored(t *testing.T) {
	svg := sanitizeDetectionSVG(`<html><head><style>*{box-sizing:border-box}.container{display:flex}svg{width:100%;height:auto}.wheel{fill:green;animation:spin 2s linear infinite}@keyframes spin{to{transform:rotate(360deg)}}</style></head><body><div class="container"><svg><circle class="wheel" r="10"/></svg></div></body></html>`)
	require.NotEmpty(t, svg)
	require.NotContains(t, svg, "box-sizing")
	require.NotContains(t, svg, "display")
	require.Contains(t, svg, "@keyframes")
}
func TestChannelDetectionDeclaredAnimation(t *testing.T) {
	for _, test := range []struct {
		svg  string
		want bool
	}{
		{`<svg><circle r="1"/></svg>`, false},
		{`<svg><circle r="1"><animate attributeName="r" from="1" to="2" dur="1s"/></circle></svg>`, true},
		{`<svg><circle r="1"><animate attributeName="r" from="1" to="2" dur="1s" begin="100ms" end="500ms"/></circle></svg>`, true},
		{`<svg><style>.wheel{animation:spin 1s infinite}@keyframes spin{to{transform:rotate(360deg)}}</style><circle r="1" class="wheel"/></svg>`, true},
		{`<svg><circle r="1"><animate attributeName="r" from="1" to="1" dur="1s"/></circle></svg>`, false},
		{`<svg><style>.wheel{animation:spin 1s infinite}@keyframes spin{from{transform:rotate(0deg)}to{transform:rotate(360deg)}}</style><circle r="1" class="wheel"/></svg>`, true},
		{`<svg><style>.wheel{animation:spin 0s infinite}@keyframes spin{from{transform:rotate(0deg)}to{transform:rotate(360deg)}}</style><circle r="1" class="wheel"/></svg>`, false},
		{`<svg><style>.wheel{animation:spin 1s infinite}@keyframes spin{from{transform:rotate(0deg)}to{transform:rotate(360deg)}}</style><circle r="1"/></svg>`, false},
		{`<svg><style>.wheel{animation:spin 1s infinite}@keyframes spin{from{transform:rotate(0deg)}to{transform:rotate(360deg)}}.wheel{animation-play-state:paused}</style><circle r="1" class="wheel"/></svg>`, false},
	} {
		require.Equal(t, test.want, detectionSVGHasAnimation(test.svg), test.svg)
	}
}

func TestChannelDetectionInertAnimationCannotRemoveCap(t *testing.T) {
	for _, svg := range []string{
		`<svg><style>.wheel{animation:spin 1s infinite}@keyframes spin{to{transform:rotate(0deg)}}</style><circle r="1" class="wheel"/></svg>`,
		`<svg><circle r="1"><animate attributeName="r" from="1" to="2" dur="1s" begin="500ms" end="100ms"/></circle></svg>`,
		`<svg><circle r="1"><animate attributeName="r" from="1" to="2" dur="0ms"/></circle></svg>`,
		`<svg><animate attributeName="r" from="1" to="2" dur="1s"/><circle r="1"/></svg>`,
		`<svg><defs><circle r="1"><animate attributeName="r" from="1" to="2" dur="1s"/></circle></defs><circle r="1"/></svg>`,
		`<svg><style>.a{animation:spin 1s infinite}@keyframes spin{from{transform:rotate(0deg)}to{transform:rotate(0deg)}}</style><circle class="a" r="1"/></svg>`,
		`<svg><style>#wheel{animation-play-state:paused}.a{animation:spin 1s infinite}@keyframes spin{from{transform:rotate(0deg)}to{transform:rotate(360deg)}}</style><circle id="wheel" class="a" r="1"/></svg>`,
	} {
		require.False(t, detectionSVGHasAnimation(svg), svg)
	}
}

func TestChannelDetectionDrawingIndicatorsProtectUnsupportedOutputs(t *testing.T) {
	for _, output := range []string{
		`<s:svg xmlns:s="http://www.w3.org/2000/svg"><foreignObject/></s:svg>`,
		`<head><style>.bike{}</style></head>`,
		`<body><div>animation</div></body>`,
		`&lt;svg&gt;some drawing&lt;/svg&gt;`,
	} {
		require.True(t, detectionDrawingPresent(output), output)
	}
	require.False(t, detectionDrawingPresent("I cannot create a drawing"))
}

func TestChannelDetectionCommonAnimationMarkup(t *testing.T) {
	for _, tc := range []struct{ name, html, marker string }{
		{"accessible SVG", `<svg viewBox="0 0 100 100" role="img" aria-labelledby="title desc" preserveAspectRatio="xMidYMid meet"><title id="title">Crocodile &amp; bicycle</title><desc id="desc">A moving illustration.</desc><circle cx="20" cy="20" r="10"><animate attributeName="cx" from="20" to="40" dur="2s"/></circle></svg>`, "<animate"},
		{"additive SMIL", `<svg><g transform="translate(20 20)"><circle r="10"/><animateTransform attributeName="transform" attributeType="XML" type="rotate" additive="sum" from="0" to="360" dur="2s" repeatCount="indefinite"/></g></svg>`, `additive="sum"`},
		{"HTML wrapper", `<!DOCTYPE html><html><head><style>.scene{display:grid;place-items:center;padding:12px;border:1px solid}svg{overflow:hidden;aspect-ratio:1}.wheel{animation:spin 2s linear infinite;stroke-dasharray:none}@keyframes spin{to{transform:rotate(360deg)}}</style></head><body><div class="scene"><svg><circle class="wheel" r="10"/></svg></div></body></html>`, "@keyframes spin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg, category := parseDetectionSVG(tc.html)
			require.Empty(t, category)
			require.Contains(t, svg, tc.marker)
			require.True(t, detectionSVGHasAnimation(svg))
			require.Equal(t, svg, sanitizeDetectionSVG(svg))
		})
	}
}

func TestChannelDetectionAnimationRejectionCategories(t *testing.T) {
	for _, tc := range []struct{ input, category string }{
		{`<html><style>@import url(https://example.invalid/style.css);</style><svg><circle r="10"/></svg></html>`, "svg_document_css"},
		{`<svg><title><script/></title><circle r="10"/></svg>`, "svg_metadata"},
		{`<svg><circle href="https://example.invalid" r="10"/></svg>`, "svg_attribute"},
		{`<svg><circle r="10"><animate attributeName="cx" from="0" to="20" begin="other.click" dur="2s"/></circle></svg>`, "svg_animation"},
		{`<svg><style>.wheel{fill:url(https://example.invalid)}</style><circle r="10"/></svg>`, "svg_inline_css"},
	} {
		svg, category := parseDetectionSVG(tc.input)
		require.Empty(t, svg)
		require.Equal(t, tc.category, category)
	}
}
