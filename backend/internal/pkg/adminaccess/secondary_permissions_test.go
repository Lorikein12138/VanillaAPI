package adminaccess

import "testing"

func TestSecondaryDevelopmentPermissions(t *testing.T) {
	tests := []struct{ id, method, route string }{
		{"channels.read", "GET", "/channels"},
		{"channels.write", "PUT", "/channels/:id"},
		{"channels.pricing.read", "GET", "/channels/pricing/sync-models"},
		{"scores.read", "GET", "/groups/:id/adaptive-account-scores"},
		{"monitor.passive.read", "GET", "/channel-monitor-v2/matrix"},
		{"monitor.runtime.write", "PUT", "/settings/passive-monitor-runtime"},
		{"monitor.presentation.write", "PUT", "/settings/channel-monitor-presentation"},
		{"detection.feature.write", "PUT", "/settings/detection-feature"},
		{"monitor.passive.errors", "GET", "/channel-monitor-v2/errors"},
		{"monitor.passive.users", "GET", "/channel-monitor-v2/users"},
		{"monitor.passive.config.write", "PUT", "/channel-monitor-v2/config"},
		{"detection.config.read", "GET", "/channel-detection"},
		{"detection.config.write", "PUT", "/channel-detection"},
		{"detection.results.read", "GET", "/channel-detection/results"},
		{"detection.trigger", "POST", "/channel-detection/groups/:id/trigger"},
		{"detection.vision.test", "POST", "/channel-detection/vision/test"},
		{"detection.confirm", "POST", "/channel-detection/groups/:id/samples/:sampleID/confirm"},
		{"seo.read", "GET", "/settings/seo"},
		{"seo.write", "PUT", "/settings/seo"},
		{"site.home.write", "PUT", "/settings/home-presentation"},
		{"site.model-plaza.write", "PUT", "/settings/model-plaza"},
		{"scheduling.adaptive.write", "PUT", "/settings/adaptive-scheduling"},
		{"payment.recharge.quick.write", "PUT", "/settings/recharge-quick-amounts"},
		{"payment.recharge.actual.write", "PUT", "/settings/recharge-actual-payment"},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			policy := Policy{GlobalPermissions: []string{tt.id}}
			if err := ValidatePolicy(policy); err != nil {
				t.Fatal(err)
			}
			if !RouteAllowed(policy, tt.method, "/api/v1/admin"+tt.route) {
				t.Fatal("permission not admitted")
			}
			if RouteAllowed(Policy{GlobalPermissions: []string{"groups.read", "ops.read", "payment.read"}}, tt.method, "/api/v1/admin"+tt.route) {
				t.Fatal("old permissions expanded")
			}
			if RouteAllowed(policy, "PUT", "/api/v1/admin/settings") || RouteAllowed(policy, "GET", "/api/v1/admin/settings/admin-api-key") {
				t.Fatal("broad settings admitted")
			}
		})
	}
}

func TestSecondaryGroupNarrowPermissions(t *testing.T) {
	for _, operation := range []string{"presentation", "peak-pricing", "model-pricing", "multimedia-pricing"} {
		for _, action := range []struct{ method, verb string }{{"GET", "read"}, {"PUT", "write"}} {
			id := "groups." + operation + "." + action.verb
			path := "/api/v1/admin/groups/:id/" + operation
			p := Policy{Rules: []Rule{{Permissions: []string{id}, GroupIDs: []int64{1}, Platforms: []string{"openai"}}}}
			if err := ValidatePolicy(p); err != nil {
				t.Fatal(err)
			}
			if !RouteAllowed(p, action.method, path) {
				t.Fatal(id, "missing route")
			}
			if RouteAllowed(p, "PUT", "/api/v1/admin/groups/:id") || RouteAllowed(p, "PUT", "/api/v1/admin/groups/:id/display-icon") {
				t.Fatal(id, "escaped its scope")
			}
			if RouteAllowed(Policy{GlobalPermissions: []string{"groups.read"}, Rules: []Rule{{Permissions: []string{"groups.models.read", "groups.models.write"}, AllGroups: true}}}, action.method, path) {
				t.Fatal("old permissions expanded")
			}
		}
	}
	icon := Policy{GlobalPermissions: []string{"groups.display-icon.write"}}
	if err := ValidatePolicy(icon); err != nil {
		t.Fatal(err)
	}
	if !RouteAllowed(icon, "PUT", "/api/v1/admin/groups/:id/display-icon") {
		t.Fatal("icon permission wasn't admitted")
	}
	if RouteAllowed(icon, "PUT", "/api/v1/admin/groups/:id/presentation") {
		t.Fatal("icon grant escaped")
	}
}
