package upstreamrefusal

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
)

type Observer struct {
	service   *Service
	config    Config
	event     observation
	clock     sampledRedisClock
	seen      atomic.Bool
	submitted bool
	eventName string
	hasEvent  bool
	overflow  bool
	data      []byte
}

func (s *Service) Observe(ctx context.Context, response *http.Response, sent *http.Request, user, account, group int64) *Observer {
	if s == nil || user <= 0 || response == nil || response.StatusCode != http.StatusOK {
		return nil
	}
	if response.Request != nil {
		sent = response.Request
	}
	if sent == nil || sent.URL == nil || sent.Method != http.MethodPost || !strings.HasSuffix(sent.URL.EscapedPath(), "/v1/messages") {
		return nil
	}
	snapshot := s.snapshotWithClock(ctx)
	config := snapshot.config
	if !config.tracks(user, account, group) {
		return nil
	}
	return &Observer{
		service: s, config: config, clock: snapshot.clock,
		event: observation{
			version: config.Version, user: user, account: account, group: group,
			siteExempt: slices.Contains(config.SiteExemptUsers, user),
		},
	}
}

func (o *Observer) Seen() bool {
	return o != nil && o.seen.Load()
}

func (o *Observer) observe(payload []byte, stream, explicitDelta bool) {
	if o.submitted {
		return
	}
	category, refusal := refusalCategory(payload, stream, explicitDelta)
	if !refusal {
		return
	}
	o.seen.Store(true)
	if !slices.Contains(o.config.Categories, category) {
		return
	}
	o.submitted = true
	event := o.event
	event.category, event.observed = category, o.clock.eventTime()
	o.service.submit(event, stream)
}

func (o *Observer) JSON(payload []byte) {
	if o != nil {
		o.observe(payload, false, false)
	}
}

// SSELine consumes accepted lines from the gateway's bounded scanner, keeping
// wire framing independent of the down-converted response.
func (o *Observer) SSELine(line []byte, atEOF bool, maxBytes int64) {
	if o == nil || o.submitted {
		return
	}
	if len(line) == 0 {
		o.finishFrame()
		return
	}
	if o.overflow {
		return
	}
	name, value, hasColon := bytes.Cut(line, []byte{':'})
	if hasColon && len(value) > 0 && value[0] == ' ' {
		value = value[1:]
	}
	switch string(name) {
	case "event":
		o.eventName, o.hasEvent = string(value), true
	case "data":
		if int64(len(o.data))+int64(len(value))+1 > maxBytes {
			o.overflow = true
			return
		}
		if len(o.data) != 0 {
			o.data = append(o.data, '\n')
		}
		o.data = append(o.data, value...)
	}
	if atEOF {
		o.finishFrame()
	}
}

func (o *Observer) finishFrame() {
	if !o.overflow && len(o.data) != 0 && (!o.hasEvent || o.eventName == "message_delta") {
		o.observe(o.data, true, o.hasEvent)
	}
	o.data = o.data[:0]
	o.eventName, o.hasEvent = "", false
	o.overflow = false
}

func refusalCategory(payload []byte, stream, explicitDelta bool) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil {
		return "", false
	}
	if stream {
		var delta map[string]json.RawMessage
		eventType, hasType := fields["type"]
		if ((!explicitDelta || hasType) && jsonString(eventType) != "message_delta") || json.Unmarshal(fields["delta"], &delta) != nil {
			return "", false
		}
		fields = delta
	}
	if jsonString(fields["stop_reason"]) != "refusal" {
		return "", false
	}
	var details map[string]json.RawMessage
	if json.Unmarshal(fields["stop_details"], &details) != nil || jsonString(details["type"]) != "refusal" {
		return "", false
	}
	raw := details["category"]
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte(`""`)) {
		return CategoryUncategorized, true
	}
	return jsonString(raw), true
}

func jsonString(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}
