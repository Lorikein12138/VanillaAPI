//go:build unit

package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestNarrowSettingsPayloadAndStorageBoundary(t *testing.T) {
	h, repo := newPaymentQuickAmountsSettingHandler(t, map[string]string{
		service.SettingKeySiteName:                         "Private site",
		service.SettingKeyAdminAPIKey:                      "fixture-private-key",
		service.SettingKeyGatewayAdaptiveSchedulingEnabled: "false",
		service.SettingPaymentQuickAmounts:                 "[10]",
	}, true)
	request := func(fn gin.HandlerFunc, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
		fn(c)
		require.NotContains(t, rec.Body.String(), "fixture-private-key")
		return rec
	}
	for _, tc := range []struct {
		handler          gin.HandlerFunc
		body, key, value string
	}{
		{h.PatchHomePresentation, `{"custom_home_enabled":true}`, service.SettingKeyCustomHomeEnabled, "true"},
		{h.PatchModelPlazaPresentation, `{"model_plaza_enabled":true}`, service.SettingKeyModelPlazaEnabled, "true"},
		{h.PatchChannelMonitorPresentation, `{"channel_monitor_hide_throughput":false}`, service.SettingKeyChannelMonitorHideThroughput, "false"},
		{h.SetAdaptiveScheduling, `{"enabled":true}`, service.SettingKeyGatewayAdaptiveSchedulingEnabled, "true"},
		{h.SetPassiveMonitorRuntime, `{"enabled":true}`, service.SettingKeyChannelMonitorEnabled, "true"},
		{h.SetRechargeQuickAmounts, `{"quick_amounts":[25,5]}`, service.SettingPaymentQuickAmounts, "[5,25]"},
		{h.SetRechargeActualPayment, `{"actual_payment_credit":true}`, service.SettingActualPaymentCredit, "true"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			require.Equal(t, 400, request(tc.handler, strings.TrimSuffix(tc.body, "}")+`,"admin_api_key":"overwrite"}`).Code)
			require.Equal(t, 400, request(tc.handler, `{}`).Code)
			require.Equal(t, 400, request(tc.handler, tc.body+` {}`).Code)
			rec := request(tc.handler, tc.body)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			require.Equal(t, tc.value, repo.values[tc.key])
			require.Equal(t, "fixture-private-key", repo.values[service.SettingKeyAdminAPIKey])
			require.Equal(t, "Private site", repo.values[service.SettingKeySiteName])
		})
	}
	require.True(t, h.settingService.IsGatewayAdaptiveSchedulingEnabled(t.Context()))
	require.Equal(t, service.ChannelMonitorModeV2, repo.values[service.SettingKeyChannelMonitorMode])
	require.Equal(t, 200, request(h.SetDetectionFeature, `{"enabled":true}`).Code)
	token := repo.values[service.SettingKeyChannelDetectionFeature]
	require.NotEmpty(t, token)
	require.Equal(t, 200, request(h.SetDetectionFeature, `{"enabled":true}`).Code)
	require.Equal(t, token, repo.values[service.SettingKeyChannelDetectionFeature])
	require.NotContains(t, request(h.GetDetectionFeature, "").Body.String(), token)
	require.Equal(t, 200, request(h.SetDetectionFeature, `{"enabled":false}`).Code)
	require.Empty(t, repo.values[service.SettingKeyChannelDetectionFeature])
	for _, get := range []gin.HandlerFunc{h.GetHomePresentation, h.GetModelPlazaPresentation, h.GetChannelMonitorPresentation, h.GetAdaptiveScheduling, h.GetRechargeActualPayment, h.GetRechargeQuickAmounts} {
		require.Equal(t, 200, request(get, "").Code)
	}
	require.Equal(t, 400, request(h.PatchHomePresentation, `{"custom_home_template":"unknown"}`).Code)
	require.Equal(t, 400, request(h.PatchModelPlazaPresentation, `{"site_display_currency":"unknown"}`).Code)
}

func TestDetectionFeatureEnableRequiresCostAndPolicyGrants(t *testing.T) {
	h, repo := newPaymentQuickAmountsSettingHandler(t, map[string]string{}, true)
	ctx := func(grants ...string) context.Context {
		return adminaccess.WithPrincipal(t.Context(), &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: append([]string{"detection.feature.write"}, grants...)}})
	}
	for _, grants := range [][]string{nil, {"detection.schedule.write"}, {"detection.policy.write"}} {
		require.Equal(t, 403, infraerrors.Code(h.settingService.SetDetectionFeature(ctx(grants...), true)))
		require.Empty(t, repo.values[service.SettingKeyChannelDetectionFeature])
	}
	require.NoError(t, h.settingService.SetDetectionFeature(ctx("detection.schedule.write", "detection.policy.write"), true))
	require.NotEmpty(t, repo.values[service.SettingKeyChannelDetectionFeature])
	require.NoError(t, h.settingService.SetDetectionFeature(ctx(), false))
	require.Empty(t, repo.values[service.SettingKeyChannelDetectionFeature])
}
