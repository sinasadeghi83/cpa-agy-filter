# Antigravity Prompt Filter

A CLIProxyAPI v8 dynamic plugin that applies 9router's Antigravity system-prompt normalization to requests routed to the Antigravity provider.

It rewrites competing-client branding and known fingerprint lines inside request.systemInstruction, injects the Antigravity ACP identity prompt when it is missing, and can optionally move non-identity system text into the first user turn.

## What It Does

- Applies the 56-rule snapshot from 9router 0.5.132 (commit dba6f878) to every systemInstruction text part.
- Removes parts that become empty.
- Prepends the three-line Antigravity identity prompt unless a part already contains You are Antigravity.
- Skips continuation requests, prompt-cache keepalives, web-search requests, non-Antigravity formats, malformed bodies, and non-envelope payloads.
- Returns the input bytes unchanged whenever it does nothing.
- Supports an opt-in move mode that preemptively places non-identity system text in the first user turn.

The rule snapshot and an analysis of the source logic are in:

- antigravity-prompt-rewrites.json
- docs/antigravity-prompt-filter-extraction.md

## Why a Request Normalizer

CLIProxyAPI request normalizers run after native translation and own the final provider payload. At ToFormat antigravity the plugin therefore sees the final Cloud Code envelope with request.systemInstruction already assembled. This avoids re-implementing the rules for OpenAI, Claude, Gemini, Responses, and Interactions source formats, and it runs after the existing antigravity-coding-filter, which operates on the pre-translation body.

The plugin does not modify CLIProxyAPI source. It is loaded as a c-shared dynamic library.

## Configuration

~~~yaml
plugins:
  enabled: true
  dir: "plugins"
  configs:
    antigravity-prompt-filter:
      enabled: true
      priority: 10
      rewrite_branding: true
      inject_identity: true
      identity_prompt: ""
      move_system_to_user_turn: false
      log_rewrites: false
~~~

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| rewrite_branding | boolean | true | Apply the embedded rule table. |
| inject_identity | boolean | true | Prepend the identity prompt when no part contains You are Antigravity. |
| identity_prompt | string | empty | Override the injected prompt. Empty uses the embedded three-line default. |
| move_system_to_user_turn | boolean | false | Move non-identity system text to the first user turn before sending. |
| log_rewrites | boolean | false | Emit a debug host.log line with counts when a request changes. |

The host-level priority only orders plugins; the config defaults above are applied when a key is omitted.

## Build

Requirements: Go 1.26 or newer, CGO enabled, and a checkout of CLIProxyAPI v8 next to this project.

The module uses local replaces:

- github.com/router-for-me/CLIProxyAPI/v8 => ../github/CLIProxyAPI
- github.com/MoeForge/moego => github.com/router-for-me/moego v0.1.3

Build for the host platform:

~~~sh
make build
~~~

The artifact is dist/antigravity-prompt-filter-v0.1.0.so on Linux. The plugin ID is derived from the basename: antigravity-prompt-filter.

Install into a local deployment:

~~~sh
make install CPA_HOME=$HOME/cliproxyapi
~~~

This copies the library to $CPA_HOME/plugins/GOOS/GOARCH/. Add the config block above and restart the proxy, or trigger its configuration reload, to activate it.

For a published build, remove the local replaces and require a released v8 version instead.

## Verify

Unit and parity tests:

~~~sh
make test
~~~

The parity fixtures are generated from the 9router implementation and committed. Running the generator requires a 9router checkout:

~~~sh
NINE_ROUTER_REPO=/path/to/9router make fixtures
~~~

Check the ABI export:

~~~sh
make verify
~~~

Load check with a temporary CLIProxyAPI instance:

1. Create a minimal config that enables plugins and points dir at this project's dist directory.
2. Start the deployed CLIProxyAPI binary with that config on a spare port and --local-model.
3. Confirm the log contains pluginhost: plugin loaded and pluginhost: plugin registered with plugin_id=antigravity-prompt-filter.

The plugin was checked against CLIProxyAPI 8.1.17, which accepts schema version 12.

## Coexistence

The existing antigravity-coding-filter plugin can stay enabled. It runs as an after-auth interceptor on the source payload; this plugin runs later on the translated Antigravity payload. The identity check prevents duplicate introductions when the coding filter already rewrote a brand name.

Keep the coding filter in rewrite mode if both are enabled. Block mode rejects the request before this plugin runs.

## Limitations

- No true refusal retry. CLIProxyAPI plugin hooks cannot observe an upstream failure and resend a modified request. If Antigravity still rejects a new fingerprint, this plugin cannot reproduce 9router's move-and-retry round trip. Enable move_system_to_user_turn to preempt known risks.
- Move mode changes system-prompt authority for every moved prompt, changes the prompt-cache prefix, and may interact badly with long Claude tool-result histories. It is off by default.
- Identity injection changes the prompt for every Antigravity request by design. Disable it or override identity_prompt when that behavior is not wanted.
- Rules are a dated snapshot. New upstream fingerprints need a new extraction, regenerated fixtures, and a plugin release.
- CLIProxyAPI's own user payload rules run after the plugin and may overwrite its output by design.
- Dynamic plugins are trusted in-process code. Install only binaries you trust.

## Updating the Rules

1. Re-extract the rule table from 9router into antigravity-prompt-rewrites.json.
2. Run NINE_ROUTER_REPO=/path/to/9router make fixtures.
3. Run make test to confirm parity.
4. Bump pluginVersion in main.go, rebuild, and reinstall.
