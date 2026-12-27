package service

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
)

// Every eligible account can win routing. Account for the largest prefix
// rather than basing a user's authorization on the first candidate in a group.
// Only its size enters the signed terms. No system text goes to the browser.
func (o *WorkbenchOption) configureTextEnvelope(ctx context.Context, accounts []Account) {
	if o.Operation != "text" {
		return
	}
	for i := range accounts {
		a := &accounts[i]
		mixed := a.Platform == PlatformAntigravity && a.IsMixedSchedulingEnabled() && plazaAntigravityServes(o.Platform)
		if (a.Platform != o.Platform && !mixed) || !a.IsSchedulableForModelWithContext(ctx, o.billingModel) || !a.IsModelSupported(o.billingModel) {
			continue
		}
		switch o.protocol {
		case "messages":
			if a.Platform == PlatformAnthropic && a.IsOAuth() {
				o.claudePrefix = true
			}
			if a.Platform == PlatformAntigravity && a.Type != AccountTypeUpstream {
				mapped := resolveAntigravityMappedModelForThinkingLevel(a, o.billingModel, geminiThinkingLevelFromClaudeThinking(nil))
				mapped = applyThinkingModelSuffix(mapped, false)
				if !slices.Contains(o.antigravityModels, mapped) {
					o.antigravityModels = append(o.antigravityModels, mapped)
				}
			}
		case "gemini":
			if a.Platform == PlatformAntigravity && o.prefixBytes == 0 {
				// Native Gemini always receives the gateway's fixed identity patch.
				body, _ := injectIdentityPatchToGeminiRequest([]byte("{}"))
				o.prefixBytes = max(0, len(body)-2)
			}
		case "responses":
			if !a.UsesOpenAICodexProtocol() {
				continue
			}
			_, upstream := resolveOpenAIForwardMappedModels(a, o.billingModel, false)
			// Both instructions and a cacheable developer prefix use this template.
			o.prefixBytes = max(o.prefixBytes, len(defaultCodexSynthInstructions(upstream))+64)
		}
	}
}

func (o *WorkbenchOption) bindAntigravityEnvelope(patch string) {
	for _, mapped := range o.antigravityModels {
		o.prefixBytes = max(o.prefixBytes, antigravity.IdentityInstructionBytes(mapped, patch))
	}
}

func (o *WorkbenchOption) bindClaudeEnvelope(in WorkbenchCreate, enabled bool, prompt, blocks string) {
	if !o.claudePrefix {
		return
	}
	o.prefixBytes = 0
	if !enabled {
		return
	}
	// Use the gateway's renderer so administrator-provided blocks, expansion
	// variables and fallback templates follow exactly the forwarding rules.
	body, _ := json.Marshal(workbenchTextBody(o.protocol, o.Model, in))
	expanded := rewriteSystemForNonClaudeCodeWithPromptBlocks(body, nil, prompt, blocks)
	o.prefixBytes = max(0, len(expanded)-len(body))
}
