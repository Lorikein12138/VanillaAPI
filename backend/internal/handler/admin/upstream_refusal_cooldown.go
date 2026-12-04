package admin

import (
	"errors"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamrefusal"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

const refusalStoreUnavailable = "Upstream refusal cooldown storage is temporarily unavailable"

func GetUpstreamRefusalCooldown(c *gin.Context) {
	rules := upstreamrefusal.FromContext(c.Request.Context())
	if rules == nil {
		response.Error(c, http.StatusServiceUnavailable, refusalStoreUnavailable)
		return
	}
	config, err := rules.GetConfig(c.Request.Context())
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, refusalStoreUnavailable)
		return
	}
	response.Success(c, config)
}

func UpdateUpstreamRefusalCooldown(c *gin.Context) {
	middleware.SetAuditAction(c, "upstream_refusal_cooldown.update")
	var config upstreamrefusal.Config
	if err := c.ShouldBindJSON(&config); err != nil {
		response.BadRequest(c, "Invalid upstream refusal cooldown configuration")
		return
	}
	if err := config.Validate(); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	rules := upstreamrefusal.FromContext(c.Request.Context())
	if rules == nil {
		response.Error(c, http.StatusServiceUnavailable, refusalStoreUnavailable)
		return
	}
	saved, err := rules.SaveConfig(c.Request.Context(), config)
	if errors.Is(err, upstreamrefusal.ErrConflict) {
		response.Error(c, http.StatusConflict, "Reload upstream refusal cooldown settings before saving")
		return
	}
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, refusalStoreUnavailable)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"config_version": saved.Version})
	response.Success(c, saved)
}

func ListUpstreamRefusalCooldowns(c *gin.Context) {
	rules := upstreamrefusal.FromContext(c.Request.Context())
	if rules == nil {
		response.Error(c, http.StatusServiceUnavailable, refusalStoreUnavailable)
		return
	}
	page, limit := response.ParsePagination(c)
	items, total, err := rules.List(c.Request.Context(), (page-1)*limit, limit)
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, refusalStoreUnavailable)
		return
	}
	response.Paginated(c, items, total, page, limit)
}

func ClearUpstreamRefusalCooldown(c *gin.Context) {
	middleware.SetAuditAction(c, "upstream_refusal_cooldown.clear")
	rules := upstreamrefusal.FromContext(c.Request.Context())
	if rules == nil {
		response.Error(c, http.StatusServiceUnavailable, refusalStoreUnavailable)
		return
	}
	id := c.Param("id")
	err := rules.Clear(c.Request.Context(), id)
	if errors.Is(err, upstreamrefusal.ErrInvalidKey) {
		response.BadRequest(c, "Invalid upstream refusal cooldown ID")
		return
	}
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, refusalStoreUnavailable)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"cooldown_id": id})
	response.Success(c, nil)
}
