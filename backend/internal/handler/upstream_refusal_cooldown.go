package handler

import (
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamrefusal"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func refusalSelectionError(c *gin.Context, err error) *upstreamrefusal.Limited {
	var limited *upstreamrefusal.Limited
	if !errors.As(err, &limited) {
		return nil
	}
	c.Header("Retry-After", limited.RetryAfter())
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalPolicyDenied)
	return limited
}
