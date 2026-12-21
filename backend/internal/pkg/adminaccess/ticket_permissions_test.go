package adminaccess

import "testing"

func TestTicketPermissionRoutes(t *testing.T) {
	cases := []struct{ permission, method, path string }{
		{"tickets.read", "GET", "/tickets/:id"},
		{"tickets.create", "POST", "/tickets"},
		{"tickets.reply", "POST", "/tickets/:id/messages"},
		{"tickets.note", "POST", "/tickets/:id/messages"},
		{"tickets.manage", "PATCH", "/tickets/:id"},
		{"tickets.attachments.read", "GET", "/tickets/:id/attachments/:attachment_id"},
		{"tickets.settings.read", "GET", "/tickets/settings"},
		{"tickets.settings.write", "PUT", "/tickets/settings"},
	}
	for _, tc := range cases {
		t.Run(tc.permission, func(t *testing.T) {
			p := Policy{GlobalPermissions: []string{tc.permission}}
			if err := ValidatePolicy(p); err != nil {
				t.Fatal(err)
			}
			if !RouteAllowed(p, tc.method, "/api/v1/admin"+tc.path) {
				t.Fatal("permission missing")
			}
			if RouteAllowed(Policy{GlobalPermissions: []string{"users.read", "payment.read"}}, tc.method, "/api/v1/admin"+tc.path) {
				t.Fatal("unrelated permission admitted")
			}
		})
	}
}
