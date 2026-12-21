package admin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func bindNarrowSettings(c *gin.Context, input any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(input) != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "Invalid settings payload")
		return false
	}
	return true
}

func (h *SettingHandler) GetHomePresentation(c *gin.Context) {
	s, err := h.settingService.GetAllSettings(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, service.HomePresentationPatch{CompactHomeEnabled: &s.CompactHomeEnabled, CustomHomeEnabled: &s.CustomHomeEnabled, CustomHomeTemplate: &s.CustomHomeTemplate})
}

func (h *SettingHandler) PatchHomePresentation(c *gin.Context) {
	var patch service.HomePresentationPatch
	if !bindNarrowSettings(c, &patch) {
		return
	}
	if !response.ErrorFrom(c, h.settingService.PatchHomePresentation(c.Request.Context(), patch)) {
		response.Success(c, nil)
	}
}

func (h *SettingHandler) GetModelPlazaPresentation(c *gin.Context) {
	s, err := h.settingService.GetAllSettings(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, service.ModelPlazaPatch{Enabled: &s.ModelPlazaEnabled, ShowOfficialPricing: &s.ModelPlazaShowOfficialPricing, RequireAuth: &s.ModelPlazaRequireAuth, Description: &s.ModelPlazaDescription, SiteDisplayCurrency: &s.SiteDisplayCurrency})
}

func (h *SettingHandler) PatchModelPlazaPresentation(c *gin.Context) {
	var patch service.ModelPlazaPatch
	if !bindNarrowSettings(c, &patch) {
		return
	}
	if !response.ErrorFrom(c, h.settingService.PatchModelPlaza(c.Request.Context(), patch)) {
		response.Success(c, nil)
	}
}

func (h *SettingHandler) GetChannelMonitorPresentation(c *gin.Context) {
	s, err := h.settingService.GetAllSettings(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, service.ChannelMonitorPresentationPatch{HideThroughput: &s.ChannelMonitorHideThroughput, ShowQuota: &s.ChannelMonitorShowQuota, HideUserRanking: &s.ChannelMonitorHideUserRanking})
}

func (h *SettingHandler) PatchChannelMonitorPresentation(c *gin.Context) {
	var patch service.ChannelMonitorPresentationPatch
	if !bindNarrowSettings(c, &patch) {
		return
	}
	if !response.ErrorFrom(c, h.settingService.PatchChannelMonitorPresentation(c.Request.Context(), patch)) {
		response.Success(c, nil)
	}
}

func (h *SettingHandler) GetAdaptiveScheduling(c *gin.Context) {
	s, err := h.settingService.GetAllSettings(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"enabled": s.GatewayAdaptiveSchedulingEnabled})
}

func (h *SettingHandler) SetAdaptiveScheduling(c *gin.Context) {
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !bindNarrowSettings(c, &input) {
		return
	}
	if input.Enabled == nil {
		response.BadRequest(c, "Enabled is required")
		return
	}
	if !response.ErrorFrom(c, h.settingService.SetAdaptiveScheduling(c.Request.Context(), *input.Enabled)) {
		response.Success(c, nil)
	}
}

func (h *SettingHandler) GetRechargeQuickAmounts(c *gin.Context) {
	s, err := h.paymentConfigService.GetPaymentConfig(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"quick_amounts": s.QuickAmounts})
}

func (h *SettingHandler) SetRechargeQuickAmounts(c *gin.Context) {
	var input struct {
		QuickAmounts *[]float64 `json:"quick_amounts"`
	}
	if !bindNarrowSettings(c, &input) {
		return
	}
	if input.QuickAmounts == nil {
		response.BadRequest(c, "Quick amounts are required")
		return
	}
	if !response.ErrorFrom(c, h.paymentConfigService.UpdatePaymentConfig(c.Request.Context(), service.UpdatePaymentConfigRequest{QuickAmounts: input.QuickAmounts})) {
		response.Success(c, nil)
	}
}

func (h *SettingHandler) GetRechargeActualPayment(c *gin.Context) {
	s, err := h.paymentConfigService.GetPaymentConfig(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"actual_payment_credit": s.ActualPaymentCredit})
}

func (h *SettingHandler) SetRechargeActualPayment(c *gin.Context) {
	var input struct {
		ActualPaymentCredit *bool `json:"actual_payment_credit"`
	}
	if !bindNarrowSettings(c, &input) {
		return
	}
	if input.ActualPaymentCredit == nil {
		response.BadRequest(c, "Actual payment credit is required")
		return
	}
	if !response.ErrorFrom(c, h.paymentConfigService.UpdatePaymentConfig(c.Request.Context(), service.UpdatePaymentConfigRequest{ActualPaymentCredit: input.ActualPaymentCredit})) {
		response.Success(c, nil)
	}
}

func (h *SettingHandler) GetPassiveMonitorRuntime(c *gin.Context) {
	s, err := h.settingService.GetAllSettings(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"enabled": s.ChannelMonitorEnabled, "mode": s.ChannelMonitorMode})
}

func (h *SettingHandler) SetPassiveMonitorRuntime(c *gin.Context) {
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !bindNarrowSettings(c, &input) {
		return
	}
	if input.Enabled == nil {
		response.BadRequest(c, "Enabled is required")
		return
	}
	if !response.ErrorFrom(c, h.settingService.SetPassiveMonitorRuntime(c.Request.Context(), *input.Enabled)) {
		response.Success(c, nil)
	}
}

func (h *SettingHandler) GetDetectionFeature(c *gin.Context) {
	s, err := h.settingService.GetAllSettings(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"enabled": s.ChannelDetectionFeature != ""})
}

func (h *SettingHandler) SetDetectionFeature(c *gin.Context) {
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !bindNarrowSettings(c, &input) {
		return
	}
	if input.Enabled == nil {
		response.BadRequest(c, "Enabled is required")
		return
	}
	if !response.ErrorFrom(c, h.settingService.SetDetectionFeature(c.Request.Context(), *input.Enabled)) {
		response.Success(c, nil)
	}
}
