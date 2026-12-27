//go:build unit

package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"net/http"
	"testing"
)

func TestWorkbenchTextStreamBoundaries(t *testing.T) {
	for _, tc := range []struct{ protocol, wire, text, status string }{
		{"chat", "data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\r\n\r\ndata: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}\n\ndata: [DONE]\n\n", "Hello world", "succeeded"},
		{"responses", `data: {"type":"response.reasoning_text.delta","delta":"private"}` + "\n \n" + `data: {"type":"response.output_text.delta","delta":"你"}

data: {"type":"response.output_text.delta","delta":" 好"}

data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"你 好"}]}]}}

`, "你 好", "succeeded"},
		{"messages", `data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"private"}}

data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"例子"}}

data: {"type":"message_stop"}

`, "例子", "succeeded"},
		{"responses", `data: {"type":"response.failed","response":{"error":{"message":"private error"}}}

`, "", "failed"},
		{"chat", `data: {"choices":[{"delta":{"content":"partial"}}]}

`, "", "unknown"},
	} {
		t.Run(tc.protocol+"-"+tc.status, func(t *testing.T) {
			e := &WorkbenchExecution{Protocol: tc.protocol, WorkbenchJob: WorkbenchJob{Kind: "text"}}
			var progress int
			w := newWorkbenchWriter(e, func(chars int) { progress = chars })
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.WriteHeader(200)
			for _, b := range []byte(tc.wire) {
				_, err := w.Write([]byte{b})
				require.NoError(t, err)
			}
			out := w.outcome(context.Background(), nil)
			require.Equal(t, tc.status, out.Status)
			require.Equal(t, tc.text, out.Text)
			require.GreaterOrEqual(t, progress, 0)
			if tc.protocol == "responses" && tc.status == "succeeded" {
				require.Equal(t, 1, progress)
			}
			if tc.status == "succeeded" {
				require.NotEmpty(t, progress)
			}
		})
	}
}

func TestWorkbenchTextJSONAndGatewayErrors(t *testing.T) {
	for _, tc := range []struct{ p, body string }{
		{"messages", `{"content":[{"type":"thinking","thinking":"private"},{"type":"text","text":"ok"}]}`},
		{"gemini", `{"candidates":[{"content":{"parts":[{"thought":true,"text":"private"},{"text":"ok"}]}}]}`},
		{"chat", `{"choices":[{"message":{"content":"ok","reasoning_content":"private"}}]}`},
		{"responses", `{"output":[{"type":"reasoning","text":"private"},{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}`},
	} {
		e := &WorkbenchExecution{Protocol: tc.p, WorkbenchJob: WorkbenchJob{Kind: "text"}}
		out := workbenchResult(context.Background(), nil, e, http.StatusOK, "application/json", []byte(tc.body))
		require.Equal(t, "succeeded", out.Status)
		require.Equal(t, "ok", out.Text)
		for _, status := range []int{400, 401, 402, 403, 408, 429, 500, 502, 504} {
			out = workbenchResult(context.Background(), nil, e, status, "application/json", []byte(`{"error":{"message":"private"}}`))
			require.NotEqual(t, "succeeded", out.Status)
			require.NotEmpty(t, out.ErrorCode)
			require.Empty(t, out.Text)
			require.NotContains(t, out.ErrorCode, "private")
		}
	}
}
