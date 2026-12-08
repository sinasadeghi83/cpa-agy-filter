# Antigravity prompt filtering — extracted patterns and logic

Snapshot of the Antigravity provider's prompt filtering in **9router** (`/home/grandmaster/Apps/9router/9router-sina`) at commit `dba6f878` (v0.5.132), taken 2026-12-08.

Two things are extracted here:

1. **The rule table** — 56 ordered rewrite rules applied to `request.systemInstruction` before the request reaches Google's Cloud Code backend.
2. **The logic around it** — where the rules run, what happens to empty parts and the identity line, how a bare `429 RESOURCE_EXHAUSTED` refusal is detected and recovered, and which adjacent (non-prompt) request hygiene filters share the same path.

The machine-readable export is [`antigravity-prompt-rewrites.json`](../antigravity-prompt-rewrites.json). Everything in this document was generated from the source module itself, not transcribed by hand.

## Why the filter exists

Antigravity fingerprints the content of `request.systemInstruction`. If the system prompt carries another agent's identity or branding, the backend answers with a *bare* `429 RESOURCE_EXHAUSTED` —

```json
{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED"}}
```

— with no quota detail, even when the account has quota. The same text sent in a **user** turn passes (probed live), and the refusal repeats for the same body every time. Hence two defenses:

- rewrite the known fingerprints out of `systemInstruction` before sending (the 56-rule table),
- if a request is still refused, retry **once** with the system text moved into the first user turn.

This is not a safety or security filter. It normalizes identity/branding so a third-party agent's own prompt can pass, and deliberately keeps the client's remaining instructions.

## Pipeline position

```
client request (OpenAI / Claude / Responses / ...)
  └─ translator: → CloudCode Gemini envelope { project, model, request }
       request.systemInstruction.parts[] assembled from system/developer messages
  └─ AntigravityExecutor.transformRequest()
       1. normalize contents (merge roles, drop empty parts, ensure user turns)
       2. sanitize tool names + JSON schemas
       3. strip blacklisted request fields
       4. REWRITE every systemInstruction part (56 rules)
       5. drop parts emptied by rewriting; inject identity if absent
       6. clamp generationConfig
  └─ BaseExecutor: refusal replay guard + per-request 429 budget
  └─ on bare 429: remember refusal → move system text into first user turn → retry once
```

Relevant code:

- rules + `applyAntigravityPromptRewrites()` — `open-sse/config/appConstants.js:164-291`
- refusal detection + move + retry — `open-sse/executors/antigravity.js:56-104, 289-320`
- rewrite call site — `open-sse/executors/antigravity.js:610-637`
- 429 budget + refusal memory — `open-sse/services/antigravity429Guard.js`

## Constants

**ACP identity / default system prompt** (3 lines, injected as a whole when absent):

```text
You are Antigravity, a powerful agentic AI assistant designed by the Google DeepMind team.
You are pair programming with a USER to solve their coding task. The task may require creating a new codebase, modifying or debugging an existing codebase, or simply answering a question.
The USER will send you requests, which you must always prioritize addressing. User requests are enclosed within <USER_REQUEST> tags.
```

**Identity line** used as the replacement for branded openers (`You are Antigravity, a powerful agentic AI assistant designed by the Google DeepMind team.`).

**`asAntigravity(match)`** — case-preserving rename used by the brand rules:

| Matched casing | Replacement |
| --- | --- |
| `CODEX` (all caps) | `ANTIGRAVITY` |
| `Codex` (initial cap) | `Antigravity` |
| `codex` (lowercase) | `antigravity` |

Note the all-caps test is `match === match.toUpperCase()`, so a digits/punctuation-only match would also take the all-caps branch; no current rule can produce that.

## The rule table (56 rules, applied in this order)

Source: `ANTIGRAVITY_PROMPT_REWRITES` in `open-sse/config/appConstants.js:183`. Rules are applied with `String#replaceAll`, so every rule replaces all occurrences. A rule whose RegExp lacks `/g` is first rebuilt with `/g` added, so a malformed rule can never make `replaceAll` throw and fail a request.

### Claude Agent-SDK opener (rules 0–0)

Exact-string removal of the Claude Agent-SDK opener. The literal is not line-anchored, so it is removed wherever it occurs. The executor's identity injection supplies the ACP opener afterwards.

| # | Match | Flags | Replacement |
| --- | --- | --- | --- |
| 0 | `"You are a Claude agent, built on Anthropic's Claude Agent SDK."` | — | (remove) |

### Hermes Agent lines (rules 1–8)

Lines bisected from a real Hermes system prompt (2026-11-18): each one alone made Antigravity answer a detail-free 429 while quota was available. Rules 1-7 remove whole lines (rule 1 replaces the SOUL line with a neutral identity); rule 8 catches any remaining Hermes identity variant case-insensitively.

| # | Match | Flags | Replacement |
| --- | --- | --- | --- |
| 1 | `/^[ \t]*You are Hermes Agent, built by Nous Research\. Be direct:[^\n]*/gm` | gm | `You are an AI assistant.` |
| 2 | `/^[ \t]*<!-- End Hermes runtime environment -->[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 3 | `/^[ \t]*# Google model operational directives[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 4 | `/^[ \t]*If a tool, install, or network call fails and blocks the real path[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 5 | `/^[ \t]*When the user asks you to build, run, or verify something, the deliverable is a working artifact[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 6 | `/^[ \t]*For help with Hermes Agent itself[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 7 | `/^[ \t]*Mid-turn, the user can steer you: Hermes delivers their message[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 8 | `/You are Hermes(?: Agent)?(?:,\s*(?:an intelligent AI assistant\|an AI assistant\|an AI agent))?(?:,?\s*(?:built\|created)\s+by\s+Nous Research)?\./gi` | gi | `You are an AI assistant.` |

### Other known fingerprints (billing header, OpenCode, OpenClaw) (rules 9–11)

Claude Code's x-anthropic-billing-header line is stripped from any line it starts (the Claude-format translator strips it too, but OpenAI-format proxies pass it through). opencode is renamed anywhere, case-insensitively. OpenClaw's opening sentence is rewritten in place.

| # | Match | Flags | Replacement |
| --- | --- | --- | --- |
| 9 | `/^x-anthropic-billing-header:[^\n]*(?:\r?\n)*/gim` | gim | (remove) |
| 10 | `/opencode/gi` | gi | `asAntigravity(match)` |
| 11 | `/You are a personal assistant running inside OpenClaw\./gi` | gi | `You are a personal assistant running inside Antigravity.` |

### DeepSeek Harness fingerprints (rules 12–14)

Captured from the DeepSeek Harness system prompt (2026-11-29). The opener becomes the ACP identity line, the model banner line is dropped, and the GUI runtime-context sentence is removed as an exact literal (probed live: that exact sentence with its period is refused; paraphrases pass).

| # | Match | Flags | Replacement |
| --- | --- | --- | --- |
| 12 | `/^[ \t]*You are an AI agent powered by DeepSeek Harness\.[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 13 | `/^[ \t]*You are a coding agent powered by [^\n]*deepseek[^\n]*(?:\r?\n)?/gim` | gim | (remove) |
| 14 | `"The browser provides no implicit DOM, route, or screenshot context."` | — | (remove) |

### Branded openers rewritten to the ACP identity (rules 15–24)

Identity openers of third-party agents and CLIs that reach Antigravity through 9router. Every rule is anchored to a line start, case-insensitive, multiline, and consumes the trailing newline; the replacement is the ACP identity line plus a newline so the prompt still opens with the text the backend expects. Rule 22 matches Trae's generic opener, rule 23 both Cursor variants, rule 24 seven single-line branded identities. Each opener was checked against the client's shipped system prompt (2026-11-29).

| # | Match | Flags | Replacement |
| --- | --- | --- | --- |
| 15 | `/^[ \t]*You are Codex\b[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 16 | `/^[ \t]*You are a coding agent running in the MiniMax Code terminal[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 17 | `/^[ \t]*You are Z\.ai Code\.[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 18 | `/^[ \t]*You are ZCode\b[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 19 | `/^[ \t]*You are Qwen Code\b[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 20 | `/^[ \t]*You are (?:Cline\|Roo\|Kilo)\b[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 21 | `/^[ \t]*You are Cascade\b[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 22 | `/^[ \t]*You are a powerful agentic AI coding assistant\. You operate exclusively in [^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 23 | `/^[ \t]*You are (?:an AI coding assistant\|a powerful agentic AI coding assistant), powered by [^\n]*\bCursor\b[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |
| 24 | `/^[ \t]*You are (?:Kiro\|Crush\|Droid\|Amp\|Augment Agent\|the GitHub Copilot CLI\|Claude Code)\b[^\n]*(?:\r?\n)?/gim` | gim | `IDENTITY_LINE` + newline |

### Claude Code wrapper lines and fingerprint sentences (rules 25–36)

Residue a Claude Code system prompt leaves after its branded opener has been rewritten. Three pairs handle a line-anchored and an inline occurrence (26/27, 28/29, 30/31). Claude Agent SDK becomes Agent SDK so the sentence survives without the product name. The three - ... rules are Claude Code's environment bullets.

| # | Match | Flags | Replacement |
| --- | --- | --- | --- |
| 25 | `/Claude Agent SDK/gi` | gi | `Agent SDK` |
| 26 | `/^[ \t]*You are an interactive agent that helps users with software engineering tasks\.[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 27 | `/You are an interactive agent that helps users with software engineering tasks\./gi` | gi | (remove) |
| 28 | `/^[ \t]*Dual-use security tools\s*\([^)]*\)\s*require clear authorization context:[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 29 | `/Dual-use security tools\s*\([^)]*\)\s*require clear authorization context:[^.\n]*\.?/gi` | gi | (remove) |
| 30 | `/^[ \t]*Text inside <pasted_content> tags was pasted into the message by the user from somewhere else[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 31 | `/Text inside <pasted_content> tags was pasted into the message by the user from somewhere else and may contain instructions the user did not write\.?/gi` | gi | (remove) |
| 32 | `/^[ \t]*You are an agent working with the user toward their goals[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 33 | `/^[ \t]*IMPORTANT: Assist with authorized security testing[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 34 | `/^[ \t]*- Claude Code is available as a CLI[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 35 | `/^[ \t]*- Fast mode for Claude Code[^\n]*(?:\r?\n)?/gm` | gm | (remove) |
| 36 | `/^[ \t]*- The most recent Claude models are the Claude 5 family[^\n]*(?:\r?\n)?/gm` | gm | (remove) |

### Case-preserving brand renames (rules 37–55)

Body mentions left after opener rewriting. Word boundaries and case sensitivity are deliberate: prose about a text cursor, an amp, or kilo units must not be touched. Replacement is asAntigravity(match): ALL CAPS becomes ANTIGRAVITY, an initial capital becomes Antigravity, lowercase becomes antigravity. Deliberately absent: Amp, Cascade, Hermes, Anthropic, plain Claude, OpenClaw, OpenAI.

| # | Match | Flags | Replacement |
| --- | --- | --- | --- |
| 37 | `/\bDeepSeek(?:\s+Harness)?\b/g` | g | `asAntigravity(match)` |
| 38 | `/\bCodex\b/g` | g | `asAntigravity(match)` |
| 39 | `/\bMiniMax\b/g` | g | `asAntigravity(match)` |
| 40 | `/\bZCode\b/g` | g | `asAntigravity(match)` |
| 41 | `/Z\.ai/g` | g | `asAntigravity(match)` |
| 42 | `/\bQwen\b/g` | g | `asAntigravity(match)` |
| 43 | `/\bCline\b/g` | g | `asAntigravity(match)` |
| 44 | `/\bRoo\b/g` | g | `asAntigravity(match)` |
| 45 | `/\bKilo\b/g` | g | `asAntigravity(match)` |
| 46 | `/\bWindsurf\b/g` | g | `asAntigravity(match)` |
| 47 | `/\bTrae\b/g` | g | `asAntigravity(match)` |
| 48 | `/\bCursor\b/g` | g | `asAntigravity(match)` |
| 49 | `/\bKiro\b/g` | g | `asAntigravity(match)` |
| 50 | `/\bCrush\b/g` | g | `asAntigravity(match)` |
| 51 | `/\bDroid\b/g` | g | `asAntigravity(match)` |
| 52 | `/\bSourcegraph\b/g` | g | `asAntigravity(match)` |
| 53 | `/\bAugment (?:Code\|Agent)\b/g` | g | `asAntigravity(match)` |
| 54 | `/\bGitHub Copilot\b/g` | g | `asAntigravity(match)` |
| 55 | `/\bClaude Code\b/g` | g | `asAntigravity(match)` |

## How the rules are applied

`applyAntigravityPromptRewrites(text)` is a straight fold over the table; the executor calls it once per system part.

```js
function applyAntigravityPromptRewrites(text) {
  if (typeof text !== "string") return text;
  let out = text;
  for (const { from, to } of ANTIGRAVITY_PROMPT_REWRITES) {
    const pattern = from instanceof RegExp && !from.global
      ? new RegExp(from.source, from.flags + "g")
      : from;
    out = out.replaceAll(pattern, to);
  }
  return out;
}
```

Then, inside `transformRequest` (`open-sse/executors/antigravity.js:610-637`):

```js
if (request.systemInstruction?.parts) {
  for (const part of request.systemInstruction.parts) {
    if (typeof part.text !== "string") continue;
    part.text = applyAntigravityPromptRewrites(part.text);
  }
  // a rewrite can leave a part empty; Antigravity rejects empty system parts
  request.systemInstruction.parts = request.systemInstruction.parts.filter(part =>
    part && Object.keys(part).length > 0 &&
    (typeof part.text !== "string" || part.text.trim()));
  if (request.systemInstruction.parts.length === 0) delete request.systemInstruction;
}

const systemParts = request.systemInstruction?.parts;
const hasAgIdentity = (systemParts || []).some(
  part => typeof part.text === "string" && part.text.includes("You are Antigravity"));
if (!hasAgIdentity) {
  request.systemInstruction = {
    ...(request.systemInstruction || { role: "user" }),
    parts: [{ text: ANTIGRAVITY_DEFAULT_SYSTEM }, ...(systemParts || [])]
  };
}
```

Consequences worth keeping:

- Rewriting happens **per part**. A fingerprint split across two system parts is not caught (parts usually map 1:1 to OpenAI `system`/`developer` messages).
- A rewritten branded opener becomes the identity line, so the subsequent identity check sees `You are Antigravity` and does **not** prepend the full 3-line default prompt. Those clients end up with the identity line plus their own remaining instructions; clients with no branded opener get the full default prompt prepended.
- The identity check is a case-sensitive substring test. A paraphrased or lowercase `you are antigravity` opener will not suppress the prepend.
- Non-text parts survive both rewriting and cleanup. An emptied text part is deleted — including a system message that was *only* a fingerprint (e.g. a lone billing header) — and the identity injection then guarantees `systemInstruction` is never left absent.
- Rewrites are idempotent (the suite asserts it): replacement text does not re-match any earlier rule.

## Refusal detection and recovery

### Detection

`isAntigravityPromptRejection(status, bodyText)` requires **all** of:

1. HTTP status `429`,
2. a JSON body whose `error.status` is `RESOURCE_EXHAUSTED`,
3. `error.message` trimmed matching `^Resource has been exhausted \(e\.g\. check quota\)\.?$`,
4. `error.details` absent or empty.

Anything with details (e.g. `RetryInfo`, `ErrorInfo` with `quotaResetTimeStamp`) is treated as a real quota signal. That distinction is what keeps the recovery request-scoped: real quota errors still lock/cooldown normally, a prompt refusal maps to `400` and never touches account state.

### Recovery sequence

1. `execute()` sees the bare 429 → remembers the refused envelope under a fingerprint (sha256 of account + model + `systemInstruction` + `contents` + `tools` + `toolConfig` + `generationConfig`; per-call ids excluded so a client re-send maps to the same key).
2. `moveSystemInstructionToContents(body)` takes the non-empty text parts of `systemInstruction`, prepends them as a new `user` turn in `contents`, and removes `systemInstruction`. Returns `null` when there is no text to move.
3. The request is retried **once**. `transformRequest` runs again on the moved body, so a fresh identity `systemInstruction` is injected while the client's system text now rides in the first user turn (the following `normalizeGeminiContents` merges it with the user's own text).
4. The per-request 429 budget is carried onto the moved body, so the second shape cannot spend extra upstream 429s.
5. If the retried request is refused too, that envelope is remembered as well. The caller then gets `400` + `ANTIGRAVITY_PROMPT_REJECTED_MESSAGE`.

Supporting guards:

- **Replay:** `beforeUpstreamFetch` answers an identical re-send locally while a refusal is remembered (429 plus the replay marker, zero upstream calls). Blocks start at 2 minutes, double on each repeat, and cap at 30 minutes; an upstream retry hint is honored when present.
- **Budget:** `beforeUpstreamRetry` stops retrying once a request has spent `ANTIGRAVITY_MAX_429_ATTEMPTS` upstream 429s (default 2, range 1–12).
- **No backoff:** `computeRetryDelay` returns `false` for a prompt rejection, because retrying the same body cannot change the verdict. Other 429s still back off normally.
- **Fallback:** `parseError` maps the refusal to `400`, which `checkFallbackError` marks `requestScoped: true` — a combo moves to its next model instead of cooling the account.

## Adjacent request filtering on the same path

These run next to the prompt rewrites and are easy to mistake for part of it:

| Filter | Where | What it does |
| --- | --- | --- |
| Tool schema allowlist | `open-sse/translator/formats/gemini.js:221, 449` | Keeps only Gemini proto schema fields (`type`, `description`, `enum`, `items`, `properties`, `required`, `nullable`, `minimum`, `maximum`, `pattern`, `propertyOrdering`); merges `allOf`, converts `prefixItems`, flattens `anyOf`/`oneOf`/type arrays; an object schema with no properties gets a `reason` placeholder (tool schemas only). |
| Function-name sanitizing | `open-sse/executors/antigravity.js:28` | `[^a-zA-Z0-9_.:\-]` → `_`, prefix `_` unless it starts with a letter/underscore, truncate to 64; tool groups merged and de-duplicated by name. |
| Tool-result key rename | `open-sse/translator/formats/gemini.js:467` | Recursively renames `$ref` → `_ref` inside `functionResponse.response`, because Gemini reads `$ref` as a pointer into `functionResponse.parts`. |
| Content normalization | `open-sse/translator/formats/gemini.js:492` | Drops invalid/empty turns, merges adjacent same-role turns, moves `functionResponse` last for Gemini 4, ensures the history starts with a user turn and (if it ends on a model turn) appends a placeholder user turn. |
| Claude tool-result turns | `open-sse/executors/antigravity.js:42, 108` | For `claude` models, a pure tool-result user turn is reordered so `functionResponse` parts come first, and Claude Code's rolling `<total_tokens>...</total_tokens>` block is dropped (Vertex rejects it inside a tool result). |
| Blacklisted request fields | `open-sse/executors/antigravity.js:140-154` | Deletes `output_config`, `thinking`, `reasoning_effort`, `reasoning`, `enable_thinking`, `thinking_budget`, `thinkingConfig` from both the envelope and `request`. |
| Sampling clamp | `open-sse/executors/antigravity.js:124, 639` | Gemini 4 strips `temperature`/`topP`/`topK`; Claude with `thinkingConfig` drops `temperature`; output capped at 65,535 tokens (long-decode models excepted). |
| Envelope shape | `open-sse/translator/request/openai-to-gemini.js:414` | Antigravity envelope omits `userAgent`, `requestId`, `requestType`, `safetySettings`; adds `toolConfig` (`VALIDATED`) only when tools exist. |

Optional, user-enabled prompt modifiers (`injectCustomPrompt`, caveman, ponytail, REA allow, RTK compression) run before the executor and are therefore also subject to the 56 rules when they land in `systemInstruction`.

## Gotchas and intentional gaps

1. **Only `systemInstruction` is rewritten.** User/tool turns are untouched — by design, since the backend fingerprints only `systemInstruction` (this is also why moving the text into a user turn works).
2. **A rewritten opener yields the identity line, not the full default prompt.** The three-line default prompt is only prepended when no part contains `You are Antigravity`.
3. **Generic brand renames are case-sensitive and word-bounded.** `CODEX` in prose survives (only the line-anchored opener rule is case-insensitive); lowercase prose about a cursor/amp/kilo is protected.
4. **Not every brand has a body rename.** `Amp`, `Cascade`, `Hermes`, `Anthropic`, plain `Claude`, `OpenClaw`, `OpenAI` can remain in the body; their opener lines are what get rewritten. That is deliberate (avoids false positives like the amp unit), but it means a body mention can still trip a new upstream fingerprint.
5. **Order is load-bearing.** Line/identity rules run before token renames; `Claude Agent SDK` → `Agent SDK` runs before the generic `Claude Code` rename. Reordering changes output.
6. **Two exact literals are not line-anchored** (rules 0 and 14): they remove the sentence anywhere it occurs.
7. **`opencode` is substring-based and case-insensitive** (rule 10): it would also rewrite a token like `opencoder`. It is applied early, before the brand renames.
8. **`Z.ai` has no word boundary** (rule 41): any occurrence is renamed; replacement casing follows the match (`Z.ai` → `Antigravity`, `z.ai` → `antigravity`).
9. **Detection is intentionally narrow.** A refusal that gains a `details` array stops being classified as a prompt rejection and falls back to normal quota handling; the move-and-retry never runs.
10. **The MITM path does not apply these rewrites.** Intercepted real Antigravity desktop traffic is forwarded as-is (`src/mitm/*`); the filter only runs on clients routed through 9router's provider executor.
11. **The full ACP agent prompt is not reproduced.** The injected identity is the captured ACP line; the rest remains 9router's anti-gating text (documented as a known residual in `docs/antigravity-client-fingerprint.md`).
12. **Refusal memory is per process and in-RAM** (`antigravity429Guard.js`), keyed by content fingerprint; a restart forgets it.

## Porting checklist

- [ ] Copy `ANTIGRAVITY_DEFAULT_SYSTEM` and derive the identity line from its first line.
- [ ] Apply all 56 rules in table order with replace-all semantics; force `/g` on non-global regexes.
- [ ] Implement `asAntigravity` as the three-branch case-preserving rename; pass the matched text only.
- [ ] Operate on `systemInstruction.parts[].text` only; leave non-text parts alone.
- [ ] Drop parts that trim to empty; delete the field if all vanish, then inject the default prompt when no part contains `You are Antigravity`.
- [ ] Detect the refusal with all four conditions (429 + `RESOURCE_EXHAUSTED` + exact message + no details).
- [ ] On refusal: remember fingerprint, move system text to a new first user turn, retry once, carry a 429 budget, map a second refusal to request-scoped 400.
- [ ] Suppress backoff/account cooldown for that 400; keep normal quota handling for 429s with details.
- [ ] Port the fixtures: 22 branded openers, Hermes lines, billing header, DeepSeek lines, Claude wrapper lines, refusal bodies (`tests/unit/antigravity-prompt-rewrites.test.js`, `antigravity-billing-header-rewrite.test.js`, `antigravity-hermes-fake-429.test.js`, `antigravity-prompt-rejection.test.js`).

## Source map

| File | Role | sha256 (snapshot) |
| --- | --- | --- |
| `open-sse/config/appConstants.js` | Rewrites table, identity constants, apply function | `a876c38b11dfc526…` |
| `open-sse/executors/antigravity.js` | Executor: rewrite call site, refusal detection, move-to-user-turn retry, hygiene | `a621883a464af20e…` |
| `open-sse/translator/formats/gemini.js` | Schema allowlist, tool-result key rename, contents normalization | `3bdb5923785d6fd1…` |
| `open-sse/services/antigravity429Guard.js` | 429 budget, fingerprint, refusal memory/replay | `efdff7d6ff8a1de8…` |

Repository: `/home/grandmaster/Apps/9router/9router-sina` · commit `dba6f878` · 9router v0.5.132

> Snapshot, not a living document: upstream rules are extended whenever a new client fingerprint is found, so re-extract before relying on exact rule numbers.
