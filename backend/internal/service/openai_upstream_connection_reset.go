package service

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"

	"github.com/gin-gonic/gin"
)

const (
	openAIConnectionResetRetriedKey                        = "openai.connection_reset_retried"
	openAIStreamMissingTerminalReason GatewayFailureReason = "openai_stream_missing_terminal"
)

var errOpenAIStreamMissingTerminal = errors.New("stream usage incomplete: missing terminal event")

// Issue #8933: a CDN in front of the upstream can reset one HTTP/2 TCP
// connection, failing every request multiplexed on it. The upstream keeps
// reading the body and bills the request in full, while the gateway never
// receives the stream (or its usage). When the connection dies after it was
// established but before any byte reached the client, a proven stateless
// request can be replayed once on the same account.

// openAIUpstreamConnectionResetMarkers are transport error texts that mean the
// established connection or one of its streams was torn down, as opposed to a
// dial/proxy/timeout failure where replaying would only repeat the failure.
var openAIUpstreamConnectionResetMarkers = []string{
	"connection reset by peer",
	"connection was forcibly closed",
	"unexpected eof",
	"broken pipe",
	"http2: client connection lost",
	"server sent goaway",
	"stream error: stream id",
}

// openAIUpstreamNonResetMarkers veto a replay even when the wrapped error text
// also carries a reset signature. Dial, DNS and deadline failures need
// different handling and must keep their existing classification.
var openAIUpstreamNonResetMarkers = []string{
	"connection refused",
	"no route to host",
	"network is unreachable",
	"no such host",
	"dial tcp",
	"proxyconnect",
	"timeout",
	"deadline exceeded",
	"context canceled",
}

// isOpenAIUpstreamConnectionResetError reports whether err is a reset/EOF that
// happened on an already-established upstream connection. Timeouts, context
// cancellation and dialing failures are explicitly excluded: they are not the
// shared-connection incident this retry is meant to absorb.
func isOpenAIUpstreamConnectionResetError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return false
	}
	// A reset during the TCP/TLS handshake belongs to dialing, not to an
	// established connection: nothing was sent upstream yet, so the normal
	// reachability handling must own it.
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return false
	}
	if errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, io.EOF) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(err.Error()))
	for _, marker := range openAIUpstreamNonResetMarkers {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	for _, marker := range openAIUpstreamConnectionResetMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// openAIUpstreamRequestMayHaveReachedUpstreamViaPlugin reports a plugin hand-off
// that may already have executed upstream. Replaying it could duplicate side
// effects (and billing), so the reset retry is skipped — the same guard
// handleOpenAIUpstreamTransportError applies before failing over.
func openAIUpstreamRequestMayHaveReachedUpstreamViaPlugin(err error) bool {
	var pluginErr *PluginTransportError
	return errors.As(err, &pluginErr) && pluginErr != nil && pluginErr.RequestSent
}

func openAIResetRequestCanReplay(c *gin.Context, account *Account, protocol string, originalBody, upstreamBody []byte, headers http.Header) bool {
	return account.IsOpenAIApiKey() && protocol == APIProtocolResponses &&
		c != nil && c.Request != nil && adaptiveResponsesReplayIngressHeaders(c.Request.Header) &&
		adaptiveResponsesReplayBody(originalBody) && adaptiveResponsesReplayBody(upstreamBody) &&
		adaptiveResponsesReplayHeaders(headers)
}

// openAIReplayPreamble tracks upstream evidence before any client output.
// Both HTTP stream readers use the same state and event allowlist.
type openAIReplayPreamble struct {
	eventType string
	eventOpen bool
	unsafe    bool
}

func (p *openAIReplayPreamble) observe(line string) (data, eventType string) {
	if eventType, ok := extractOpenAISSEEventLine(line); ok {
		p.eventType, p.eventOpen = eventType, true
		switch eventType {
		case "response.created", "response.queued", "response.in_progress":
		default:
			p.unsafe = true
		}
		return "", ""
	}
	if line == "" {
		p.eventType, p.eventOpen = "", false
		return "", ""
	}
	if strings.HasPrefix(line, ":") {
		return "", ""
	}
	data, ok := extractOpenAISSEDataLine(line)
	if !ok {
		p.unsafe = true
		return "", ""
	}
	p.eventOpen = true
	eventType = effectiveOpenAISSEEventType([]byte(data), p.eventType)
	if !p.unsafe && !adaptiveResponsesPreambleAllowsReplay(data, eventType) {
		p.unsafe = true
	}
	return data, eventType
}

func (p openAIReplayPreamble) allowsReplay() bool { return !p.unsafe && !p.eventOpen }

func markOpenAIPreOutputInterruption(failure *UpstreamFailoverError, reset, replayable bool) *UpstreamFailoverError {
	if reset {
		failure.ConnectionResetBeforeOutput = true
	} else {
		failure.Reason = openAIStreamMissingTerminalReason
	}
	if !replayable {
		failure.NextAccountAction = NextAccountStop
	}
	return failure
}

func (e *UpstreamFailoverError) IsOpenAIPreOutputInterruption() bool {
	return e != nil && (e.ConnectionResetBeforeOutput || e.Reason == openAIStreamMissingTerminalReason)
}

// IsOpenAIResponsesStreamInterruption also covers stream reads that failed
// after downstream output began, where a failover error is no longer needed.
func IsOpenAIResponsesStreamInterruption(err error) bool {
	var failure *UpstreamFailoverError
	if errors.As(err, &failure) {
		return failure.IsOpenAIPreOutputInterruption()
	}
	return errors.Is(err, errOpenAIStreamMissingTerminal) || isOpenAIUpstreamConnectionResetError(err)
}

func guardOpenAIResponsesStreamReplay(c *gin.Context, account *Account, protocol string, originalBody, upstreamBody []byte,
	requestHeaders, responseHeaders http.Header, err error, noUsage bool,
) (*UpstreamFailoverError, bool) {
	var failure *UpstreamFailoverError
	if account.Platform != PlatformOpenAI || !errors.As(err, &failure) || !failure.IsOpenAIPreOutputInterruption() {
		return nil, false
	}
	safe := noUsage && failure.ShouldRetryNextAccount() && isEventStreamResponse(responseHeaders) &&
		adaptiveResponsesReplayResponseHeaders(responseHeaders) &&
		openAIResetRequestCanReplay(c, account, protocol, originalBody, upstreamBody, requestHeaders)
	if !safe {
		failure.NextAccountAction = NextAccountStop
	}
	return failure, safe
}

func (s *OpenAIGatewayService) handleOpenAIResponsesTransportError(ctx context.Context, c *gin.Context, account *Account, err error, passthrough, reset, replayable bool) error {
	forwardErr := s.handleOpenAIUpstreamTransportError(ctx, c, account, err, passthrough)
	if failure, ok := forwardErr.(*UpstreamFailoverError); ok && reset {
		return markOpenAIPreOutputInterruption(failure, true, account.Platform != PlatformOpenAI || replayable)
	}
	return forwardErr
}

// openAIUpstreamResetRetryAllowed reports whether the attempt that just failed
// may be replayed once on the same account. The window is deliberately narrow:
//   - the failure is a connection reset/EOF (see the classifier above);
//   - the client is still connected, so the replay has a reader;
//   - the request body can be re-created;
//   - no byte reached the client for this attempt. Non-semantic keepalive
//     comments are excluded, matching the existing first-output failover
//     accounting: they carry no model output, so replaying cannot duplicate
//     content the client already consumed.
func openAIUpstreamResetRetryAllowed(
	c *gin.Context,
	req *http.Request,
	clientCtx context.Context,
	outputSizeBefore int,
	connectionReset bool,
) bool {
	if !connectionReset {
		return false
	}
	if c == nil || c.Writer == nil || req == nil || req.GetBody == nil {
		// Without GetBody the consumed request body cannot be replayed; replaying
		// would send an empty/partial payload and bill a second broken attempt.
		return false
	}
	if clientCtx != nil && clientCtx.Err() != nil {
		return false
	}
	if IsResponseCommitted(c) {
		return false
	}
	return OpenAICompactKeepaliveAdjustedWrittenSize(c) == outputSizeBefore
}
