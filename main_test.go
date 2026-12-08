package main

import (
	"strings"
	"sync"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func resetPluginState() {
	engineOnce = sync.Once{}
	engine = nil
	engineErr = nil
	currentConfig.Store(nil)
}

func decodeResult(t *testing.T, raw []byte, target any) {
	t.Helper()
	var envelope pluginabi.Envelope
	if errUnmarshal := json.Unmarshal(raw, &envelope); errUnmarshal != nil {
		t.Fatalf("decode envelope: %v", errUnmarshal)
	}
	if !envelope.OK {
		t.Fatalf("envelope not ok: %s", string(raw))
	}
	if errResult := json.Unmarshal(envelope.Result, target); errResult != nil {
		t.Fatalf("decode result: %v", errResult)
	}
}

func reconfigure(t *testing.T, yamlConfig string) {
	t.Helper()
	requestRaw, errMarshal := json.Marshal(lifecycleRequest{ConfigYAML: []byte(yamlConfig)})
	if errMarshal != nil {
		t.Fatalf("marshal lifecycle request: %v", errMarshal)
	}
	if _, errHandle := handleMethod(pluginabi.MethodPluginReconfigure, requestRaw); errHandle != nil {
		t.Fatalf("reconfigure: %v", errHandle)
	}
}

func normalizeBody(t *testing.T, body []byte, toFormat string) pluginapi.PayloadResponse {
	t.Helper()
	requestRaw, errMarshal := json.Marshal(pluginapi.RequestTransformRequest{
		FromFormat: "openai",
		ToFormat:   toFormat,
		Model:      "test-model",
		Body:       body,
	})
	if errMarshal != nil {
		t.Fatalf("marshal normalize request: %v", errMarshal)
	}
	raw, errHandle := handleMethod(pluginabi.MethodRequestNormalize, requestRaw)
	if errHandle != nil {
		t.Fatalf("normalize: %v", errHandle)
	}
	var response pluginapi.PayloadResponse
	decodeResult(t, raw, &response)
	return response
}

func antigravityBody(systemText string) []byte {
	body := map[string]any{
		"model": "test",
		"request": map[string]any{
			"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "hi"}}}},
			"systemInstruction": map[string]any{
				"role":  "user",
				"parts": []any{map[string]any{"text": systemText}},
			},
		},
	}
	raw, _ := json.Marshal(body)
	return raw
}

func TestRegistration(t *testing.T) {
	resetPluginState()
	raw, errHandle := handleMethod(pluginabi.MethodPluginRegister, []byte(`{}`))
	if errHandle != nil {
		t.Fatalf("register: %v", errHandle)
	}
	var registration registration
	decodeResult(t, raw, &registration)
	if registration.SchemaVersion != pluginabi.SchemaVersion {
		t.Fatalf("schema version = %d", registration.SchemaVersion)
	}
	if registration.Metadata.Name != pluginName || registration.Metadata.Version != pluginVersion {
		t.Fatalf("metadata = %+v", registration.Metadata)
	}
	if !registration.Capabilities.RequestNormalizer {
		t.Fatal("request_normalizer capability missing")
	}
	if len(registration.Metadata.ConfigFields) != 5 {
		t.Fatalf("config fields = %d, want 5", len(registration.Metadata.ConfigFields))
	}
}

func TestNormalizeInjectsIdentity(t *testing.T) {
	resetPluginState()
	if _, errHandle := handleMethod(pluginabi.MethodPluginRegister, []byte(`{}`)); errHandle != nil {
		t.Fatalf("register: %v", errHandle)
	}
	body := []byte(`{"model":"m","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}}`)
	response := normalizeBody(t, body, "antigravity")
	if !strings.Contains(string(response.Body), "You are Antigravity") {
		t.Fatalf("identity missing: %s", string(response.Body))
	}
}

func TestReconfigureDisablesIdentity(t *testing.T) {
	resetPluginState()
	if _, errHandle := handleMethod(pluginabi.MethodPluginRegister, []byte(`{}`)); errHandle != nil {
		t.Fatalf("register: %v", errHandle)
	}
	reconfigure(t, "inject_identity: false\n")
	body := []byte(`{"model":"m","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}}`)
	response := normalizeBody(t, body, "antigravity")
	if string(response.Body) != string(body) {
		t.Fatalf("body changed with identity disabled: %s", string(response.Body))
	}
	reconfigure(t, "inject_identity: true\n")
	response = normalizeBody(t, body, "antigravity")
	if !strings.Contains(string(response.Body), "You are Antigravity") {
		t.Fatal("identity not restored after reconfigure")
	}
}

func TestNormalizeNonAntigravityNoop(t *testing.T) {
	resetPluginState()
	if _, errHandle := handleMethod(pluginabi.MethodPluginRegister, []byte(`{}`)); errHandle != nil {
		t.Fatalf("register: %v", errHandle)
	}
	body := []byte(`{"messages":[{"role":"system","content":"You are Codex"}]}`)
	response := normalizeBody(t, body, "openai")
	if string(response.Body) != string(body) {
		t.Fatal("non-antigravity body changed")
	}
}

func TestInvalidConfigRejected(t *testing.T) {
	resetPluginState()
	if _, errHandle := handleMethod(pluginabi.MethodPluginRegister, []byte(`{}`)); errHandle != nil {
		t.Fatalf("register: %v", errHandle)
	}
	requestRaw, _ := json.Marshal(lifecycleRequest{ConfigYAML: []byte(": not yaml :")})
	if _, errHandle := handleMethod(pluginabi.MethodPluginReconfigure, requestRaw); errHandle == nil {
		t.Fatal("expected invalid config error")
	}
}

func TestUnknownMethod(t *testing.T) {
	raw, errHandle := handleMethod("unknown.method", nil)
	if errHandle != nil {
		t.Fatalf("handle: %v", errHandle)
	}
	var envelope pluginabi.Envelope
	if errUnmarshal := json.Unmarshal(raw, &envelope); errUnmarshal != nil {
		t.Fatalf("decode: %v", errUnmarshal)
	}
	if envelope.OK || envelope.Error == nil || envelope.Error.Code != "unknown_method" {
		t.Fatalf("unexpected envelope: %s", string(raw))
	}
}

func TestMalformedNormalizeRequest(t *testing.T) {
	resetPluginState()
	if _, errHandle := handleMethod(pluginabi.MethodPluginRegister, []byte(`{}`)); errHandle != nil {
		t.Fatalf("register: %v", errHandle)
	}
	if _, errHandle := handleMethod(pluginabi.MethodRequestNormalize, []byte("{bad")); errHandle == nil {
		t.Fatal("expected decode error")
	}
}

func TestBodyRoundTripPreservesPayload(t *testing.T) {
	resetPluginState()
	if _, errHandle := handleMethod(pluginabi.MethodPluginRegister, []byte(`{}`)); errHandle != nil {
		t.Fatalf("register: %v", errHandle)
	}
	body := antigravityBody("You are Codex, based on GPT-5.")
	response := normalizeBody(t, body, "antigravity")
	doc := ojson.NewDoc(response.Body)
	text := doc.Get("request.systemInstruction.parts.0.text").String()
	if strings.Contains(text, "Codex") {
		t.Fatalf("brand survived: %q", text)
	}
}
