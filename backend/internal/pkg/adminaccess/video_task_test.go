package adminaccess

import "testing"

func TestVideoTaskReconciliationScope(t *testing.T) {
	for _, p := range []string{"usage.read", "usage.video_tasks.read", "usage.video_tasks.reconcile"} {
		policy := Policy{GlobalPermissions: []string{p}}
		route := "/api/v1/admin/usage/video-tasks/:ref"
		if RouteAllowed(policy, "GET", route) != (p == "usage.video_tasks.read") || RouteAllowed(policy, "POST", route+"/reconcile") != (p == "usage.video_tasks.reconcile") {
			t.Fatalf("unexpected authorization for %s", p)
		}
	}
}
