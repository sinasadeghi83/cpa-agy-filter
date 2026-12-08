// Antigravity Prompt Filter is a CLIProxyAPI dynamic plugin that normalizes
// request.systemInstruction for the Antigravity provider.
package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef struct {
	void* ptr;
	size_t len;
} cliproxy_buffer;

typedef int (*cliproxy_host_call_fn)(void*, const char*, const uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_host_free_fn)(void*, size_t);

typedef struct {
	uint32_t abi_version;
	void* host_ctx;
	cliproxy_host_call_fn call;
	cliproxy_host_free_fn free_buffer;
} cliproxy_host_api;

typedef int (*cliproxy_plugin_call_fn)(char*, uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_plugin_free_fn)(void*, size_t);
typedef void (*cliproxy_plugin_shutdown_fn)(void);

typedef struct {
	uint32_t abi_version;
	cliproxy_plugin_call_fn call;
	cliproxy_plugin_free_fn free_buffer;
	cliproxy_plugin_shutdown_fn shutdown;
} cliproxy_plugin_api;

extern int cliproxyPluginCall(char*, uint8_t*, size_t, cliproxy_buffer*);
extern void cliproxyPluginFree(void*, size_t);
extern void cliproxyPluginShutdown(void);

static const cliproxy_host_api* stored_host;

static void store_host_api(const cliproxy_host_api* host) {
	stored_host = host;
}

static int call_host_api(const char* method, const uint8_t* request, size_t request_len, cliproxy_buffer* response) {
	if (stored_host == NULL || stored_host->call == NULL) {
		return 1;
	}
	return stored_host->call(stored_host->host_ctx, method, request, request_len, response);
}

static void free_host_buffer(void* ptr, size_t len) {
	if (stored_host != NULL && stored_host->free_buffer != NULL && ptr != NULL) {
		stored_host->free_buffer(ptr, len);
	}
}
*/
import "C"

import (
	_ "embed"
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"gopkg.in/yaml.v3"

	"cpa-agy-filter/internal/filter"
)

//go:embed antigravity-prompt-rewrites.json
var embeddedRules []byte

const (
	pluginID      = "antigravity-prompt-filter"
	pluginName    = "Antigravity Prompt Filter"
	pluginVersion = "0.1.0"
	pluginRepo    = "https://github.com/sinasadeghi83/cpa-agy-filter"
)

var (
	engineOnce    sync.Once
	engine        *filter.Engine
	engineErr     error
	currentConfig atomic.Pointer[filter.Config]
)

type lifecycleRequest struct {
	ConfigYAML []byte `json:"config_yaml"`
}

type configYAML struct {
	RewriteBranding      *bool   `yaml:"rewrite_branding"`
	InjectIdentity       *bool   `yaml:"inject_identity"`
	IdentityPrompt       *string `yaml:"identity_prompt"`
	MoveSystemToUserTurn *bool   `yaml:"move_system_to_user_turn"`
	LogRewrites          *bool   `yaml:"log_rewrites"`
}

type registration struct {
	SchemaVersion uint32                 `json:"schema_version"`
	Metadata      pluginapi.Metadata     `json:"metadata"`
	Capabilities  registrationCapability `json:"capabilities"`
}

type registrationCapability struct {
	RequestNormalizer bool `json:"request_normalizer"`
}

func main() {}

//export cliproxy_plugin_init
func cliproxy_plugin_init(host *C.cliproxy_host_api, plugin *C.cliproxy_plugin_api) C.int {
	if plugin == nil {
		return 1
	}
	C.store_host_api(host)
	plugin.abi_version = C.uint32_t(pluginabi.ABIVersion)
	plugin.call = C.cliproxy_plugin_call_fn(C.cliproxyPluginCall)
	plugin.free_buffer = C.cliproxy_plugin_free_fn(C.cliproxyPluginFree)
	plugin.shutdown = C.cliproxy_plugin_shutdown_fn(C.cliproxyPluginShutdown)
	return 0
}

//export cliproxyPluginCall
func cliproxyPluginCall(method *C.char, request *C.uint8_t, requestLen C.size_t, response *C.cliproxy_buffer) C.int {
	if response != nil {
		response.ptr = nil
		response.len = 0
	}
	if method == nil {
		writeResponse(response, errorEnvelope("invalid_method", "method is required"))
		return 1
	}
	var requestBytes []byte
	if request != nil && requestLen > 0 {
		requestBytes = C.GoBytes(unsafe.Pointer(request), C.int(requestLen))
	}
	raw, errHandle := safeHandle(C.GoString(method), requestBytes)
	if errHandle != nil {
		writeResponse(response, errorEnvelope("plugin_error", errHandle.Error()))
		return 1
	}
	writeResponse(response, raw)
	return 0
}

//export cliproxyPluginFree
func cliproxyPluginFree(ptr unsafe.Pointer, len C.size_t) {
	if ptr != nil {
		C.free(ptr)
	}
	_ = len
}

//export cliproxyPluginShutdown
func cliproxyPluginShutdown() {}

func safeHandle(method string, request []byte) (raw []byte, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			raw = errorEnvelope("plugin_panic", fmt.Sprintf("plugin panic: %v", recovered))
			err = nil
		}
	}()
	return handleMethod(method, request)
}

func handleMethod(method string, request []byte) ([]byte, error) {
	switch method {
	case pluginabi.MethodPluginRegister, pluginabi.MethodPluginReconfigure:
		if errConfigure := configure(request); errConfigure != nil {
			return nil, errConfigure
		}
		if errEngine := ensureEngine(); errEngine != nil {
			return nil, errEngine
		}
		return okEnvelope(pluginRegistration())
	case pluginabi.MethodRequestNormalize:
		return normalizeRequest(request)
	case pluginabi.MethodPluginQuiesce, pluginabi.MethodPluginShutdown:
		return okEnvelope(struct{}{})
	default:
		return errorEnvelope("unknown_method", "unknown method: "+method), nil
	}
}

func ensureEngine() error {
	engineOnce.Do(func() {
		engine, engineErr = filter.NewEngine(embeddedRules)
		if engineErr == nil {
			cfg := filter.DefaultConfig()
			currentConfig.Store(&cfg)
		}
	})
	return engineErr
}

func configure(raw []byte) error {
	cfg := filter.DefaultConfig()
	var req lifecycleRequest
	if len(raw) > 0 {
		if errUnmarshal := json.Unmarshal(raw, &req); errUnmarshal != nil {
			return fmt.Errorf("decode config: %w", errUnmarshal)
		}
	}
	if len(req.ConfigYAML) > 0 {
		var yamlCfg configYAML
		if errYAML := yaml.Unmarshal(req.ConfigYAML, &yamlCfg); errYAML != nil {
			return fmt.Errorf("parse config yaml: %w", errYAML)
		}
		if yamlCfg.RewriteBranding != nil {
			cfg.RewriteBranding = *yamlCfg.RewriteBranding
		}
		if yamlCfg.InjectIdentity != nil {
			cfg.InjectIdentity = *yamlCfg.InjectIdentity
		}
		if yamlCfg.IdentityPrompt != nil {
			cfg.IdentityPrompt = *yamlCfg.IdentityPrompt
		}
		if yamlCfg.MoveSystemToUserTurn != nil {
			cfg.MoveSystemToUserTurn = *yamlCfg.MoveSystemToUserTurn
		}
		if yamlCfg.LogRewrites != nil {
			cfg.LogRewrites = *yamlCfg.LogRewrites
		}
	}
	currentConfig.Store(&cfg)
	return nil
}

func loadConfig() filter.Config {
	if cfg := currentConfig.Load(); cfg != nil {
		return *cfg
	}
	return filter.DefaultConfig()
}

func normalizeRequest(raw []byte) ([]byte, error) {
	if errEngine := ensureEngine(); errEngine != nil {
		return nil, errEngine
	}
	var req pluginapi.RequestTransformRequest
	if len(raw) > 0 {
		if errUnmarshal := json.Unmarshal(raw, &req); errUnmarshal != nil {
			return nil, fmt.Errorf("decode normalize request: %w", errUnmarshal)
		}
	}
	cfg := loadConfig()
	body, stats := engine.Normalize(req.Body, req.ToFormat, cfg)
	if cfg.LogRewrites && stats.Changed {
		logNormalize(req, stats)
	}
	return okEnvelope(pluginapi.PayloadResponse{Body: body})
}

func logNormalize(req pluginapi.RequestTransformRequest, stats filter.Stats) {
	payload := struct {
		Level   string         `json:"level"`
		Message string         `json:"message"`
		Fields  map[string]any `json:"fields"`
	}{
		Level:   "debug",
		Message: "antigravity prompt filter applied",
		Fields: map[string]any{
			"rules_hit":          stats.RulesHit,
			"identity_injected":  stats.IdentityInjected,
			"moved_to_user_turn": stats.MovedToUserTurn,
			"skipped":            stats.Skipped,
			"model":              req.Model,
			"to_format":          req.ToFormat,
		},
	}
	raw, errMarshal := json.Marshal(payload)
	if errMarshal != nil {
		return
	}
	callHost(pluginabi.MethodHostLog, raw)
}

func callHost(method string, request []byte) []byte {
	cMethod := C.CString(method)
	defer C.free(unsafe.Pointer(cMethod))
	var buffer C.cliproxy_buffer
	var requestPtr *C.uint8_t
	if len(request) > 0 {
		ptr := C.CBytes(request)
		defer C.free(ptr)
		requestPtr = (*C.uint8_t)(ptr)
	}
	code := C.call_host_api(cMethod, requestPtr, C.size_t(len(request)), &buffer)
	if code != 0 || buffer.ptr == nil {
		return nil
	}
	defer C.free_host_buffer(buffer.ptr, buffer.len)
	return C.GoBytes(buffer.ptr, C.int(buffer.len))
}

func pluginRegistration() registration {
	return registration{
		SchemaVersion: pluginabi.SchemaVersion,
		Metadata: pluginapi.Metadata{
			Name:             pluginName,
			Version:          pluginVersion,
			Author:           "local",
			GitHubRepository: pluginRepo,
			ConfigFields: []pluginapi.ConfigField{
				{
					Name:        "rewrite_branding",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     true,
					Description: "Apply the embedded 9router branding and fingerprint rewrite rules to Antigravity system prompts.",
				},
				{
					Name:        "inject_identity",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     true,
					Description: "Prepend the Antigravity ACP identity prompt when no system part already contains it.",
				},
				{
					Name:        "identity_prompt",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "",
					Description: "Override the injected identity prompt. Empty uses the embedded three-line default.",
				},
				{
					Name:        "move_system_to_user_turn",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Preemptively move non-identity system text into the first user turn. Changes system-prompt authority; use with care.",
				},
				{
					Name:        "log_rewrites",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Emit a debug host log with rewrite counts. Prompt text is never logged.",
				},
			},
		},
		Capabilities: registrationCapability{RequestNormalizer: true},
	}
}

func okEnvelope(result any) ([]byte, error) {
	rawResult, errMarshal := json.Marshal(result)
	if errMarshal != nil {
		return nil, errMarshal
	}
	return json.Marshal(pluginabi.Envelope{OK: true, Result: json.RawMessage(rawResult)})
}

func errorEnvelope(code, message string) []byte {
	raw, err := pluginabi.NewErrorEnvelope(code, message)
	if err != nil {
		fallback := fmt.Sprintf(`{"ok":false,"error":{"code":%q,"message":%q}}`, code, message)
		return []byte(fallback)
	}
	return raw
}

func writeResponse(response *C.cliproxy_buffer, raw []byte) {
	if response == nil || len(raw) == 0 {
		return
	}
	ptr := C.CBytes(raw)
	if ptr == nil {
		return
	}
	response.ptr = ptr
	response.len = C.size_t(len(raw))
}
