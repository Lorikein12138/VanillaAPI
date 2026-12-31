//go:build embed

package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seoFixture() map[string]any {
	return map[string]any{
		"site_name": "Gateway", "model_plaza_enabled": true,
		"model_plaza_description": "Available models",
		"seo": map[string]any{
			"index_enabled": true, "home_title": "Gateway <title> __CSP_NONCE_VALUE__",
			"home_description": `Description "quoted" </script><script>alert(1)</script>`,
			"canonical_origin": "https://example.test", "social_image_url": "https://example.test/logo.png?a=1&b=2",
		},
	}
}

func seoRouter(t *testing.T, provider PublicSettingsProvider) (*FrontendServer, *gin.Engine) {
	t.Helper()
	server, err := NewFrontendServer(provider)
	require.NoError(t, err)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(middleware.CSPNonceKey, c.GetHeader("X-Test-Nonce"))
		c.Header("Vary", "Origin")
		c.Next()
	})
	router.Use(server.Middleware())
	router.GET("/new-gateway-endpoint", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	return server, router
}

func seoRequest(router *gin.Engine, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Host = "evil.test"
	r.Header.Set("X-Forwarded-Host", "evil.test")
	router.ServeHTTP(w, r)
	return w
}

func TestSEOPublicRoutes(t *testing.T) {
	_, router := seoRouter(t, &mockSettingsProvider{settings: seoFixture()})
	for _, tc := range []struct{ path, canonical string }{
		{"/", "/home"}, {"/home?utm_campaign=1", "/home"}, {"/model-plaza?search=gpt", "/model-plaza"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := seoRequest(router, tc.path)
			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			assert.Contains(t, body, `content="index, follow"`)
			assert.Contains(t, body, `rel="canonical" href="https://example.test`+tc.canonical+`"`)
			for _, tag := range []string{`property="og:title"`, `property="og:description"`, `property="og:url"`, `name="twitter:card"`, `property="og:image"`, `application/ld+json`} {
				assert.Contains(t, body, tag)
			}
			assert.NotContains(t, body, "evil.test")
			assert.NotContains(t, body, "</script><script>alert(1)</script>")
			assert.Empty(t, w.Header().Get("X-Robots-Tag"))
			if tc.canonical == "/home" {
				assert.Contains(t, body, `<title>Gateway &lt;title&gt; __CSP_NONCE_VALUE__</title>`)
				assert.Contains(t, body, `"@type":"WebSite"`)
			} else {
				assert.Contains(t, body, `<title>Model Plaza - Gateway</title>`)
				assert.Contains(t, body, `name="description" content="Available models"`)
				assert.Contains(t, body, `"@type":"WebPage"`)
			}
		})
	}
}

func TestSEONoindexAndNotFound(t *testing.T) {
	_, router := seoRouter(t, &mockSettingsProvider{settings: seoFixture()})
	for _, path := range []string{"/login", "/dashboard", "/workbench", "/profile/creations", "/admin/settings", "/tickets", "/admin/tickets?id=1", "/custom/test", "/legal/1", "/legal/arbitrary%2Fdocument", "/model-plaza?embedded=1", "/unrecognized", "/admin/not-real", "/custom/a/b"} {
		t.Run(path, func(t *testing.T) {
			w := seoRequest(router, path)
			if path == "/workbench" || path == "/profile/creations" || path == "/unrecognized" || path == "/admin/not-real" || path == "/custom/a/b" {
				assert.Equal(t, 404, w.Code)
			} else {
				assert.Equal(t, 200, w.Code)
			}
			assert.Contains(t, w.Body.String(), `content="noindex, nofollow"`)
			assert.Contains(t, w.Header().Get("X-Robots-Tag"), "noindex")
			for _, tag := range []string{`rel="canonical"`, `property="og:`, `name="twitter:`, `application/ld+json`} {
				assert.NotContains(t, w.Body.String(), tag)
			}
		})
	}
	for _, path := range []string{"/api/unknown", "/api/v1/workbench/status", "/v3", "/v3/other", "/images", "/.well-known/unknown", "/contents/generations/unknown", "/assets/missing.js", "/missing.png", "/new-gateway-endpoint"} {
		w := seoRequest(router, path)
		if path == "/new-gateway-endpoint" {
			assert.Equal(t, 200, w.Code)
			assert.JSONEq(t, `{"ok":true}`, w.Body.String())
		} else {
			assert.Equal(t, 404, w.Code)
		}
		assert.Contains(t, w.Header().Get("X-Robots-Tag"), "noindex")
		assert.NotContains(t, w.Body.String(), `window.__APP_CONFIG__`)
	}
	w := seoRequest(router, "/index.html")
	assert.Equal(t, 308, w.Code)
	assert.Equal(t, "/home", w.Header().Get("Location"))
}

func TestSEOSettingsPolicyAndSitemap(t *testing.T) {
	provider := &mockSettingsProvider{settings: seoFixture()}
	server, router := seoRouter(t, provider)
	for _, tc := range []struct {
		name                            string
		mutate                          func(map[string]any)
		home, plaza                     bool
		publicHome, publicPlaza, origin bool
	}{
		{"enabled", func(map[string]any) {}, true, true, true, true, true},
		{"backend mode", func(s map[string]any) { s["backend_mode_enabled"] = true }, false, false, false, false, true},
		{"plaza disabled", func(s map[string]any) { s["model_plaza_enabled"] = false }, true, false, true, false, true},
		{"plaza auth", func(s map[string]any) { s["model_plaza_require_auth"] = true }, true, false, true, false, true},
		{"index disabled", func(s map[string]any) { s["seo"].(map[string]any)["index_enabled"] = false }, false, false, true, true, true},
		{"no origin", func(s map[string]any) { s["seo"].(map[string]any)["canonical_origin"] = "" }, false, false, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := seoFixture()
			tc.mutate(s)
			provider.settings = s
			server.InvalidateCache()
			for _, page := range []struct {
				path          string
				index, public bool
			}{{"/home", tc.home, tc.publicHome}, {"/model-plaza", tc.plaza, tc.publicPlaza}} {
				w := seoRequest(router, page.path)
				assert.Equal(t, page.index, w.Header().Get("X-Robots-Tag") == "")
				assert.Equal(t, page.public && tc.origin, strings.Contains(w.Body.String(), `rel="canonical"`))
				assert.Equal(t, page.public && tc.origin, strings.Contains(w.Body.String(), `property="og:url"`))
				assert.Equal(t, page.public && tc.origin, strings.Contains(w.Body.String(), `application/ld+json`))
				assert.Equal(t, page.public, strings.Contains(w.Body.String(), `property="og:image"`))
				assert.Equal(t, page.public, strings.Contains(w.Body.String(), `name="twitter:card"`))
				if page.public {
					if page.path == "/home" {
						assert.Contains(t, w.Body.String(), `<title>Gateway &lt;title&gt; __CSP_NONCE_VALUE__</title>`)
						assert.Contains(t, w.Body.String(), `name="description" content="Description`)
					} else {
						assert.Contains(t, w.Body.String(), `<title>Model Plaza - Gateway</title>`)
						assert.Contains(t, w.Body.String(), `name="description" content="Available models"`)
					}
				}
				if !page.index {
					assert.Contains(t, w.Body.String(), `content="noindex, nofollow"`)
				}
			}
			sitemap := seoRequest(router, "/sitemap.xml")
			require.Equal(t, 200, sitemap.Code)
			assert.Contains(t, sitemap.Header().Get("Content-Type"), "xml")
			assert.Equal(t, tc.home, strings.Contains(sitemap.Body.String(), "https://example.test/home"))
			assert.Equal(t, tc.plaza, strings.Contains(sitemap.Body.String(), "https://example.test/model-plaza"))
			robots := seoRequest(router, "/robots.txt")
			require.Equal(t, 200, robots.Code)
			assert.Contains(t, robots.Body.String(), "User-agent: *\nDisallow:\n")
			assert.Equal(t, tc.home, strings.Contains(robots.Body.String(), "Sitemap: https://example.test/sitemap.xml"))
		})
	}
}

func TestSEORouteETagAndNonce(t *testing.T) {
	_, router := seoRouter(t, &mockSettingsProvider{settings: seoFixture()})
	home := seoRequest(router, "/home")
	plaza := seoRequest(router, "/model-plaza")
	assert.NotEqual(t, home.Header().Get("ETag"), plaza.Header().Get("ETag"))
	for _, tc := range []struct {
		path, nonce string
		status      int
	}{{"/model-plaza", "", 200}, {"/home", "", 304}, {"/home", "fresh-nonce", 200}, {"/missing", "", 404}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		r.Header.Set("If-None-Match", home.Header().Get("ETag"))
		r.Header.Set("X-Test-Nonce", tc.nonce)
		router.ServeHTTP(w, r)
		assert.Equal(t, tc.status, w.Code)
		if tc.nonce != "" {
			assert.Contains(t, w.Body.String(), `nonce="fresh-nonce"`)
			assert.Contains(t, w.Body.String(), `__CSP_NONCE_VALUE__</title>`)
		}
	}
}

type delayedSEOProvider struct {
	first            atomic.Bool
	entered, release chan struct{}
}

func (p *delayedSEOProvider) GetPublicSettingsForInjection(ctx context.Context) (any, error) {
	s := seoFixture()
	if p.first.CompareAndSwap(false, true) {
		close(p.entered)
		<-p.release
	} else {
		s["backend_mode_enabled"] = true
	}
	return s, nil
}
func TestSEOInvalidationRejectsInFlightStaleSettings(t *testing.T) {
	p := &delayedSEOProvider{entered: make(chan struct{}), release: make(chan struct{})}
	server, router := seoRouter(t, p)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- seoRequest(router, "/home") }()
	<-p.entered
	server.InvalidateCache()
	fresh := seoRequest(router, "/home")
	close(p.release)
	stale := <-done
	assert.Contains(t, fresh.Header().Get("X-Robots-Tag"), "noindex")
	assert.Contains(t, stale.Header().Get("X-Robots-Tag"), "noindex")
	assert.Contains(t, seoRequest(router, "/home").Header().Get("X-Robots-Tag"), "noindex")
}

func TestSEOFailedSettingsDoNotPopulateCache(t *testing.T) {
	provider := &mockSettingsProvider{err: context.DeadlineExceeded}
	_, router := seoRouter(t, provider)
	failed := seoRequest(router, "/home")
	assert.Contains(t, failed.Header().Get("X-Robots-Tag"), "noindex")
	assert.Empty(t, failed.Header().Get("ETag"))
	failedSitemap := seoRequest(router, "/sitemap.xml")
	assert.NotContains(t, failedSitemap.Body.String(), "<loc>")
	provider.err, provider.settings = nil, seoFixture()
	assert.Empty(t, seoRequest(router, "/home").Header().Get("X-Robots-Tag"))
}

func TestSEOHEADUsesGetStatusAndHeaders(t *testing.T) {
	_, router := seoRouter(t, &mockSettingsProvider{settings: seoFixture()})
	for _, path := range []string{"/home", "/private-test", "/robots.txt", "/sitemap.xml"} {
		get := seoRequest(router, path)
		head := httptest.NewRecorder()
		router.ServeHTTP(head, httptest.NewRequest(http.MethodHead, path, nil))
		assert.Equal(t, get.Code, head.Code)
		assert.Equal(t, get.Header().Get("Content-Type"), head.Header().Get("Content-Type"))
		assert.Equal(t, get.Header().Get("X-Robots-Tag"), head.Header().Get("X-Robots-Tag"))
		assert.Empty(t, head.Body.String())
	}
}

func TestSEOKnownRoutesMatchVueRouter(t *testing.T) {
	source, err := os.ReadFile("../../../frontend/src/router/index.ts")
	require.NoError(t, err)
	_, definitions, found := strings.Cut(string(source), "const routes: RouteRecordRaw[] = [")
	require.True(t, found)
	definitions, _, found = strings.Cut(definitions, "const router = createRouter(")
	require.True(t, found)
	paths := vueRoutePaths(definitions)
	require.Greater(t, len(paths), 50)
	_, router := seoRouter(t, &mockSettingsProvider{settings: seoFixture()})
	for _, path := range paths {
		if path == "/:pathMatch(.*)*" {
			continue
		}
		if strings.Contains(path, ":") {
			path = regexp.MustCompile(`:[A-Za-z]+`).ReplaceAllString(path, "arbitrary-document.id")
		}
		t.Run(path, func(t *testing.T) {
			w := seoRequest(router, path)
			require.Equal(t, 200, w.Code)
			assert.Equal(t, path == "/" || path == "/home" || path == "/model-plaza", w.Header().Get("X-Robots-Tag") == "")
			if path == "/setup" {
				assert.Equal(t, 200, seoRequest(router, path+"/").Code)
			}
		})
	}
}

func vueRoutePaths(definitions string) []string {
	// Vue routes declare paths and aliases as strings, or arrays of strings
	// for aliases. Match multiline arrays as well as single-line values.
	literal := `'[^']*'|"[^"]*"`
	fields := regexp.MustCompile(`(?m)^\s*(?:path|alias):\s*(\[(?:[^\]])*\]|(?:` + literal + `))`)
	stringsInField := regexp.MustCompile(literal)
	var paths []string
	for _, field := range fields.FindAllStringSubmatch(definitions, -1) {
		for _, value := range stringsInField.FindAllString(field[1], -1) {
			paths = append(paths, value[1:len(value)-1])
		}
	}
	return paths
}

func TestVueRoutePathsIncludesSingleAndArrayAliases(t *testing.T) {
	definitions := `{
		path: '/first',
		alias: "/first-alias",
		name: 'unrelated',
	}, {
		path: "/second",
		alias: ['/second-alias', "/third-alias"],
	}, {
		path: '/third',
		alias: [
			'/fourth-alias',
			"/fifth-alias",
		],
	}`
	assert.Equal(t, []string{
		"/first", "/first-alias",
		"/second", "/second-alias", "/third-alias",
		"/third", "/fourth-alias", "/fifth-alias",
	}, vueRoutePaths(definitions))
}

func TestSEOPlazaLocaleUsesRequestLanguageAndIsolatesETag(t *testing.T) {
	settings := seoFixture()
	settings["model_plaza_description"] = ""
	provider := &mockSettingsProvider{settings: settings}
	server, router := seoRouter(t, provider)
	for _, tc := range []struct{ accept, locale, title, description string }{
		{"", "en", "Model Plaza", "Browse available models and pricing by group"},
		{"en-US,zh;q=0.8", "en", "Model Plaza", "Browse available models and pricing by group"},
		{"fr,zh;q=0.9", "en", "Model Plaza", "Browse available models and pricing by group"},
		{"zh-Hant,en;q=0.7", "zh", "模型广场", "按分组浏览可用模型与价格"},
		{"en;q=0.3,zh-CN;q=0.9", "zh", "模型广场", "按分组浏览可用模型与价格"},
		{"zh;q=0,en;q=1", "en", "Model Plaza", "Browse available models and pricing by group"},
	} {
		t.Run(tc.accept, func(t *testing.T) {
			w := requestLanguage(router, "/model-plaza", tc.accept, "")
			require.Equal(t, http.StatusOK, w.Code)
			assert.Contains(t, w.Body.String(), `<html lang="`+tc.locale+`">`)
			assert.Contains(t, w.Body.String(), "<title>"+tc.title+" - Gateway</title>")
			assert.Contains(t, w.Body.String(), `name="description" content="`+tc.description+`"`)
			assert.Contains(t, w.Body.String(), `property="og:title" content="`+tc.title+` - Gateway"`)
			assert.Contains(t, w.Body.String(), `name="twitter:description" content="`+tc.description+`"`)
			assert.Contains(t, w.Header().Values("Vary"), "Accept-Language")
			assert.Contains(t, w.Header().Values("Vary"), "Origin")
		})
	}
	en := requestLanguage(router, "/model-plaza", "en", "")
	zh := requestLanguage(router, "/model-plaza", "zh", en.Header().Get("ETag"))
	assert.Equal(t, http.StatusOK, zh.Code)
	assert.NotEqual(t, en.Header().Get("ETag"), zh.Header().Get("ETag"))
	assert.Equal(t, http.StatusNotModified, requestLanguage(router, "/model-plaza", "zh", zh.Header().Get("ETag")).Code)
	settings["model_plaza_description"] = "  自定义 description  "
	server.InvalidateCache()
	for _, lang := range []string{"en", "zh"} {
		w := requestLanguage(router, "/model-plaza", lang, "")
		assert.Contains(t, w.Body.String(), `name="description" content="自定义 description"`)
	}
}

func requestLanguage(router *gin.Engine, path, language, etag string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Accept-Language", language)
	r.Header.Set("If-None-Match", etag)
	router.ServeHTTP(w, r)
	return w
}
