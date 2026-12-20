package web

import "github.com/gin-gonic/gin"

// DefaultNoIndex protects backend responses, including setups and builds
// without the embedded frontend. The HTML renderer removes the header only
// for explicitly indexable pages and existing static assets.
func DefaultNoIndex() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Robots-Tag", "noindex, nofollow")
		c.Next()
	}
}
