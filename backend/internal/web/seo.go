//go:build embed

package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	htmlpkg "html"
	"net/http"
	"net/url"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"golang.org/x/text/language"
)

// Match the routes in frontend/src/router/index.ts, excluding its NotFound
// catch-all. Vue Router matches static paths case-insensitively and accepts
// one trailing slash. Dynamic routes contain exactly one nonempty segment.
func knownSPAPath(path string) bool {
	path = strings.ToLower(strings.TrimSuffix(path, "/"))
	switch path {
	case "", "/index.html", "/home", "/model-plaza", "/group-detection", "/setup", "/login", "/register", "/email-verify",
		"/auth/callback", "/auth/oauth/callback", "/auth/linuxdo/callback", "/auth/wechat/callback", "/auth/wechat/payment/callback", "/auth/dingtalk/callback",
		"/auth/dingtalk/email-completion", "/auth/oidc/callback", "/forgot-password", "/reset-password", "/key-usage",
		"/dashboard", "/keys", "/workbench", "/batch-image", "/docs/batch-image", "/usage", "/redeem", "/affiliate", "/available-channels", "/settings/mcp", "/oauth/mcp/authorize",
		"/profile", "/profile/creations", "/subscriptions", "/purchase", "/orders", "/payment/qrcode", "/payment/result", "/payment/stripe", "/payment/airwallex", "/payment/stripe-popup",
		"/admin", "/admin/dashboard", "/admin/ops", "/admin/audit-logs", "/admin/users", "/admin/groups", "/admin/channels",
		"/admin/channels/detection", "/admin/channels/pricing", "/admin/channels/monitor", "/monitor", "/admin/subscriptions", "/admin/accounts",
		"/admin/account-scores", "/admin/plugins", "/admin/announcements", "/admin/proxies", "/admin/redeem", "/admin/promo-codes", "/admin/settings",
		"/admin/risk-control", "/admin/prompt-audit", "/admin/usage", "/admin/affiliates", "/admin/affiliates/invites", "/admin/affiliates/rebates",
		"/admin/affiliates/transfers", "/admin/orders/dashboard", "/admin/orders", "/admin/orders/plans", "/admin/settings/seo", "/tickets", "/admin/tickets":
		return true
	}
	for _, prefix := range []string{"/custom/", "/legal/"} {
		if id, ok := strings.CutPrefix(path, prefix); ok && id != "" && !strings.ContainsRune(id, '/') {
			return true
		}
	}
	return false
}

type seoConfig struct {
	SEO                   *service.SEOSettings `json:"seo"`
	SiteName              string               `json:"site_name"`
	BackendModeEnabled    bool                 `json:"backend_mode_enabled"`
	ModelPlazaEnabled     bool                 `json:"model_plaza_enabled"`
	ModelPlazaRequireAuth bool                 `json:"model_plaza_require_auth"`
	ModelPlazaDescription string               `json:"model_plaza_description"`
}

type pageSEO struct {
	visible     bool
	indexable   bool
	title       string
	description string
	canonical   string
	image       string
	siteName    string
	schemaType  string
}

func (s seoConfig) page(path string, query url.Values, locale string) pageSEO {
	if s.SEO == nil || s.BackendModeEnabled {
		return pageSEO{}
	}
	page := pageSEO{visible: true, image: s.SEO.SocialImageURL, siteName: s.SiteName}
	var canonicalPath string
	switch path {
	case "/", "/home":
		page.title, page.description = s.SEO.HomeTitle, s.SEO.HomeDescription
		canonicalPath, page.schemaType = "/home", "WebSite"
	case "/model-plaza":
		if !s.ModelPlazaEnabled || s.ModelPlazaRequireAuth || query.Get("embedded") == "1" {
			return pageSEO{}
		}
		page.title = "Model Plaza"
		if locale == "zh" {
			page.title = "模型广场"
		}
		if s.SiteName != "" {
			page.title += " - " + s.SiteName
		}
		page.description = strings.Join(strings.Fields(s.ModelPlazaDescription), " ")
		if page.description == "" {
			page.description = "Browse available models and pricing by group"
			if locale == "zh" {
				page.description = "按分组浏览可用模型与价格"
			}
		}
		canonicalPath, page.schemaType = "/model-plaza", "WebPage"
	default:
		return pageSEO{}
	}
	if s.SEO.CanonicalOrigin != "" {
		page.canonical = s.SEO.CanonicalOrigin + canonicalPath
	}
	page.indexable = s.SEO.IndexEnabled && page.canonical != ""
	return page
}

// Match the browser's locale fallback: the preferred language selects Chinese
// only when it has a Chinese primary language, otherwise English. The client
// applies a saved locale from localStorage during initialization.
func requestLocale(header http.Header) string {
	tags, _, err := language.ParseAcceptLanguage(strings.Join(header.Values("Accept-Language"), ","))
	if err == nil && len(tags) > 0 {
		base, _ := tags[0].Base()
		if base.String() == "zh" {
			return "zh"
		}
	}
	return "en"
}

func renderPageSEO(html []byte, page pageSEO) []byte {
	if !page.visible {
		return insertHead(html, `<meta name="robots" content="noindex, nofollow">`)
	}
	var head strings.Builder
	meta := func(attr, key, value string) {
		if value != "" {
			head.WriteString(`<meta ` + attr + `="` + key + `" content="` + htmlpkg.EscapeString(value) + `">`)
		}
	}
	robots := "noindex, nofollow"
	if page.indexable {
		robots = "index, follow"
	}
	meta("name", "robots", robots)
	meta("name", "description", page.description)
	if page.canonical != "" {
		head.WriteString(`<link rel="canonical" href="` + htmlpkg.EscapeString(page.canonical) + `">`)
	}
	meta("property", "og:type", "website")
	meta("property", "og:site_name", page.siteName)
	meta("property", "og:title", page.title)
	meta("property", "og:description", page.description)
	meta("property", "og:url", page.canonical)
	meta("property", "og:image", page.image)
	card := "summary"
	if page.image != "" {
		card = "summary_large_image"
	}
	meta("name", "twitter:card", card)
	meta("name", "twitter:title", page.title)
	meta("name", "twitter:description", page.description)
	meta("name", "twitter:image", page.image)
	if page.canonical != "" {
		data := map[string]string{"@context": "https://schema.org", "@type": page.schemaType, "name": page.title, "url": page.canonical, "description": page.description}
		// The payload consists entirely of strings. json.Marshal escapes HTML
		// delimiters, including any script-closing text in administrator settings.
		structured, _ := json.Marshal(data)
		head.WriteString(`<script type="application/ld+json" nonce="` + NonceHTMLPlaceholder + `">` + string(structured) + `</script>`)
	}
	return insertHead(replaceTitle(html, page.title), head.String())
}

func insertHead(html []byte, content string) []byte {
	return bytes.Replace(html, []byte("</head>"), []byte(content+"</head>"), 1)
}

func replaceTitle(html []byte, title string) []byte {
	start := bytes.Index(html, []byte("<title>"))
	end := bytes.Index(html, []byte("</title>"))
	if start < 0 || end <= start || title == "" {
		return html
	}
	var result bytes.Buffer
	result.Write(html[:start])
	result.WriteString("<title>" + htmlpkg.EscapeString(title) + "</title>")
	result.Write(html[end+len("</title>"):])
	return result.Bytes()
}

func serveSEOProtocol(c *gin.Context, settings seoConfig) {
	applyHTMLNoCacheHeaders(c.Writer.Header())
	var locations []string
	for _, path := range []string{"/home", "/model-plaza"} {
		if page := settings.page(path, nil, "en"); page.indexable {
			locations = append(locations, page.canonical)
		}
	}
	if c.Request.URL.Path == "/robots.txt" {
		body := "User-agent: *\nDisallow:\n"
		if len(locations) > 0 {
			body += "Sitemap: " + settings.SEO.CanonicalOrigin + "/sitemap.xml\n"
		}
		writePage(c, http.StatusOK, "text/plain; charset=utf-8", []byte(body))
		return
	}
	type sitemapURL struct {
		Loc string `xml:"loc"`
	}
	sitemap := struct {
		XMLName xml.Name     `xml:"urlset"`
		XMLNS   string       `xml:"xmlns,attr"`
		URLs    []sitemapURL `xml:"url"`
	}{XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, loc := range locations {
		sitemap.URLs = append(sitemap.URLs, sitemapURL{Loc: loc})
	}
	body, _ := xml.Marshal(sitemap)
	writePage(c, http.StatusOK, "application/xml; charset=utf-8", append([]byte(xml.Header), body...))
}

func htmlETag(content []byte) string {
	hash := sha256.Sum256(content)
	return `"` + hex.EncodeToString(hash[:]) + `"`
}

func writePage(c *gin.Context, status int, contentType string, content []byte) {
	if c.Request.Method == http.MethodHead {
		c.Header("Content-Type", contentType)
		c.Status(status)
		c.Writer.WriteHeaderNow()
	} else {
		c.Data(status, contentType, content)
	}
	c.Abort()
}
