package domain

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestTicketReplyTransitions(t *testing.T) {
	for _, tc := range []struct {
		status, visibility, requested, want string
		admin, invalid                      bool
	}{
		{"pending", "public", "", "in_progress", true, false},
		{"pending", "internal", "", "pending", true, false},
		{"waiting_user", "public", "", "pending", false, false},
		{"resolved", "public", "", "pending", false, false},
		{"closed", "public", "", "", false, true},
		{"closed", "public", "", "", true, true},
		{"pending", "internal", "resolved", "", true, true},
		{"pending", "internal", "", "", false, true},
		{"pending", "public", "resolved", "", false, true},
	} {
		t.Run(tc.status+"/"+tc.visibility+"/"+tc.requested, func(t *testing.T) {
			got, err := TicketReplyStatus(tc.status, tc.admin, tc.visibility, tc.requested)
			if tc.invalid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestTicketUpdateTransitions(t *testing.T) {
	require.NoError(t, ValidateTicketStatusChange("resolved", "pending", false, "still failing"))
	require.Error(t, ValidateTicketStatusChange("waiting_user", "pending", false, "changed"))
	require.Error(t, ValidateTicketStatusChange("closed", "in_progress", true, "reopen"))
	require.Error(t, ValidateTicketStatusChange("closed", "pending", true, ""))
	require.NoError(t, ValidateTicketStatusChange("closed", "pending", true, "reopen"))
	require.Error(t, ValidateTicketStatusChange("pending", "closed", false, ""))
}

func TestTicketUpdateJSONTracksAdminOnlyFields(t *testing.T) {
	var update TicketUpdate
	require.NoError(t, json.Unmarshal([]byte(`{"version":2,"assignee_id":null,"priority":"","category_id":0}`), &update))
	require.True(t, update.AssigneeSet)
	require.True(t, update.AdminFieldsSet)
	require.Error(t, json.Unmarshal([]byte(`{"version":2,"unexpected":true}`), &update))
	require.NoError(t, json.Unmarshal([]byte(`{"version":3,"status":"closed","reason":"done"}`), &update))
	require.False(t, update.AdminFieldsSet)
	require.False(t, update.AssigneeSet)
}

func TestResolvedTicketRequiresExplicitReopen(t *testing.T) {
	require.Error(t, ValidateTicketStatusChange("resolved", "in_progress", true, ""))
	_, err := TicketReplyStatus("resolved", true, "public", "waiting_user")
	require.Error(t, err)
	require.NoError(t, ValidateTicketStatusChange("resolved", "pending", true, "reopen"))
}
func TestClosedTicketUserReopen(t *testing.T) {
	require.NoError(t, ValidateTicketStatusChange("closed", "pending", false, "still needs help"))
	require.Error(t, ValidateTicketStatusChange("closed", "in_progress", false, "still needs help"))
	require.Error(t, ValidateTicketStatusChange("closed", "pending", false, ""))
}
