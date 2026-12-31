package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

func registerGroupDetailRoutes(groups *gin.RouterGroup, h *handler.Handlers, settingService *service.SettingService) {
	groups.GET("/:id/adaptive-account-scores", h.Admin.Group.AdaptiveAccountScores(settingService))
	groups.GET("/:id/presentation", h.Admin.Group.ReadNarrowGroup("presentation"))
	groups.PUT("/:id/presentation", h.Admin.Group.WriteNarrowGroup("presentation"))
	groups.PUT("/:id/display-icon", h.Admin.Group.WriteNarrowGroup("display-icon"))
	groups.GET("/:id/peak-pricing", h.Admin.Group.ReadNarrowGroup("peak-pricing"))
	groups.PUT("/:id/peak-pricing", h.Admin.Group.WriteNarrowGroup("peak-pricing"))
	groups.GET("/:id/model-pricing", h.Admin.Group.ReadNarrowGroup("model-pricing"))
	groups.PUT("/:id/model-pricing", h.Admin.Group.WriteNarrowGroup("model-pricing"))
	groups.GET("/:id/multimedia-pricing", h.Admin.Group.ReadNarrowGroup("multimedia-pricing"))
	groups.PUT("/:id/multimedia-pricing", h.Admin.Group.WriteNarrowGroup("multimedia-pricing"))
}

func registerSiteSettingsRoutes(adminSettings *gin.RouterGroup, h *handler.Handlers) {
	adminSettings.GET("/seo", h.Admin.Setting.GetSEOSettings)
	adminSettings.PUT("/seo", h.Admin.Setting.UpdateSEOSettings)
	adminSettings.GET("/home-presentation", h.Admin.Setting.GetHomePresentation)
	adminSettings.PUT("/home-presentation", h.Admin.Setting.PatchHomePresentation)
	adminSettings.GET("/model-plaza", h.Admin.Setting.GetModelPlazaPresentation)
	adminSettings.PUT("/model-plaza", h.Admin.Setting.PatchModelPlazaPresentation)
	adminSettings.GET("/channel-monitor-presentation", h.Admin.Setting.GetChannelMonitorPresentation)
	adminSettings.PUT("/channel-monitor-presentation", h.Admin.Setting.PatchChannelMonitorPresentation)
	adminSettings.GET("/passive-monitor-runtime", h.Admin.Setting.GetPassiveMonitorRuntime)
	adminSettings.PUT("/passive-monitor-runtime", h.Admin.Setting.SetPassiveMonitorRuntime)
	adminSettings.GET("/detection-feature", h.Admin.Setting.GetDetectionFeature)
	adminSettings.PUT("/detection-feature", h.Admin.Setting.SetDetectionFeature)
	adminSettings.GET("/adaptive-scheduling", h.Admin.Setting.GetAdaptiveScheduling)
	adminSettings.PUT("/adaptive-scheduling", h.Admin.Setting.SetAdaptiveScheduling)
	adminSettings.GET("/recharge-quick-amounts", h.Admin.Setting.GetRechargeQuickAmounts)
	adminSettings.PUT("/recharge-quick-amounts", h.Admin.Setting.SetRechargeQuickAmounts)
	adminSettings.GET("/recharge-actual-payment", h.Admin.Setting.GetRechargeActualPayment)
	adminSettings.PUT("/recharge-actual-payment", h.Admin.Setting.SetRechargeActualPayment)

	adminSettings.GET("/upstream-refusal-cooldown", adminhandler.GetUpstreamRefusalCooldown)
	adminSettings.PUT("/upstream-refusal-cooldown", adminhandler.UpdateUpstreamRefusalCooldown)
	adminSettings.GET("/upstream-refusal-cooldown/active", adminhandler.ListUpstreamRefusalCooldowns)
	adminSettings.DELETE("/upstream-refusal-cooldown/active/:id", adminhandler.ClearUpstreamRefusalCooldown)
}
