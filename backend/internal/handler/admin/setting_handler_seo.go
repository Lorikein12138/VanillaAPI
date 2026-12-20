package admin

import (
	"log/slog"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *SettingHandler) GetSEOSettings(c *gin.Context) {
	settings, err := h.settingService.GetSEOSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}

func (h *SettingHandler) UpdateSEOSettings(c *gin.Context) {
	var req struct {
		IndexEnabled    *bool  `json:"index_enabled" binding:"required"`
		HomeTitle       string `json:"home_title"`
		HomeDescription string `json:"home_description"`
		CanonicalOrigin string `json:"canonical_origin"`
		SocialImageURL  string `json:"social_image_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	updated, err := h.settingService.SetSEOSettings(c.Request.Context(), service.SEOSettings{
		IndexEnabled:    *req.IndexEnabled,
		HomeTitle:       req.HomeTitle,
		HomeDescription: req.HomeDescription,
		CanonicalOrigin: req.CanonicalOrigin,
		SocialImageURL:  req.SocialImageURL,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	role, _ := middleware.GetUserRoleFromContext(c)
	slog.Info("SEO settings updated", "audit", true, "user_id", subject.UserID, "role", role, "changed", []string{service.SettingKeySEO})
	response.Success(c, updated)
}
