//go:build embed

package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	htmlpkg "html"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

const (
	// NonceHTMLPlaceholder is the placeholder for nonce in HTML script tags
	NonceHTMLPlaceholder = "__CSP_NONCE_VALUE__"
)

//go:embed all:dist
var frontendFS embed.FS

// PublicSettingsProvider is an interface to fetch public settings
type PublicSettingsProvider interface {
	GetPublicSettingsForInjection(ctx context.Context) (any, error)
}

// FrontendServer serves the embedded frontend with settings injection
type FrontendServer struct {
	distFS      fs.FS
	fileServer  http.Handler
	baseHTML    []byte
	cache       *HTMLCache
	settings    PublicSettingsProvider
	overrideDir string // local file override directory
}

// NewFrontendServer creates a new frontend server with settings injection
func NewFrontendServer(settingsProvider PublicSettingsProvider) (*FrontendServer, error) {
	distFS, err := fs.Sub(frontendFS, "dist")
	if err != nil {
		return nil, err
	}

	// Read base HTML once
	file, err := distFS.Open("index.html")
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	baseHTML, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}

	cache := NewHTMLCache()

	return &FrontendServer{
		distFS:      distFS,
		fileServer:  http.FileServer(http.FS(distFS)),
		baseHTML:    baseHTML,
		cache:       cache,
		settings:    settingsProvider,
		overrideDir: filepath.Join("data", "public"),
	}, nil
}

// InvalidateCache invalidates the HTML cache (call when settings change)
func (s *FrontendServer) InvalidateCache() {
	if s != nil && s.cache != nil {
		s.cache.Invalidate()
	}
}

// Middleware returns the Gin middleware handler
func (s *FrontendServer) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestPath := c.Request.URL.Path
		if bypassFrontend(c) {
			return
		}
		if requestPath == "/robots.txt" || requestPath == "/sitemap.xml" {
			template := s.getTemplate(c)
			serveSEOProtocol(c, template.SEO)
			return
		}
		if redirectPublicAlias(c) {
			return
		}
		cleanPath := strings.TrimPrefix(requestPath, "/")
		if knownSPAPath(c.Request.URL.EscapedPath()) {
			s.serveIndexHTML(c)
			return
		}
		if s.fileExists(cleanPath) {
			c.Writer.Header().Del("X-Robots-Tag")
			if s.tryServeOverride(c, cleanPath) {
				return
			}
			applyStaticAssetCacheHeaders(c.Writer.Header(), cleanPath)
			s.fileServer.ServeHTTP(c.Writer, c.Request)
			c.Abort()
			return
		}
		if isEmbeddedAssetPath(cleanPath) {
			serveMissingAsset(c)
			return
		}
		if staticAssetPath(requestPath) {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		s.serveIndexHTML(c)
	}
}

// Gin knows the matched backend route before running middleware. New API
// routes therefore cannot accidentally fall into SPA HTML. Unmatched API
// namespaces also retain Gin's normal 404 response.
func bypassFrontend(c *gin.Context) bool {
	c.Header("X-Robots-Tag", "noindex, nofollow")
	if c.FullPath() != "" || shouldBypassEmbeddedFrontend(c.Request.URL.Path) ||
		(c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead) {
		c.Next()
		return true
	}
	return false
}

func redirectPublicAlias(c *gin.Context) bool {
	requestPath := c.Request.URL.Path
	alias := strings.ToLower(strings.TrimSuffix(requestPath, "/"))
	if alias == "/index.html" {
		alias = "/home"
	}
	if (alias == "/home" || alias == "/model-plaza") && requestPath != alias {
		if c.Request.URL.RawQuery != "" {
			alias += "?" + c.Request.URL.RawQuery
		}
		c.Redirect(http.StatusPermanentRedirect, alias)
		c.Abort()
		return true
	}
	return false
}

func staticAssetPath(requestPath string) bool {
	return requestPath == "/assets" || strings.HasPrefix(requestPath, "/assets/") || path.Ext(requestPath) != ""
}

func (s *FrontendServer) fileExists(path string) bool {
	info, err := fs.Stat(s.distFS, path)
	return err == nil && !info.IsDir()
}

// tryServeOverride checks if a local override file exists and serves it.
// Files in overrideDir take precedence over embedded files.
func (s *FrontendServer) tryServeOverride(c *gin.Context, cleanPath string) bool {
	return tryServeOverrideFile(c, s.overrideDir, cleanPath)
}

func (s *FrontendServer) getTemplate(c *gin.Context) *CachedHTML {
	cached, version := s.cache.Get()
	if cached != nil {
		return cached
	}
	fallback := &CachedHTML{Content: s.baseHTML}
	if s.settings == nil {
		return fallback
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	settings, err := s.settings.GetPublicSettingsForInjection(ctx)
	if err != nil {
		return fallback
	}
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return fallback
	}
	var config seoConfig
	if err := json.Unmarshal(settingsJSON, &config); err != nil {
		return fallback
	}
	entry := &CachedHTML{Content: s.injectSettings(settingsJSON), SEO: config, SettingsLoaded: true}
	if !s.cache.Set(entry, version) {
		// A settings change occurred during the fetch. Its older permissions
		// cannot repopulate the cache or make this response indexable.
		return fallback
	}
	return entry
}

func (s *FrontendServer) serveIndexHTML(c *gin.Context) {
	template := s.getTemplate(c)
	status := http.StatusOK
	locale := requestLocale(c.Request.Header)
	var page pageSEO
	if knownSPAPath(c.Request.URL.EscapedPath()) {
		page = template.SEO.page(c.Request.URL.Path, c.Request.URL.Query(), locale)
	} else {
		status = http.StatusNotFound
	}
	if !page.indexable {
		c.Header("X-Robots-Tag", "noindex, nofollow")
	} else {
		c.Writer.Header().Del("X-Robots-Tag")
	}
	nonce := middleware.GetNonceFromContext(c)
	content := replaceNoncePlaceholder(renderPageSEO(template.Content, page), nonce)
	content = bytes.Replace(content, []byte(`<html lang="zh-CN">`), []byte(`<html lang="`+locale+`">`), 1)
	c.Writer.Header().Add("Vary", "Accept-Language")
	applyHTMLNoCacheHeaders(c.Writer.Header())
	if status == http.StatusOK && template.SettingsLoaded {
		etag := htmlETag(content)
		c.Header("ETag", etag)
		// A document with a different request nonce cannot be reused.
		if nonce == "" && c.GetHeader("If-None-Match") == etag {
			c.Status(http.StatusNotModified)
			c.Abort()
			return
		}
	}
	writePage(c, status, "text/html; charset=utf-8", content)
}

func (s *FrontendServer) injectSettings(settingsJSON []byte) []byte {
	// Create the script tag to inject with nonce placeholder
	// The placeholder will be replaced with actual nonce at request time
	script := []byte(`<script nonce="` + NonceHTMLPlaceholder + `">window.__APP_CONFIG__=` + string(settingsJSON) + `;</script>`)

	// Inject before </head>
	headClose := []byte("</head>")
	result := bytes.Replace(s.baseHTML, headClose, append(script, headClose...), 1)

	// Apply custom branding before the browser paints the static defaults.
	result = injectSiteTitle(result, settingsJSON)
	result = injectSiteFavicon(result, settingsJSON)

	return result
}

// injectSiteFavicon replaces the static favicon with a configured, browser-safe image URL.
func injectSiteFavicon(html, settingsJSON []byte) []byte {
	var cfg struct {
		SiteLogo string `json:"site_logo"`
	}
	if err := json.Unmarshal(settingsJSON, &cfg); err != nil {
		return html
	}

	logoURL := safeImageURL(cfg.SiteLogo)
	if logoURL == "" {
		return html
	}

	linkStart := bytes.Index(html, []byte(`<link rel="icon"`))
	if linkStart == -1 {
		return html
	}
	linkEndOffset := bytes.IndexByte(html[linkStart:], '>')
	if linkEndOffset == -1 {
		return html
	}
	linkEnd := linkStart + linkEndOffset + 1
	replacement := []byte(`<link rel="icon" href="` + htmlpkg.EscapeString(logoURL) + `" />`)

	var buf bytes.Buffer
	buf.Write(html[:linkStart])
	buf.Write(replacement)
	buf.Write(html[linkEnd:])
	return buf.Bytes()
}

func safeImageURL(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
		return trimmed
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "data:image/") {
		return trimmed
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ""
	}
	return trimmed
}

// injectSiteTitle replaces the static <title> in HTML with the configured site name.
// This ensures the browser tab shows the correct title before JS executes.
func injectSiteTitle(html, settingsJSON []byte) []byte {
	var cfg struct {
		SiteName string `json:"site_name"`
	}
	if err := json.Unmarshal(settingsJSON, &cfg); err != nil || cfg.SiteName == "" {
		return html
	}

	return replaceTitle(html, cfg.SiteName+" - AI API Gateway")
}

// replaceNoncePlaceholder replaces the nonce placeholder with actual nonce value
func replaceNoncePlaceholder(html []byte, nonce string) []byte {
	return bytes.ReplaceAll(html, []byte(`nonce="`+NonceHTMLPlaceholder+`"`), []byte(`nonce="`+nonce+`"`))
}

// ServeEmbeddedFrontend returns a middleware for serving embedded frontend
// This is the legacy function for backward compatibility when no settings provider is available
func ServeEmbeddedFrontend() gin.HandlerFunc {
	server, err := NewFrontendServer(nil)
	if err != nil {
		return func(c *gin.Context) {
			if !bypassFrontend(c) {
				c.AbortWithStatus(http.StatusNotFound)
			}
		}
	}
	return server.Middleware()
}

func serveMissingAsset(c *gin.Context) {
	c.Header("Cache-Control", missingAssetCacheControl)
	c.String(http.StatusNotFound, "asset not found")
	c.Abort()
}

// tryServeOverrideFile is a standalone version of tryServeOverride for legacy usage.
func tryServeOverrideFile(c *gin.Context, overrideDir, cleanPath string) bool {
	if overrideDir == "" {
		return false
	}
	filePath := filepath.Join(overrideDir, filepath.Clean("/"+cleanPath))
	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() {
		return false
	}
	c.File(filePath)
	c.Abort()
	return true
}

func shouldBypassEmbeddedFrontend(path string) bool {
	trimmed := strings.TrimSpace(path)
	for _, namespace := range []string{"/api", "/v1", "/v1beta", "/v3", "/backend-api", "/antigravity", "/.well-known", "/images", "/models", "/files", "/responses", "/custom-voices", "/videos", "/contents/generations"} {
		if trimmed == namespace || strings.HasPrefix(trimmed, namespace+"/") {
			return true
		}
	}
	return (trimmed != "/setup/" && strings.HasPrefix(trimmed, "/setup/")) ||
		trimmed == "/health" ||
		trimmed == "/chat/completions" ||
		trimmed == "/embeddings" ||
		trimmed == "/messages/count_tokens" ||
		trimmed == "/alpha/search" ||
		trimmed == "/web_search" ||
		trimmed == "/x_search" ||
		trimmed == "/tts" ||
		trimmed == "/stt" ||
		trimmed == "/realtime"
}

func HasEmbeddedFrontend() bool {
	_, err := frontendFS.ReadFile("dist/index.html")
	return err == nil
}
