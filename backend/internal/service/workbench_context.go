package service

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Match the quote's byte/token estimate. Leave room for protocol framing
// and the largest eligible gateway instruction prefix. The independent
// wallet reservation still uses the full byte-fallback upper bound.
func (c *workbenchContextInfo) fit(in *WorkbenchCreate, prefixBytes int) error {
	window, output := in.number("context_window"), in.number("max_tokens")
	const bytesPerToken = inflightInputBytesPerTokenEstimate
	fixed := len(in.Prompt) + prefixBytes + 128 + 16 + len("null")
	available := (window-output)*bytesPerToken - fixed
	if available < 0 {
		return ErrWorkbenchContext
	}
	if len(c.items) == 0 {
		return nil
	}
	threshold := in.number("compression_threshold")
	target := available
	if threshold > 0 {
		target = max(0, (window*threshold/100-output)*bytesPerToken-fixed)
	}
	history := make([]WorkbenchMessage, 0, 2*len(c.items))
	if c.items[0].ConversationTurn <= 1 {
		history = append(history, c.items[0].Input.Messages...)
	}
	for _, job := range c.items {
		history = append(history, WorkbenchMessage{"user", job.Input.Prompt}, WorkbenchMessage{"assistant", job.Text})
	}
	if len(history)%2 != 0 {
		return ErrWorkbenchInvalid
	}
	start, used := len(history), 0
	for start >= 2 {
		pair := history[start-2 : start]
		if pair[0].Role != "user" || pair[1].Role != "assistant" || !workbenchValidText(pair[0].Text, 16000) || !workbenchValidText(pair[1].Text, workbenchMaxText) {
			return ErrWorkbenchInvalid
		}
		cost := workbenchPairBytes(pair)
		// Prefer the latest exchange verbatim even when the soft threshold
		// is below its size. Never exceed the actual window.
		if used+cost > target && (used > 0 || cost > available) {
			break
		}
		start -= 2
		used += cost
	}
	c.turns = (len(history) - start) / 2
	if start > 0 && threshold == 0 {
		c.truncated = true
	} else if start > 0 {
		// Retain bounded, role-separated excerpts in chronological order.
		// Do not place assistant text into a user or system instruction.
		remaining := available - used
		short := make([]WorkbenchMessage, start)
		first := start
		for first >= 2 && remaining > 0 {
			pair := history[first-2 : first]
			if pair[0].Role != "user" || pair[1].Role != "assistant" || !workbenchValidText(pair[0].Text, 16000) || !workbenchValidText(pair[1].Text, workbenchMaxText) {
				return ErrWorkbenchInvalid
			}
			budget := min(512, remaining/4)
			excerpt := short[first-2 : first]
			for i, m := range pair {
				excerpt[i] = WorkbenchMessage{m.Role, workbenchExcerpt(m.Text, budget)}
			}
			cost := workbenchPairBytes(excerpt)
			original := workbenchPairBytes(pair)
			if min(cost, original) > remaining {
				break
			}
			if cost >= original {
				copy(excerpt, pair)
				cost = original
				c.turns++
			} else {
				c.compressed = true
			}
			remaining -= cost
			first -= 2
		}
		c.truncated = c.truncated || first > 0
		in.Messages = append(in.Messages, short[first:]...)
	}
	in.Messages = append(in.Messages, history[start:]...)
	return nil
}

func workbenchPairBytes(pair []WorkbenchMessage) int {
	b, _ := json.Marshal(pair)
	return len(b) + 2*16
}

func workbenchExcerpt(s string, budget int) string {
	const marker = "[…]"
	s = strings.TrimSpace(s)
	if len(s) <= budget {
		return s
	}
	left, right := budget/2, len(s)-budget/2
	for left > 0 && !utf8.RuneStart(s[left]) {
		left--
	}
	for right < len(s) && !utf8.RuneStart(s[right]) {
		right++
	}
	return s[:left] + marker + s[right:]
}
