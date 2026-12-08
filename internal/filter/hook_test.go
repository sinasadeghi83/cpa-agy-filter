package filter

import (
	"context"
	"strings"
	"sync"
	"testing"

	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

const testSourceFormat sdktranslator.Format = "agy-filter-test-source"

var registerTestTranslator sync.Once

type translatingHooks struct {
	engine *Engine
	cfg    Config
}

func (h translatingHooks) NormalizeRequest(ctx context.Context, from, to sdktranslator.Format, model string, body []byte, stream bool) []byte {
	out, _ := h.engine.Normalize(body, to.String(), h.cfg)
	return out
}

func (h translatingHooks) TranslateRequest(context.Context, sdktranslator.Format, sdktranslator.Format, string, []byte, bool) ([]byte, bool) {
	return nil, false
}

func (h translatingHooks) NormalizeResponseBefore(context.Context, sdktranslator.Format, sdktranslator.Format, string, []byte, []byte, []byte, bool) []byte {
	return nil
}

func (h translatingHooks) TranslateResponse(context.Context, sdktranslator.Format, sdktranslator.Format, string, []byte, []byte, []byte, bool) ([]byte, bool) {
	return nil, false
}

func (h translatingHooks) NormalizeResponseAfter(context.Context, sdktranslator.Format, sdktranslator.Format, string, []byte, []byte, []byte, bool) []byte {
	return nil
}

func registerTranslator() {
	registerTestTranslator.Do(func() {
		sdktranslator.RegisterRequestEnvelope(testSourceFormat, sdktranslator.FormatAntigravity, func(_ context.Context, req sdktranslator.RequestEnvelope) sdktranslator.RequestEnvelope {
			req.Body = []byte(`{"model":"test","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"role":"user","parts":[{"text":"You are Codex, based on GPT-5.\nFollow the house rules."}]}}}`)
			return req
		})
	})
}

func TestNormalizerRunsAfterNativeTranslation(t *testing.T) {
	engine := loadTestEngine(t)
	registerTranslator()
	cfg := DefaultConfig()
	sdktranslator.SetPluginHooks(translatingHooks{engine: engine, cfg: cfg})
	t.Cleanup(func() { sdktranslator.SetPluginHooks(nil) })

	out := sdktranslator.TranslateRequestEnvelope(context.Background(), testSourceFormat, sdktranslator.FormatAntigravity, sdktranslator.RequestEnvelope{
		Format: testSourceFormat,
		Model:  "test",
		Body:   []byte(`{"placeholder":true}`),
		Stream: false,
	})
	text := systemInstructionText(t, out.Body)
	if strings.Contains(text, "Codex") {
		t.Fatalf("brand token survived: %q", text)
	}
	if !strings.Contains(text, IdentityMarker) {
		t.Fatalf("identity missing: %q", text)
	}
	if !strings.Contains(text, "Follow the house rules.") {
		t.Fatalf("client instructions lost: %q", text)
	}
}

func TestNormalizerRunsOnFallbackPath(t *testing.T) {
	engine := loadTestEngine(t)
	cfg := DefaultConfig()
	sdktranslator.SetPluginHooks(translatingHooks{engine: engine, cfg: cfg})
	t.Cleanup(func() { sdktranslator.SetPluginHooks(nil) })

	body := []byte(`{"model":"test","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"role":"user","parts":[{"text":"You are Cursor."}]}}}`)
	out := sdktranslator.TranslateRequestEnvelope(context.Background(), sdktranslator.FormatAntigravity, sdktranslator.FormatAntigravity, sdktranslator.RequestEnvelope{
		Format: sdktranslator.FormatAntigravity,
		Model:  "test",
		Body:   body,
	})
	text := systemInstructionText(t, out.Body)
	if strings.Contains(text, "Cursor") {
		t.Fatalf("brand token survived: %q", text)
	}
	if !strings.Contains(text, IdentityMarker) {
		t.Fatalf("identity missing: %q", text)
	}
}
