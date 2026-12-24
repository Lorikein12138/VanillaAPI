package service

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

func detectionVisionScoringPrompt(prompt string) bool {
	return prompt == detectionVisionPrompt || prompt == detectionCrocodileVisionPrompt
}

func detectionVisionPayload(target detectionVisionTarget, pngBytes []byte, prompt string) any {
	image := base64.StdEncoding.EncodeToString(pngBytes)
	switch target.protocol {
	case detectionVisionGemini:
		generation := map[string]any{"maxOutputTokens": 1024}
		if detectionVisionScoringPrompt(prompt) {
			// Aliases can hide a reasoning model, but may not support thinkingLevel.
			generation["maxOutputTokens"] = 4096
			if strings.HasPrefix(target.model, "gemini-4-") {
				generation["thinkingConfig"] = map[string]string{"thinkingLevel": "LOW"}
			}
		}
		return map[string]any{
			"contents": []any{map[string]any{
				"role": "user",
				"parts": []any{
					map[string]string{"text": prompt},
					map[string]any{"inlineData": map[string]string{"mimeType": "image/png", "data": image}},
				},
			}},
			"generationConfig": generation,
		}
	case detectionVisionAnthropic:
		return map[string]any{
			"model": target.model, "max_tokens": 256,
			"messages": []any{map[string]any{
				"role": "user",
				"content": []any{
					map[string]string{"type": "text", "text": prompt},
					map[string]any{"type": "image", "source": map[string]string{
						"type": "base64", "media_type": "image/png", "data": image,
					}},
				},
			}},
		}
	default:
		return map[string]any{
			"model": target.model, "max_completion_tokens": 256,
			"messages": []any{map[string]any{
				"role": "user",
				"content": []any{
					map[string]string{"type": "text", "text": prompt},
					map[string]any{"type": "image_url", "image_url": map[string]string{
						"url": "data:image/png;base64," + image,
					}},
				},
			}},
		}
	}
}

func detectionVisionGeminiAnswer(body []byte, prompt string) (text, failureStage string) {
	var reply struct {
		Error          json.RawMessage `json:"error"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text         string          `json:"text"`
					Thought      bool            `json:"thought"`
					FunctionCall json.RawMessage `json:"functionCall"`
					InlineData   json.RawMessage `json:"inlineData"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		if !json.Valid(body) {
			return "", "invalid_json"
		}
		return "", "unexpected_envelope"
	}
	switch {
	case detectionVisionHasReplyError(reply.Error):
		return "", "provider_error"
	case reply.PromptFeedback.BlockReason != "":
		return "", "prompt_blocked"
	case len(reply.Candidates) != 1:
		return "", "unexpected_candidates"
	}
	candidate := reply.Candidates[0]
	// Only scoring requests pass through a strict ten-field validator after
	// text extraction. A token limit never counts as a completed self-test.
	limited := candidate.FinishReason == "MAX_TOKENS"
	if candidate.FinishReason != "STOP" && (!limited || !detectionVisionScoringPrompt(prompt)) {
		return "", "unexpected_finish_reason"
	}
	var answer strings.Builder
	for _, part := range candidate.Content.Parts {
		if len(part.FunctionCall) != 0 || len(part.InlineData) != 0 {
			return "", "unexpected_part"
		}
		if !part.Thought {
			_, _ = answer.WriteString(part.Text)
		}
	}
	text = strings.TrimSpace(answer.String())
	if text == "" {
		if limited {
			return "", "max_tokens_no_text"
		}
		return "", "no_visible_text"
	}
	return text, ""
}

func detectionVisionAnthropicAnswer(body []byte) string {
	var reply struct {
		Type       string          `json:"type"`
		Error      json.RawMessage `json:"error"`
		StopReason string          `json:"stop_reason"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &reply); err != nil || reply.Type != "message" ||
		detectionVisionHasReplyError(reply.Error) || reply.StopReason != "end_turn" {
		return ""
	}
	var answer strings.Builder
	for _, block := range reply.Content {
		switch block.Type {
		case "text":
			_, _ = answer.WriteString(block.Text)
		case "thinking", "redacted_thinking":
		default:
			return ""
		}
	}
	return answer.String()
}

func detectionVisionHasReplyError(value json.RawMessage) bool {
	return len(value) != 0 && string(value) != "null"
}
