// Package filter implements the Antigravity prompt normalization rules.
//
// The engine is deliberately independent of the plugin ABI so it can be tested
// without cgo. It expects the final Antigravity provider payload produced by
// the CLIProxyAPI translator and rewrites only request.systemInstruction.
package filter

import (
	"errors"
	"fmt"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
	"github.com/MoeForge/moego/regexp"
)

const (
	// AntigravityFormat is the CLIProxyAPI target format string for Antigravity.
	AntigravityFormat = "antigravity"
	// IdentityMarker is the literal 9router uses to detect an existing identity.
	IdentityMarker = "You are Antigravity"
	// expectedRuleCount is the size of the 9router 0.5.132 snapshot.
	expectedRuleCount = 56
)

// Config controls one normalize pass.
type Config struct {
	RewriteBranding      bool
	InjectIdentity       bool
	IdentityPrompt       string
	MoveSystemToUserTurn bool
	LogRewrites          bool
}

// DefaultConfig matches the plugin defaults.
func DefaultConfig() Config {
	return Config{RewriteBranding: true, InjectIdentity: true}
}

// Stats reports what a normalize pass changed. It never contains prompt text.
type Stats struct {
	RulesHit         int
	IdentityInjected bool
	MovedToUserTurn  bool
	Skipped          string
	Changed          bool
}

type ruleFile struct {
	Identity struct {
		DefaultSystemPrompt string `json:"defaultSystemPrompt"`
		IdentityLine        string `json:"identityLine"`
	} `json:"identity"`
	Rules []struct {
		Index           int    `json:"index"`
		MatchType       string `json:"matchType"`
		Pattern         string `json:"pattern"`
		Flags           string `json:"flags"`
		Replacement     string `json:"replacement"`
		ReplacementType string `json:"replacementType"`
	} `json:"rules"`
}

type compiledRule struct {
	literal        string
	re             *regexp.Regexp
	replacement    string
	casePreserving bool
}

// Engine holds compiled immutable rules and the embedded identity text.
type Engine struct {
	rules         []compiledRule
	defaultPrompt string
	identityLine  string
}

// NewEngine parses and compiles the embedded 9router rule snapshot.
func NewEngine(raw []byte) (*Engine, error) {
	var file ruleFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse rules: %w", err)
	}
	if len(file.Rules) != expectedRuleCount {
		return nil, fmt.Errorf("rules: got %d, want %d", len(file.Rules), expectedRuleCount)
	}
	if strings.TrimSpace(file.Identity.DefaultSystemPrompt) == "" {
		return nil, errors.New("rules: identity.defaultSystemPrompt is empty")
	}
	if strings.TrimSpace(file.Identity.IdentityLine) == "" {
		return nil, errors.New("rules: identity.identityLine is empty")
	}

	engine := &Engine{
		rules:         make([]compiledRule, 0, len(file.Rules)),
		defaultPrompt: file.Identity.DefaultSystemPrompt,
		identityLine:  file.Identity.IdentityLine,
	}
	var compileErrs []error
	for i, rule := range file.Rules {
		if rule.Index != i {
			return nil, fmt.Errorf("rules: index %d out of order at %d", rule.Index, i)
		}
		compiled := compiledRule{
			replacement:    rule.Replacement,
			casePreserving: rule.ReplacementType == "casePreservingRename",
		}
		switch rule.MatchType {
		case "literal":
			compiled.literal = rule.Pattern
			if compiled.replacement == "" && rule.ReplacementType != "literal" {
				compileErrs = append(compileErrs, fmt.Errorf("rule %d: literal rule has unsupported replacement type %q", i, rule.ReplacementType))
				continue
			}
		case "regex":
			compiled.re = compileRegex(rule.Pattern, rule.Flags)
			if compiled.re == nil {
				compileErrs = append(compileErrs, fmt.Errorf("rule %d: invalid regex", i))
				continue
			}
		default:
			compileErrs = append(compileErrs, fmt.Errorf("rule %d: unknown match type %q", i, rule.MatchType))
			continue
		}
		engine.rules = append(engine.rules, compiled)
	}
	if len(compileErrs) > 0 {
		return nil, errors.Join(compileErrs...)
	}
	return engine, nil
}

// DefaultPrompt returns the embedded three-line identity prompt.
func (e *Engine) DefaultPrompt() string {
	if e == nil {
		return ""
	}
	return e.defaultPrompt
}

// RuleCount returns the number of compiled rules.
func (e *Engine) RuleCount() int {
	if e == nil {
		return 0
	}
	return len(e.rules)
}

func compileRegex(pattern, flags string) *regexp.Regexp {
	prefix := ""
	if strings.Contains(flags, "i") {
		prefix += "i"
	}
	if strings.Contains(flags, "m") {
		prefix += "m"
	}
	if prefix != "" {
		pattern = "(?" + prefix + ")" + pattern
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	return compiled
}

func asAntigravity(match string) string {
	if match == strings.ToUpper(match) {
		return "ANTIGRAVITY"
	}
	if len(match) > 0 && match[0] >= 'A' && match[0] <= 'Z' {
		return "Antigravity"
	}
	return "antigravity"
}

func (e *Engine) applyRules(text string, enabled bool) (string, int) {
	if !enabled || e == nil {
		return text, 0
	}
	hits := 0
	out := text
	for _, rule := range e.rules {
		var next string
		switch {
		case rule.re != nil && rule.casePreserving:
			next = rule.re.ReplaceAllStringFunc(out, asAntigravity)
		case rule.re != nil:
			next = rule.re.ReplaceAllStringFunc(out, func(string) string { return rule.replacement })
		default:
			next = strings.ReplaceAll(out, rule.literal, rule.replacement)
		}
		if next != out {
			hits++
			out = next
		}
	}
	return out, hits
}

type partInfo struct {
	raw    []byte
	text   string
	isText bool
}

func (e *Engine) effectiveIdentityPrompt(cfg Config) string {
	if strings.TrimSpace(cfg.IdentityPrompt) != "" {
		return cfg.IdentityPrompt
	}
	return e.defaultPrompt
}

func textPartRaw(text string) []byte {
	doc := ojson.NewDocString(`{"text":""}`)
	_ = doc.Set("text", text)
	return doc.Bytes()
}

func setSystemParts(doc *ojson.Doc, path string, existing ojson.Result, parts [][]byte) {
	if existing.IsObject() {
		objDoc := ojson.NewDocString(existing.Raw)
		_ = objDoc.SetRawBytes("parts", rawArray(parts))
		_ = doc.SetRawBytes(path, objDoc.Bytes())
		return
	}
	_ = doc.SetRawBytes(path, identityInstructionRaw(parts))
}

func identityInstructionRaw(parts [][]byte) []byte {
	out := make([]byte, 0, 64)
	out = append(out, `{"role":"user","parts":`...)
	out = append(out, rawArray(parts)...)
	out = append(out, '}')
	return out
}

func rawArray(items [][]byte) []byte {
	out := make([]byte, 0, 256)
	out = append(out, '[')
	for i, item := range items {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, item...)
	}
	out = append(out, ']')
	return out
}

// Normalize rewrites one Antigravity provider payload. It returns the input
// bytes unchanged for every unsupported shape or skipped request.
func (e *Engine) Normalize(body []byte, toFormat string, cfg Config) (out []byte, stats Stats) {
	out = body
	if e == nil || len(body) == 0 {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(toFormat), AntigravityFormat) {
		return
	}
	if !ojson.ValidBytes(body) {
		return
	}
	doc := ojson.NewDoc(body)
	prefix, ok := antigravityPrefix(doc)
	if !ok {
		return
	}
	if reason := skipReason(doc, prefix); reason != "" {
		stats.Skipped = reason
		return
	}

	siPath, si := findSystemInstruction(doc, prefix)
	var infos []partInfo
	changed := false
	if si.Exists() && si.Type != ojson.Null {
		if !si.IsObject() {
			stats.Skipped = "malformed_system_instruction"
			return
		}
		parts := si.Get("parts")
		if parts.Exists() && !parts.IsArray() {
			stats.Skipped = "malformed_system_instruction"
			return
		}
		if parts.IsArray() {
			for _, part := range parts.Array() {
				if !part.IsObject() {
					infos = append(infos, partInfo{raw: []byte(part.Raw)})
					continue
				}
				textValue := part.Get("text")
				if !textValue.Exists() || textValue.Type != ojson.String {
					infos = append(infos, partInfo{raw: []byte(part.Raw)})
					continue
				}
				original := textValue.String()
				rewritten, hits := e.applyRules(original, cfg.RewriteBranding)
				stats.RulesHit += hits
				if rewritten != original {
					changed = true
				}
				if strings.TrimSpace(rewritten) == "" {
					changed = true
					continue
				}
				raw := []byte(part.Raw)
				if rewritten != original {
					partDoc := ojson.NewDocString(part.Raw)
					_ = partDoc.Set("text", rewritten)
					raw = partDoc.Bytes()
				}
				infos = append(infos, partInfo{raw: raw, text: rewritten, isText: true})
			}
		}
	}

	identityPrompt := e.effectiveIdentityPrompt(cfg)
	hasIdentity := false
	for _, info := range infos {
		if info.isText && strings.Contains(info.text, IdentityMarker) {
			hasIdentity = true
			break
		}
	}

	if cfg.MoveSystemToUserTurn {
		kept := make([][]byte, 0, len(infos))
		moved := make([][]byte, 0, len(infos))
		for _, info := range infos {
			if info.isText && !isIdentityText(info.text, identityPrompt, e.identityLine) {
				moved = append(moved, info.raw)
				continue
			}
			kept = append(kept, info.raw)
		}
		if len(moved) > 0 {
			prependSystemToContents(doc, prefix, moved)
			changed = true
			stats.MovedToUserTurn = true
		}
		keptHasIdentity := false
		for _, raw := range kept {
			part := ojson.NewDoc(raw)
			text := part.Get("text")
			if text.Exists() && text.Type == ojson.String && strings.Contains(text.String(), IdentityMarker) {
				keptHasIdentity = true
				break
			}
		}
		if cfg.InjectIdentity && !keptHasIdentity {
			kept = prependRaw(kept, textPartRaw(identityPrompt))
			changed = true
			stats.IdentityInjected = true
		}
		if !changed {
			return body, stats
		}
		if len(kept) == 0 {
			if si.Exists() {
				_ = doc.Delete(siPath)
			}
		} else {
			setSystemParts(doc, siPath, si, kept)
		}
	} else {
		if cfg.InjectIdentity && !hasIdentity {
			infos = prependPartInfo(infos, textPartRaw(identityPrompt))
			changed = true
			stats.IdentityInjected = true
		}
		if !changed {
			return body, stats
		}
		parts := make([][]byte, 0, len(infos))
		for _, info := range infos {
			parts = append(parts, info.raw)
		}
		if len(parts) == 0 {
			if si.Exists() {
				_ = doc.Delete(siPath)
			}
		} else {
			setSystemParts(doc, siPath, si, parts)
		}
	}

	stats.Changed = true
	return doc.Bytes(), stats
}

func prependRaw(items [][]byte, first []byte) [][]byte {
	out := make([][]byte, 0, len(items)+1)
	out = append(out, first)
	out = append(out, items...)
	return out
}

func prependPartInfo(items []partInfo, raw []byte) []partInfo {
	out := make([]partInfo, 0, len(items)+1)
	out = append(out, partInfo{raw: raw})
	out = append(out, items...)
	return out
}

func isIdentityText(text, identityPrompt, identityLine string) bool {
	trimmed := strings.TrimSpace(text)
	return trimmed == strings.TrimSpace(identityPrompt) || trimmed == strings.TrimSpace(identityLine)
}

func findSystemInstruction(doc *ojson.Doc, prefix string) (string, ojson.Result) {
	for _, key := range []string{"systemInstruction", "system_instruction"} {
		path := prefix + key
		if result := doc.Get(path); result.Exists() {
			return path, result
		}
	}
	return prefix + "systemInstruction", ojson.Result{}
}

func antigravityPrefix(doc *ojson.Doc) (string, bool) {
	if request := doc.Get("request"); request.IsObject() {
		if request.Get("contents").IsArray() || request.Get("systemInstruction").Exists() || request.Get("system_instruction").Exists() {
			return "request.", true
		}
		if hasContinuationToken(request) || request.Get("labels").IsObject() {
			return "request.", true
		}
		return "", false
	}
	if doc.Get("contents").IsArray() || doc.Get("systemInstruction").Exists() || doc.Get("system_instruction").Exists() {
		return "", true
	}
	return "", false
}

func hasContinuationToken(node ojson.Result) bool {
	for _, key := range []string{"continuationToken", "continuation_token"} {
		value := node.Get(key)
		if value.Exists() && strings.TrimSpace(value.String()) != "" {
			return true
		}
	}
	return false
}

func skipReason(doc *ojson.Doc, prefix string) string {
	for _, path := range []string{prefix + "continuationToken", prefix + "continuation_token", "continuationToken", "continuation_token"} {
		value := doc.Get(path)
		if value.Exists() && strings.TrimSpace(value.String()) != "" {
			return "continuation"
		}
	}
	for _, path := range []string{prefix + "labels", "labels"} {
		labels := doc.Get(path)
		if !labels.IsObject() {
			continue
		}
		if keepAlive := labels.Get("prompt_cache_keep_alive"); keepAlive.Exists() && strings.EqualFold(strings.TrimSpace(keepAlive.String()), "true") {
			return "keepalive"
		}
		if requestID := labels.Get("request_id"); requestID.Exists() && strings.Contains(requestID.String(), "-keepalive-") {
			return "keepalive"
		}
	}
	for _, path := range []string{prefix + "requestType", "requestType"} {
		value := doc.Get(path)
		if !value.Exists() {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(value.String())) {
		case "web_search":
			return "web_search"
		case "prompt_cache_keep_alive":
			return "keepalive"
		}
	}
	return ""
}

func prependSystemToContents(doc *ojson.Doc, prefix string, moved [][]byte) {
	contentsPath := prefix + "contents"
	contents := doc.Get(contentsPath)
	if contents.IsArray() && len(contents.Array()) > 0 {
		first := contents.Array()[0]
		merge := first.IsObject() && strings.EqualFold(first.Get("role").String(), "user")
		if merge {
			for _, part := range first.Get("parts").Array() {
				if part.Get("functionResponse").Exists() || part.Get("function_response").Exists() {
					merge = false
					break
				}
			}
		}
		if merge && first.Get("parts").IsArray() {
			existing := first.Get("parts").Array()
			parts := make([][]byte, 0, len(moved)+len(existing))
			parts = append(parts, moved...)
			for _, part := range existing {
				parts = append(parts, []byte(part.Raw))
			}
			_ = doc.SetRawBytes(contentsPath+".0.parts", rawArray(parts))
			return
		}
		turns := make([][]byte, 0, len(contents.Array())+1)
		turns = append(turns, userTurnRaw(moved))
		for _, content := range contents.Array() {
			turns = append(turns, []byte(content.Raw))
		}
		_ = doc.SetRawBytes(contentsPath, rawArray(turns))
		return
	}
	_ = doc.SetRawBytes(contentsPath, rawArray([][]byte{userTurnRaw(moved)}))
}

func userTurnRaw(parts [][]byte) []byte {
	out := make([]byte, 0, 64)
	out = append(out, `{"role":"user","parts":`...)
	out = append(out, rawArray(parts)...)
	out = append(out, '}')
	return out
}
