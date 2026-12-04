package upstreamrefusal

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRefusalCategory(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, payload, category string
		stream, explicit, seen  bool
	}{
		{"root", `{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"cyber"}}`, "cyber", false, false, true},
		{"missing category", `{"stop_reason":"refusal","stop_details":{"type":"refusal"}}`, CategoryUncategorized, false, false, true},
		{"null category", `{"stop_reason":"refusal","stop_details":{"type":"refusal","category":null}}`, CategoryUncategorized, false, false, true},
		{"empty category", `{"stop_reason":"refusal","stop_details":{"type":"refusal","category":""}}`, CategoryUncategorized, false, false, true},
		{"unknown category", `{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"other"}}`, "other", false, false, true},
		{"invalid category type", `{"stop_reason":"refusal","stop_details":{"type":"refusal","category":12}}`, "", false, false, true},
		{"stop reason only", `{"stop_reason":"refusal"}`, "", false, false, false},
		{"details type only", `{"stop_reason":"end_turn","stop_details":{"type":"refusal"}}`, "", false, false, false},
		{"nested response", `{"content":[{"stop_reason":"refusal","stop_details":{"type":"refusal"}}]}`, "", false, false, false},
		{"nested delta outside stream", `{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal"}}}`, "", false, false, false},
		{"noncanonical keys", `{"STOP_REASON":"refusal","stop_details":{"type":"refusal"}}`, "", false, false, false},
		{"stream", `{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"bio"}}}`, "bio", true, false, true},
		{"explicit event", `{"delta":{"stop_reason":"refusal","stop_details":{"type":"refusal"}}}`, CategoryUncategorized, true, true, true},
		{"type mismatch", `{"type":"message_start","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal"}}}`, "", true, true, false},
		{"split keys", `{"type":"message_delta","stop_reason":"refusal","stop_details":{"type":"refusal"},"delta":{"stop_reason":"refusal"}}`, "", true, false, false},
		{"json string", `"refusal"`, "", true, true, false},
		{"malformed", `{"stop_reason":"refusal","stop_details":{"type":"refusal"}`, "", false, false, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			category, seen := refusalCategory([]byte(test.payload), test.stream, test.explicit)
			require.Equal(t, test.seen, seen)
			require.Equal(t, test.category, category)
		})
	}
}

const testRefusal = `{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"cyber"}}`
const testRefusalDelta = `{"type":"message_delta","delta":` + testRefusal + `}`

func TestObserverValidatesActualRequestAndDeduplicatesFrames(t *testing.T) {
	s, _ := newCooldownTestStore(t)
	ctx := context.Background()
	config := DefaultConfig()
	config.Mode = ModeEnforce
	config.AccountIDs, config.GroupIDs = []int64{11}, []int64{22}
	_, err := s.SaveConfig(ctx, config)
	require.NoError(t, err)
	messages, err := http.NewRequest(http.MethodPost, "https://example.test/proxy/v1/messages?beta=true", nil)
	require.NoError(t, err)
	require.Nil(t, s.Observe(ctx, &http.Response{StatusCode: 201}, messages, 1, 11, 22))
	require.Nil(t, s.Observe(ctx, &http.Response{StatusCode: 403}, messages, 1, 11, 22))
	require.Nil(t, s.Observe(ctx, &http.Response{StatusCode: 200}, messages, 0, 11, 22))
	require.Nil(t, s.Observe(ctx, &http.Response{StatusCode: 200}, messages, 1, 11, 23))
	require.Nil(t, s.Observe(ctx, &http.Response{StatusCode: 200}, messages, 1, 12, 22))
	otherPaths := []string{"/v1/responses", "/v1/messages/count_tokens", "/publishers/anthropic/models/claude:rawPredict", "/claude/invoke"}
	for _, path := range otherPaths {
		redirected, err := http.NewRequest(http.MethodPost, "https://example.test"+path, nil)
		require.NoError(t, err)
		require.Nil(t, s.Observe(ctx, &http.Response{StatusCode: 200, Request: redirected}, messages, 1, 11, 22))
	}
	observer := s.Observe(ctx, &http.Response{StatusCode: 200}, messages, 1, 11, 22)
	require.NotNil(t, observer)
	send := func(name, payload string, maxBytes int64) {
		observer.SSELine([]byte("event: "+name), false, maxBytes)
		observer.SSELine([]byte("data: "+payload), false, maxBytes)
		observer.SSELine(nil, false, maxBytes)
	}
	send("error", testRefusalDelta, 1000)
	send("message_delta", testRefusalDelta, 10)
	require.False(t, observer.Seen())
	send("message_delta", testRefusalDelta, 1000)
	send("message_delta", testRefusalDelta, 1000)
	require.True(t, observer.Seen())
	require.Eventually(t, func() bool {
		active, _, err := s.List(ctx, 0, 5)
		return err == nil && len(active) == 1 && active[0].Count == 1 && active[0].Category == "cyber"
	}, time.Second, 10*time.Millisecond)

	other := s.Observe(ctx, &http.Response{StatusCode: 200}, messages, 2, 11, 22)
	other.JSON([]byte(testRefusal))
	other.JSON([]byte(testRefusal))
	active, _, err := s.List(ctx, 0, 5)
	require.NoError(t, err)
	require.Len(t, active, 2)
	require.EqualValues(t, 1, active[1].Count)
}
