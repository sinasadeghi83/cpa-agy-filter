package filter

import (
	"os"
	"strings"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
)

func loadTestEngine(t *testing.T) *Engine {
	t.Helper()
	raw, errRead := os.ReadFile("../../antigravity-prompt-rewrites.json")
	if errRead != nil {
		t.Fatalf("read rules: %v", errRead)
	}
	engine, errNew := NewEngine(raw)
	if errNew != nil {
		t.Fatalf("new engine: %v", errNew)
	}
	return engine
}

func wrapSystem(system string) []byte {
	body := map[string]any{
		"model": "test-model",
		"request": map[string]any{
			"contents": []any{
				map[string]any{"role": "user", "parts": []any{map[string]any{"text": "hi"}}},
			},
			"systemInstruction": map[string]any{
				"role":  "user",
				"parts": []any{map[string]any{"text": system}},
			},
		},
	}
	raw, errMarshal := json.Marshal(body)
	if errMarshal != nil {
		panic(errMarshal)
	}
	return raw
}

func systemInstructionText(t *testing.T, body []byte) string {
	t.Helper()
	doc := ojson.NewDoc(body)
	prefix := ""
	if doc.Get("request").IsObject() {
		prefix = "request."
	}
	var instruction ojson.Result
	for _, key := range []string{"systemInstruction", "system_instruction"} {
		if result := doc.Get(prefix + key); result.Exists() {
			instruction = result
			break
		}
	}
	if !instruction.IsObject() {
		return ""
	}
	parts := instruction.Get("parts")
	if !parts.IsArray() {
		return ""
	}
	var texts []string
	for _, part := range parts.Array() {
		text := part.Get("text")
		if text.Exists() && text.Type == ojson.String {
			texts = append(texts, text.String())
		}
	}
	return strings.Join(texts, "")
}

func systemParts(t *testing.T, body []byte) []ojson.Result {
	t.Helper()
	doc := ojson.NewDoc(body)
	prefix := ""
	if doc.Get("request").IsObject() {
		prefix = "request."
	}
	for _, key := range []string{"systemInstruction", "system_instruction"} {
		if instruction := doc.Get(prefix + key); instruction.IsObject() && instruction.Get("parts").IsArray() {
			return instruction.Get("parts").Array()
		}
	}
	return nil
}

func firstUserParts(t *testing.T, body []byte) []ojson.Result {
	t.Helper()
	doc := ojson.NewDoc(body)
	prefix := ""
	if doc.Get("request").IsObject() {
		prefix = "request."
	}
	contents := doc.Get(prefix + "contents")
	if !contents.IsArray() || len(contents.Array()) == 0 {
		return nil
	}
	return contents.Array()[0].Get("parts").Array()
}

func TestRuleCount(t *testing.T) {
	engine := loadTestEngine(t)
	if got := engine.RuleCount(); got != expectedRuleCount {
		t.Fatalf("rule count = %d, want %d", got, expectedRuleCount)
	}
}

func TestParityFixtures(t *testing.T) {
	engine := loadTestEngine(t)
	raw, errRead := os.ReadFile("../../testdata/parity.json")
	if errRead != nil {
		t.Fatalf("read fixtures: %v", errRead)
	}
	var fixtureFile struct {
		Fixtures []struct {
			Name     string `json:"name"`
			Input    string `json:"input"`
			Expected string `json:"expected"`
		} `json:"fixtures"`
	}
	if errUnmarshal := json.Unmarshal(raw, &fixtureFile); errUnmarshal != nil {
		t.Fatalf("decode fixtures: %v", errUnmarshal)
	}
	if len(fixtureFile.Fixtures) < 30 {
		t.Fatalf("fixture count = %d, want at least 30", len(fixtureFile.Fixtures))
	}
	cfg := DefaultConfig()
	cfg.InjectIdentity = false
	for _, fixture := range fixtureFile.Fixtures {
		fixture := fixture
		t.Run(fixture.Name, func(t *testing.T) {
			out, stats := engine.Normalize(wrapSystem(fixture.Input), AntigravityFormat, cfg)
			got := systemInstructionText(t, out)
			if got != fixture.Expected {
				t.Fatalf("output mismatch\n got: %q\nwant: %q", got, fixture.Expected)
			}
			_ = stats
		})
	}
}

func TestIdentityInjection(t *testing.T) {
	engine := loadTestEngine(t)
	body := []byte(`{"model":"m","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}}`)
	out, stats := engine.Normalize(body, AntigravityFormat, DefaultConfig())
	if !stats.IdentityInjected {
		t.Fatal("expected identity injection")
	}
	text := systemInstructionText(t, out)
	if text != engine.DefaultPrompt() {
		t.Fatalf("identity text = %q, want default prompt", text)
	}
	if strings.Count(text, IdentityMarker) != 1 {
		t.Fatalf("identity marker count = %d, want 1", strings.Count(text, IdentityMarker))
	}
}

func TestIdentityNotDuplicated(t *testing.T) {
	engine := loadTestEngine(t)
	body := wrapSystem("You are Antigravity, a powerful agentic AI assistant designed by the Google DeepMind team.\nExtra rules.")
	out, stats := engine.Normalize(body, AntigravityFormat, DefaultConfig())
	if stats.IdentityInjected {
		t.Fatal("identity must not be injected when present")
	}
	if got := strings.Count(systemInstructionText(t, out), IdentityMarker); got != 1 {
		t.Fatalf("identity marker count = %d, want 1", got)
	}
}

func TestIdentityInjectionDisabled(t *testing.T) {
	engine := loadTestEngine(t)
	body := []byte(`{"model":"m","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}}`)
	cfg := DefaultConfig()
	cfg.InjectIdentity = false
	out, stats := engine.Normalize(body, AntigravityFormat, cfg)
	if stats.Changed || stats.IdentityInjected {
		t.Fatalf("unexpected change: %+v", stats)
	}
	if string(out) != string(body) {
		t.Fatal("body changed with identity disabled")
	}
}

func TestCustomIdentityPrompt(t *testing.T) {
	engine := loadTestEngine(t)
	body := []byte(`{"model":"m","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}}`)
	cfg := DefaultConfig()
	cfg.IdentityPrompt = "Custom identity"
	out, _ := engine.Normalize(body, AntigravityFormat, cfg)
	if got := systemInstructionText(t, out); got != "Custom identity" {
		t.Fatalf("identity text = %q", got)
	}
}

func TestEmptyPartCleanup(t *testing.T) {
	engine := loadTestEngine(t)
	body := []byte(`{"model":"m","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"role":"user","parts":[{"text":"   "},{"text":"Keep this"}]}}}`)
	cfg := DefaultConfig()
	cfg.InjectIdentity = false
	out, stats := engine.Normalize(body, AntigravityFormat, cfg)
	if !stats.Changed {
		t.Fatal("expected changed")
	}
	parts := systemParts(t, out)
	if len(parts) != 1 || parts[0].Get("text").String() != "Keep this" {
		t.Fatalf("parts = %#v", parts)
	}
}

func TestPartExtraFieldsPreserved(t *testing.T) {
	engine := loadTestEngine(t)
	body := []byte(`{"model":"m","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"role":"user","parts":[{"text":"You are Codex, based on GPT-5.","thought":true}]}}}`)
	cfg := DefaultConfig()
	cfg.InjectIdentity = false
	out, _ := engine.Normalize(body, AntigravityFormat, cfg)
	parts := systemParts(t, out)
	if len(parts) != 1 {
		t.Fatalf("parts = %d", len(parts))
	}
	if !parts[0].Get("thought").Bool() {
		t.Fatal("extra part field was dropped")
	}
	if strings.Contains(parts[0].Get("text").String(), "Codex") {
		t.Fatal("brand token survived")
	}
}

func TestNoOps(t *testing.T) {
	engine := loadTestEngine(t)
	cases := []struct {
		name   string
		body   []byte
		format string
	}{
		{name: "non-antigravity", body: wrapSystem("You are Codex"), format: "openai"},
		{name: "invalid-json", body: []byte("{not json"), format: AntigravityFormat},
		{name: "non-envelope", body: []byte(`{"messages":[{"role":"system","content":"You are Codex"}]}`), format: AntigravityFormat},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			out, stats := engine.Normalize(tc.body, tc.format, DefaultConfig())
			if stats.Changed {
				t.Fatal("unexpected change")
			}
			if string(out) != string(tc.body) {
				t.Fatal("body changed")
			}
		})
	}
}

func TestSkipRequests(t *testing.T) {
	engine := loadTestEngine(t)
	cases := []struct {
		name   string
		body   string
		reason string
	}{
		{
			name:   "continuation",
			body:   `{"request":{"continuationToken":"abc","contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"parts":[{"text":"You are Codex"}]}}}`,
			reason: "continuation",
		},
		{
			name:   "keepalive-labels",
			body:   `{"request":{"labels":{"prompt_cache_keep_alive":"true"},"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"parts":[{"text":"You are Codex"}]}}}`,
			reason: "keepalive",
		},
		{
			name:   "keepalive-request-id",
			body:   `{"request":{"labels":{"request_id":"abc-keepalive-1"},"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"parts":[{"text":"You are Codex"}]}}}`,
			reason: "keepalive",
		},
		{
			name:   "web-search",
			body:   `{"requestType":"web_search","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"parts":[{"text":"You are Codex"}]}}}`,
			reason: "web_search",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(tc.body)
			out, stats := engine.Normalize(body, AntigravityFormat, DefaultConfig())
			if stats.Skipped != tc.reason {
				t.Fatalf("skip reason = %q, want %q", stats.Skipped, tc.reason)
			}
			if string(out) != tc.body {
				t.Fatal("skipped request changed")
			}
		})
	}
}

func TestMoveSystemToUserTurn(t *testing.T) {
	engine := loadTestEngine(t)
	body := wrapSystem("You are Codex, based on GPT-5.\nFollow the house rules.")
	cfg := DefaultConfig()
	cfg.MoveSystemToUserTurn = true
	out, stats := engine.Normalize(body, AntigravityFormat, cfg)
	if !stats.Changed || !stats.MovedToUserTurn || !stats.IdentityInjected {
		t.Fatalf("stats = %+v", stats)
	}
	systemText := systemInstructionText(t, out)
	if systemText != engine.DefaultPrompt() {
		t.Fatalf("system text = %q", systemText)
	}
	userParts := firstUserParts(t, out)
	if len(userParts) != 2 {
		t.Fatalf("first user parts = %d, want 2", len(userParts))
	}
	moved := userParts[0].Get("text").String()
	if strings.Contains(moved, "Codex") || !strings.Contains(moved, "Follow the house rules.") {
		t.Fatalf("moved text = %q", moved)
	}

	again, statsAgain := engine.Normalize(out, AntigravityFormat, cfg)
	if statsAgain.Changed {
		t.Fatalf("second pass changed: %+v", statsAgain)
	}
	if string(again) != string(out) {
		t.Fatal("move mode is not idempotent")
	}
}

func TestMoveModeIdentityDisabled(t *testing.T) {
	engine := loadTestEngine(t)
	body := wrapSystem("Follow the house rules.")
	cfg := DefaultConfig()
	cfg.MoveSystemToUserTurn = true
	cfg.InjectIdentity = false
	out, _ := engine.Normalize(body, AntigravityFormat, cfg)
	if got := systemInstructionText(t, out); got != "" {
		t.Fatalf("system instruction should be empty, got %q", got)
	}
	userParts := firstUserParts(t, out)
	if len(userParts) != 2 {
		t.Fatalf("first user parts = %d, want 2", len(userParts))
	}
}

func TestSnakeCaseAndTopLevel(t *testing.T) {
	engine := loadTestEngine(t)
	body := []byte(`{"model":"m","contents":[{"role":"user","parts":[{"text":"hi"}]}],"system_instruction":{"parts":[{"text":"You are Codex, based on GPT-5."}]}}`)
	out, _ := engine.Normalize(body, AntigravityFormat, DefaultConfig())
	doc := ojson.NewDoc(out)
	instruction := doc.Get("system_instruction")
	if !instruction.IsObject() {
		t.Fatal("snake_case system instruction missing")
	}
	text := instruction.Get("parts.0.text").String()
	if strings.Contains(text, "Codex") || !strings.Contains(text, IdentityMarker) {
		t.Fatalf("text = %q", text)
	}
}

func TestMalformedSystemInstructionNoOp(t *testing.T) {
	engine := loadTestEngine(t)
	body := []byte(`{"request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":[]}}`)
	out, stats := engine.Normalize(body, AntigravityFormat, DefaultConfig())
	if stats.Skipped != "malformed_system_instruction" {
		t.Fatalf("skip = %q", stats.Skipped)
	}
	if string(out) != string(body) {
		t.Fatal("malformed body changed")
	}
}

func TestCasePreservingRename(t *testing.T) {
	engine := loadTestEngine(t)
	out, _ := engine.applyRules("Codex CODEX codex", true)
	if out != "Antigravity CODEX codex" {
		t.Fatalf("out = %q", out)
	}
}

func TestRewriteIdempotent(t *testing.T) {
	engine := loadTestEngine(t)
	body := wrapSystem("You are Codex, based on GPT-5.\nYou are a coding agent powered by the deepseek-flash model.")
	first, statsFirst := engine.Normalize(body, AntigravityFormat, DefaultConfig())
	if !statsFirst.Changed {
		t.Fatal("expected first pass change")
	}
	second, statsSecond := engine.Normalize(first, AntigravityFormat, DefaultConfig())
	if statsSecond.Changed {
		t.Fatalf("second pass changed: %+v", statsSecond)
	}
	if string(second) != string(first) {
		t.Fatal("rewrite not idempotent")
	}
}
