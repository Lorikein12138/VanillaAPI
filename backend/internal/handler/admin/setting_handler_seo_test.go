package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type seoHandlerRepo struct{ settingHandlerRepoStub }

func (r *seoHandlerRepo) Set(_ context.Context, key, value string) error {
	r.values[key] = value
	r.setCalls++
	return nil
}

func TestSEOSettingsAdminRoundTrip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &seoHandlerRepo{settingHandlerRepoStub: settingHandlerRepoStub{values: map[string]string{service.SettingKeySiteName: "Brand"}}}
	h := NewSettingHandler(service.NewSettingService(repo, &config.Config{}), nil, nil, nil, nil, nil, nil)
	router := gin.New()
	router.GET("/api/v1/admin/settings/seo", h.GetSEOSettings)
	router.PUT("/api/v1/admin/settings/seo", h.UpdateSEOSettings)
	request := func(method, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/admin/settings/seo", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		return rec
	}
	rec := request(http.MethodGet, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"index_enabled":true`)
	rec = request(http.MethodPut, `{"index_enabled":false,"home_title":"Custom","canonical_origin":"https://example.com/"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"canonical_origin":"https://example.com"`)
	require.Equal(t, 1, repo.setCalls)
	require.Equal(t, "Brand", repo.values[service.SettingKeySiteName])
	rec = request(http.MethodGet, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"home_title":"Custom"`)
	rec = request(http.MethodPut, `{"index_enabled":true,"canonical_origin":"javascript:alert(1)"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, 1, repo.setCalls)
	for _, body := range []string{`null`, `{}`, `{"index_enabled":null}`, `{"home_title":"Accidental overwrite"}`} {
		rec = request(http.MethodPut, body)
		require.Equal(t, http.StatusBadRequest, rec.Code, body)
		require.Equal(t, 1, repo.setCalls)
	}
	// Explicit false and empty overrides remain valid for intentional reset.
	rec = request(http.MethodPut, `{"index_enabled":false,"home_title":"","home_description":"","canonical_origin":"","social_image_url":""}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 2, repo.setCalls)
}
