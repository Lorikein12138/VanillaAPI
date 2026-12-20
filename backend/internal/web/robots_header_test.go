//go:build unit || embed

package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestDefaultNoIndexForBackendWithoutEmbeddedFrontend(t *testing.T) {
	r := gin.New()
	r.Use(DefaultNoIndex())
	r.GET("/health", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/api/v1/private", func(c *gin.Context) { c.Status(http.StatusUnauthorized) })
	for _, path := range []string{"/health", "/api/v1/private", "/not-found"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, "noindex, nofollow", w.Header().Get("X-Robots-Tag"))
	}
}
