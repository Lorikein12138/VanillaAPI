package service

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestNormalizeGroupModelAllowlist(t *testing.T) {
	tests := []struct {
		name    string
		in      GroupModelAllowlist
		want    GroupModelAllowlist
		wantErr string
	}{
		{
			name: "disabled manual config trims and dedupes case-insensitively preserving order",
			in: GroupModelAllowlist{
				Enabled: false,
				Models:  []string{" gpt-5.4 ", "GPT-5.4", "claude-sonnet-4.5", ""},
			},
			want: GroupModelAllowlist{Enabled: false, Models: []string{"gpt-5.4", "claude-sonnet-4.5"}},
		},
		{
			name: "disabled with empty list is fine",
			in:   GroupModelAllowlist{Enabled: false},
			want: GroupModelAllowlist{Enabled: false},
		},
		{
			name: "enabled with empty list is an empty automatic config",
			in:   GroupModelAllowlist{Enabled: true},
			want: GroupModelAllowlist{Enabled: true, Models: []string{}},
		},
		{
			name: "enabled ignores client models",
			in:   GroupModelAllowlist{Enabled: true, Models: []string{"legacy-model", "bad-*middle"}},
			want: GroupModelAllowlist{Enabled: true, Models: []string{}},
		},
		{
			name: "disabled trailing wildcard is accepted",
			in:   GroupModelAllowlist{Enabled: false, Models: []string{"gpt-5.5-*"}},
			want: GroupModelAllowlist{Enabled: false, Models: []string{"gpt-5.5-*"}},
		},
		{
			name: "wildcards at any position are accepted",
			in:   GroupModelAllowlist{Enabled: false, Models: []string{"gpt-*-5.4", "*codex", "gpt-*-codex-*"}},
			want: GroupModelAllowlist{Enabled: false, Models: []string{"gpt-*-5.4", "*codex", "gpt-*-codex-*"}},
		},
		{
			name:    "enabled bare wildcard is discarded as client input",
			in:      GroupModelAllowlist{Enabled: true, Models: []string{"*"}},
			want:    GroupModelAllowlist{Enabled: true, Models: []string{}},
			wantErr: "",
		},
		{
			name: "disabled config preserves interior wildcard",
			in:   GroupModelAllowlist{Enabled: false, Models: []string{"foo-*bar"}},
			want: GroupModelAllowlist{Enabled: false, Models: []string{"foo-*bar"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeGroupModelAllowlist(tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Enabled != tt.want.Enabled {
				t.Fatalf("enabled mismatch: got %v want %v", got.Enabled, tt.want.Enabled)
			}
			if len(got.Models) != len(tt.want.Models) {
				t.Fatalf("models mismatch: got %#v want %#v", got.Models, tt.want.Models)
			}
			for i := range tt.want.Models {
				if got.Models[i] != tt.want.Models[i] {
					t.Fatalf("models[%d] mismatch: got %q want %q", i, got.Models[i], tt.want.Models[i])
				}
			}
		})
	}
}

func TestAccountMappingOrderAndAllowlistDeduplication(t *testing.T) {
	account := Account{Platform: PlatformOpenAI, Credentials: map[string]any{
		"model_mapping": map[string]any{
			"z": "one", "beta": "two", "Beta": "three", " a ": "four", "ignored": " ",
		},
	}}
	patterns := plazaAccountModelPatterns(&account, PlatformOpenAI)
	if want := []string{"a", "Beta", "beta", "z"}; !reflect.DeepEqual(patterns, want) {
		t.Fatalf("plaza mapping order = %v, want %v", patterns, want)
	}
	models := BuildAccountModelAllowlistUnion([]Account{account})
	if want := []string{"a", "Beta", "z"}; !reflect.DeepEqual(models, want) {
		t.Fatalf("allowlist union = %v, want %v", models, want)
	}
}

func TestBuildAccountModelAllowlistUnion(t *testing.T) {
	accounts := []Account{
		{ID: 1, Status: StatusDisabled, Schedulable: false, ErrorMessage: "unavailable", Credentials: map[string]any{
			"model_mapping": map[string]any{
				" gpt-5.5-* ": " gpt-5.5-* ",
				"GPT-5.4":     "GPT-5.4",
				"renamed":     "upstream-name",
				"not-string":  3,
			},
		}},
		{ID: 2, Status: StatusError, Credentials: map[string]any{
			"model_mapping": map[string]string{"gpt-5.4": "gpt-5.4", "claude-sonnet-4.5": "claude-sonnet-4.5"},
		}},
		{ID: 3, Credentials: map[string]any{"model_mapping": map[string]any{}}},
		{ID: 4, Credentials: map[string]any{"model_mapping": []string{"not", "an object"}}},
		{ID: 5},
		{ID: 6, Credentials: map[string]any{"model_mapping": json.RawMessage(`{"raw-model":"raw-model","alias":"target"}`)}},
	}

	want := []string{"alias", "claude-sonnet-4.5", "GPT-5.4", "gpt-5.5-*", "raw-model", "renamed"}
	got := BuildAccountModelAllowlistUnion(accounts)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildAccountModelAllowlistUnion() = %#v, want %#v", got, want)
	}
	if count := CountAccountModelAllowlistSources(accounts); count != 3 {
		t.Fatalf("CountAccountModelAllowlistSources() = %d, want 3", count)
	}
}

func TestBuildAccountModelAllowlistUnion_MappedKeysOnly(t *testing.T) {
	accounts := []Account{{Credentials: map[string]any{"model_mapping": map[string]any{
		"gemini-2.5-pro": "gcli-gemini-2.5-pro",
		"identity":       "identity",
		"":               "ignored",
		"empty-value":    " ",
		"bad-value":      42,
	}}}}
	got := BuildAccountModelAllowlistUnion(accounts)
	if !reflect.DeepEqual(got, []string{"gemini-2.5-pro", "identity"}) {
		t.Fatalf("mapped union = %#v", got)
	}
	if CountAccountModelAllowlistSources(accounts) != 1 {
		t.Fatal("account with valid mapped key must count once")
	}
}

func TestBuildAccountModelAllowlistUnion_CommandCodeAndCline(t *testing.T) {
	for _, platform := range []string{PlatformCommandCode, PlatformCline} {
		t.Run(platform, func(t *testing.T) {
			accounts := []Account{
				{
					Platform: platform, Status: StatusDisabled, Schedulable: false, ErrorMessage: "unavailable",
					Credentials: map[string]any{"model_mapping": map[string]any{
						" renamed-client-key ": "upstream-target",
						"identity-key":         "identity-key",
						"bad-value":            7,
						"blank-value":          "  ",
						"":                     "ignored-empty-key",
					}},
				},
				{
					Platform: platform, Status: StatusError,
					Credentials: map[string]any{"model_mapping": map[string]string{
						"error-account-key": "mapped-value",
					}},
				},
				{Platform: platform, Credentials: map[string]any{"model_mapping": map[string]any{}}},
			}

			got := BuildAccountModelAllowlistUnion(accounts)
			want := []string{"error-account-key", "identity-key", "renamed-client-key"}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("BuildAccountModelAllowlistUnion(%s) = %#v, want %#v", platform, got, want)
			}
			if count := CountAccountModelAllowlistSources(accounts); count != 2 {
				t.Fatalf("CountAccountModelAllowlistSources(%s) = %d, want 2", platform, count)
			}

			resolved := ResolveEffectiveGroupModelAllowlist(GroupModelAllowlist{Enabled: true}, accounts)
			if !reflect.DeepEqual(resolved.Models, want) {
				t.Fatalf("resolved allowlist for %s = %#v, want %#v", platform, resolved.Models, want)
			}
		})
	}

	empty := ResolveEffectiveGroupModelAllowlist(GroupModelAllowlist{Enabled: true}, nil)
	if got := empty.FilterForListing([]string{"otherwise-visible"}); len(got) != 0 {
		t.Fatalf("empty enabled allowlist exposed models: %#v", got)
	}
	if empty.Allows("otherwise-visible") {
		t.Fatal("empty enabled allowlist must keep model access closed")
	}
}

func TestRetiredHealthRemovalKeepsMappingSnapshotAndAllowlist(t *testing.T) {
	account := Account{ID: 70001, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"model_mapping": map[string]any{"client-alias": "upstream-model"}}}
	snapshot := account.GetModelMapping()
	for i := 0; i < 3; i++ {
		got := ResolveEffectiveGroupModelAllowlist(GroupModelAllowlist{Enabled: true}, []Account{account})
		if !reflect.DeepEqual(got.Models, []string{"client-alias"}) {
			t.Fatalf("allowlist=%v", got.Models)
		}
	}
	if !reflect.DeepEqual(snapshot, map[string]string{"client-alias": "upstream-model"}) {
		t.Fatalf("mapping snapshot changed: %v", snapshot)
	}
	if !reflect.DeepEqual(account.GetModelMapping(), snapshot) {
		t.Fatal("cached mapping changed")
	}
}

func TestResolveEffectiveGroupModelAllowlist(t *testing.T) {
	accounts := []Account{{Credentials: map[string]any{"model_mapping": map[string]any{"new-model": "new-model"}}}}

	disabled := GroupModelAllowlist{Enabled: false, Models: []string{"manual-model"}}
	resolvedDisabled := ResolveEffectiveGroupModelAllowlist(disabled, accounts)
	if !reflect.DeepEqual(resolvedDisabled, disabled) {
		t.Fatalf("disabled allowlist changed: got %#v want %#v", resolvedDisabled, disabled)
	}

	enabled := GroupModelAllowlist{Enabled: true, Models: []string{"legacy-model"}}
	resolvedEnabled := ResolveEffectiveGroupModelAllowlist(enabled, accounts)
	if !reflect.DeepEqual(resolvedEnabled, GroupModelAllowlist{Enabled: true, Models: []string{"new-model"}}) {
		t.Fatalf("enabled allowlist = %#v, want current account union", resolvedEnabled)
	}
	if !reflect.DeepEqual(enabled.Models, []string{"legacy-model"}) || !reflect.DeepEqual(accounts[0].Credentials["model_mapping"], map[string]any{"new-model": "new-model"}) {
		t.Fatal("resolving an allowlist must not modify its input")
	}
}

func TestBuildAccountModelAllowlistUnionConcurrentReadOnly(t *testing.T) {
	accounts := []Account{
		{Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4", "gpt-5.5-*": "gpt-5.5-*"}}},
		{Credentials: map[string]any{"model_mapping": map[string]any{"GPT-5.4": "GPT-5.4", "claude-sonnet-4.5": "claude-sonnet-4.5"}}},
	}
	want := []string{"claude-sonnet-4.5", "GPT-5.4", "gpt-5.5-*"}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := BuildAccountModelAllowlistUnion(accounts); !reflect.DeepEqual(got, want) {
				t.Errorf("concurrent union = %#v, want %#v", got, want)
			}
		}()
	}
	wg.Wait()
	modelMapping, ok := accounts[0].Credentials["model_mapping"].(map[string]any)
	if !ok {
		t.Fatalf("model_mapping type = %T, want map[string]any", accounts[0].Credentials["model_mapping"])
	}
	if got := modelMapping["gpt-5.4"]; got != "gpt-5.4" {
		t.Fatalf("input credentials were modified: %#v", got)
	}
}

func TestGroupModelAllowlistAllows(t *testing.T) {
	allowlist := GroupModelAllowlist{
		Enabled: true,
		Models:  []string{"claude-sonnet-4.5", "gemini-2.5-pro", "gpt-5.5", "grok-*"},
	}

	tests := []struct {
		name  string
		model string
		want  bool
	}{
		{name: "exact match", model: "claude-sonnet-4.5", want: true},
		{name: "case-insensitive entry match", model: "Claude-Sonnet-4.5", want: true},
		{name: "not listed", model: "claude-opus-4.6", want: false},
		{name: "thinking suffix tolerated via claude normalization", model: "claude-sonnet-4.5-thinking", want: true},
		{name: "gemini models/ prefix stripped", model: "models/gemini-2.5-pro", want: true},
		{name: "gemini models/ prefix not in list", model: "models/gemini-2.5-flash", want: false},
		{name: "openai reasoning suffix normalizes to base model", model: "gpt-5.5-codex-high", want: true},
		{name: "openai reasoning suffix on unlisted model", model: "gpt-4.1-low", want: false},
		{name: "trailing wildcard prefix match", model: "grok-4.6", want: true},
		{name: "trailing wildcard requires prefix", model: "grok", want: false},
		{name: "interior and suffix wildcard", model: "gpt-5-codex-fast", want: false},
		{name: "empty model passes (handler decides required-ness)", model: "", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := allowlist.Allows(tt.model); got != tt.want {
				t.Fatalf("Allows(%q) = %v, want %v", tt.model, got, tt.want)
			}
		})
	}

	t.Run("wildcards match at any position and remain anchored", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"gpt-*-codex-*", "*sonnet*", "gemini-?.*-pro"}}
		for _, model := range []string{"gpt-5-codex-high", "CLAUDE-SONNET-4.5", "models/claude-sonnet-4.5"} {
			if !cfg.Allows(model) {
				t.Fatalf("expected %q to match", model)
			}
		}
		for _, model := range []string{"xgpt-5-codex-high", "gpt-5-codex", "gemini-2.5-pro"} {
			if cfg.Allows(model) {
				t.Fatalf("expected %q not to match", model)
			}
		}
	})

	t.Run("disabled allowlist allows everything", func(t *testing.T) {
		disabled := GroupModelAllowlist{Enabled: false, Models: []string{"only-model"}}
		if !disabled.Allows("anything") {
			t.Fatal("disabled allowlist must allow all models")
		}
	})

	t.Run("enabled empty allowlist denies everything", func(t *testing.T) {
		empty := GroupModelAllowlist{Enabled: true}
		if empty.Allows("anything") {
			t.Fatal("enabled empty allowlist must deny all models")
		}
	})

	t.Run("bare wildcard allows everything", func(t *testing.T) {
		all := GroupModelAllowlist{Enabled: true, Models: []string{"*"}}
		if !all.Allows("claude-opus-4.6") || !all.Allows("models/gemini-2.5-pro") {
			t.Fatal("bare wildcard must allow all models")
		}
	})
}

func TestGroupModelAllowlistEnabled(t *testing.T) {
	var nilGroup *Group
	if nilGroup.ModelAllowlistEnabled() {
		t.Fatal("nil group must not report enabled")
	}
	group := &Group{}
	if group.ModelAllowlistEnabled() {
		t.Fatal("default group must not report enabled")
	}
	group.ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"m"}}
	if !group.ModelAllowlistEnabled() {
		t.Fatal("enabled group must report enabled")
	}
}

func TestGroupModelAllowlistFilterForListing(t *testing.T) {
	source := []string{"claude-opus-4.6", "claude-sonnet-4.5", "gpt-5.4", "gpt-5.5-codex", "gpt-5.5-mini", "grok-4.6"}

	t.Run("passthrough when disabled", func(t *testing.T) {
		disabled := GroupModelAllowlist{Enabled: false, Models: []string{"gpt-5.4"}}
		got := disabled.FilterForListing(source)
		if len(got) != len(source) {
			t.Fatalf("disabled allowlist must not filter, got %#v", got)
		}
	})

	t.Run("exact entries keep entry order and require source membership", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"gpt-5.5-codex", "claude-sonnet-4.5", "claude-haiku-4.5"}}
		got := cfg.FilterForListing(source)
		want := []string{"gpt-5.5-codex", "claude-sonnet-4.5"}
		if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
			t.Fatalf("got %#v want %#v", got, want)
		}
	})

	t.Run("bare wildcard expands to the full source list", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"*"}}
		got := cfg.FilterForListing([]string{"gpt-5.4"})
		if strings.Join(got, ",") != "gpt-5.4" {
			t.Fatalf("bare wildcard must expose the full source, got %#v", got)
		}
	})

	t.Run("wildcard entries expand to source order", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"claude-*", "gpt-5.5-*"}}
		got := cfg.FilterForListing(source)
		want := []string{"claude-opus-4.6", "claude-sonnet-4.5", "gpt-5.5-codex", "gpt-5.5-mini"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %#v want %#v", got, want)
		}
	})

	t.Run("interior and leading wildcards expand source models", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"gpt-*-codex", "*sonnet*"}}
		got := cfg.FilterForListing(source)
		want := []string{"gpt-5.5-codex", "claude-sonnet-4.5"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %#v want %#v", got, want)
		}
	})

	t.Run("source prefix wildcard retains only a safe infinite intersection", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"gpt-*-codex"}}
		if !cfg.Allows("gpt-5-codex") || cfg.Allows("gpt-5-mini") {
			t.Fatal("request admission must distinguish allowed and denied models")
		}
		got := cfg.FilterForListing([]string{"gpt-*"})
		if strings.Join(got, ",") != "gpt-*-codex" {
			t.Fatalf("expected safe allowlist pattern, got %#v", got)
		}
		if groupAllowlistPatternMatches(got[0], "gpt-5-mini") {
			t.Fatal("listing pattern must not expose unauthorized models")
		}
	})

	t.Run("unrepresentable wildcard intersections do not leak source patterns", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"gpt-*-codex"}}
		for _, source := range [][]string{{"gpt-5*"}, {"*-codex"}} {
			if got := cfg.FilterForListing(source); len(got) != 0 {
				t.Fatalf("source %#v would expose unauthorized models: %#v", source, got)
			}
		}
		leadingWildcard := GroupModelAllowlist{Enabled: true, Models: []string{"*codex"}}
		if got := leadingWildcard.FilterForListing([]string{"gpt-*"}); len(got) != 0 {
			t.Fatalf("source prefix would expose unauthorized models: %#v", got)
		}
	})

	t.Run("mixed exact and wildcard dedupes globally", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"gpt-*", "gpt-5.4"}}
		got := cfg.FilterForListing(source)
		want := []string{"gpt-5.4", "gpt-5.5-codex", "gpt-5.5-mini"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %#v want %#v", got, want)
		}
	})

	t.Run("thinking-tolerant exact entries resolve against source", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"claude-sonnet-4.5-thinking"}}
		got := cfg.FilterForListing(source)
		want := []string{"claude-sonnet-4.5-thinking"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %#v want %#v", got, want)
		}
	})

	t.Run("exact entries match case-insensitively against source", func(t *testing.T) {
		// 归一化保留首次出现的拼写：条目大写、来源小写也必须命中，
		// 与 Allows 的大小写不敏感语义保持「准入允许 ⇒ 列表可见」。
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"GPT-5.4"}}
		got := cfg.FilterForListing([]string{"gpt-5.4"})
		want := []string{"GPT-5.4"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %#v want %#v", got, want)
		}
	})

	t.Run("wildcard source patterns match case-insensitively", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"claude-sonnet-4.20250514"}}
		got := cfg.FilterForListing([]string{"Claude-Sonnet-4*"})
		want := []string{"claude-sonnet-4.20250514"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %#v want %#v", got, want)
		}
	})

	t.Run("wildcard source patterns whitelist exact entries", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"claude-sonnet-4.20250514"}}
		got := cfg.FilterForListing([]string{"claude-sonnet-4*"})
		want := []string{"claude-sonnet-4.20250514"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %#v want %#v", got, want)
		}
	})

	t.Run("empty source yields empty output", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true, Models: []string{"gpt-5.4"}}
		if got := cfg.FilterForListing(nil); len(got) != 0 {
			t.Fatalf("expected empty output, got %#v", got)
		}
	})

	t.Run("enabled empty config yields empty output", func(t *testing.T) {
		cfg := GroupModelAllowlist{Enabled: true}
		if got := cfg.FilterForListing(source); len(got) != 0 {
			t.Fatalf("expected empty output for enabled empty config, got %#v", got)
		}
	})
}
