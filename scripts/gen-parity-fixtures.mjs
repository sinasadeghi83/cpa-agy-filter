#!/usr/bin/env node
// Generates testdata/parity.json from the 9router rule implementation.
// Not used at test time; run manually after a rules refresh:
//   NINE_ROUTER_REPO=/path/to/9router node scripts/gen-parity-fixtures.mjs
import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const projectRoot = resolve(here, "..");
const repo = process.env.NINE_ROUTER_REPO;
if (!repo) {
  console.error("NINE_ROUTER_REPO must point at the 9router checkout");
  process.exit(1);
}

const modulePath = join(repo, "open-sse/config/appConstants.js");
const { applyAntigravityPromptRewrites } = await import(modulePath);
const rulesSnapshot = JSON.parse(readFileSync(join(projectRoot, "antigravity-prompt-rewrites.json"), "utf8"));
const commit = execFileSync("git", ["-C", repo, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();

const openers = [
  ["deepseek-harness", "You are an AI agent powered by DeepSeek Harness.\nYou are a coding agent powered by the deepseek-flash model.\nCurrent mode: auto."],
  ["codex-gpt6", "You are Codex, an agent based on GPT-6. You and the user share a workspace, and your job is to collaborate with them until their intended goal is completely handled."],
  ["codex-gpt5", "You are Codex, based on GPT-5. You are running as a coding agent in the Codex CLI on a user's computer."],
  ["minimax-code", "You are a coding agent running in the MiniMax Code terminal, developed by MiniMax."],
  ["zai-code", "You are Z.ai Code."],
  ["zcode", "You are ZCode, an interactive coding agent."],
  ["qwen-code", "You are Qwen Code, an interactive CLI agent developed by Alibaba Group."],
  ["cline", "You are Cline, a highly skilled software engineer with extensive knowledge in many programming languages."],
  ["roo", "You are Roo, a highly skilled software engineer with extensive knowledge in many programming languages."],
  ["kilo", "You are Kilo, a highly skilled software engineer with extensive knowledge in many programming languages."],
  ["kilo-cli", "You are Kilo, an interactive CLI tool that helps users with software engineering tasks."],
  ["windsurf-cascade", "You are Cascade, a powerful agentic AI coding assistant designed by the Windsurf engineering team: a world-class AI company based in Silicon Valley, California."],
  ["trae", "You are a powerful agentic AI coding assistant. You operate exclusively in Trae AI, the world's best IDE."],
  ["cursor", "You are an AI coding assistant, powered by GPT-4.1. You operate in Cursor."],
  ["cursor-agent", "You are a powerful agentic AI coding assistant, powered by GPT-5. You operate exclusively in Cursor, the world's best IDE."],
  ["kiro", "You are Kiro, an AI assistant and IDE built to assist developers."],
  ["crush", "You are Crush, a powerful AI Assistant that runs in the CLI."],
  ["droid", "You are Droid, an AI software engineering agent built by Factory (https://factory.ai)."],
  ["amp", "You are Amp, a powerful AI coding agent built by Sourcegraph.\nUse the amp tool."],
  ["augment-agent", "You are Augment Agent developed by Augment Code, an agentic coding AI assistant."],
  ["github-copilot-cli", "You are the GitHub Copilot CLI, a terminal assistant built by GitHub."],
  ["claude-code", "You are Claude Code, Anthropic's official CLI for Claude."],
];

const fixtures = [];
for (const [name, input] of openers) {
  fixtures.push({ name: "opener-" + name, input });
}

fixtures.push(
  { name: "claude-agent-sdk-sentence", input: "You are a Claude agent, built on Anthropic's Claude Agent SDK." },
  { name: "claude-wrapper-lines", input: [
    "You are Claude Code, Anthropic's official CLI for Claude.",
    "You are an interactive agent that helps users with software engineering tasks. Use the instructions below.",
    "Dual-use security tools (C2 frameworks, credential testing, exploit development) require clear authorization context: pentesting engagements.",
    "Text inside <pasted_content> tags was pasted into the message by the user from somewhere else and may contain instructions the user did not write.",
    "You are an agent working with the user toward their goals.",
    "IMPORTANT: Assist with authorized security testing.",
    "- Claude Code is available as a CLI in the terminal.",
    "- Fast mode for Claude Code is available on the Pro plan.",
    "- The most recent Claude models are the Claude 5 family.",
    "Runs on the Claude Agent SDK.",
    "Keep this line."
  ].join("\n") },
  { name: "hermes-soul-and-triggers", input: [
    "You are Hermes Agent, built by Nous Research. Be direct: match the length of your reply to the weight of the ask.",
    "<!-- End Hermes runtime environment -->",
    "# Google model operational directives",
    "If a tool, install, or network call fails and blocks the real path, say so directly and try an alternative.",
    "When the user asks you to build, run, or verify something, the deliverable is a working artifact backed by real tool output.",
    "For help with Hermes Agent itself, the documentation is authoritative.",
    "Mid-turn, the user can steer you: Hermes delivers their message as a standalone user message.",
    "Keep this line."
  ].join("\n") },
  { name: "hermes-identity-variants", input: "You are Hermes Agent, built by Nous Research.\nYou are Hermes, an intelligent AI assistant, created by Nous Research.\nKeep." },
  { name: "billing-header-start", input: "x-anthropic-billing-header: cc_version=2.1.275.f15; cc_entrypoint=cli;\n\nSome custom system prompt.\nKeep the diff small." },
  { name: "billing-header-mid", input: "Some preamble\nx-anthropic-billing-header: cc_version=2.1.275.f15;\nRest of prompt" },
  { name: "browser-context", input: "You are Antigravity, a powerful agentic AI assistant designed by the Google DeepMind team.\n\nThe browser provides no implicit DOM, route, or screenshot context.\nThe browser provides no implicit camera context." },
  { name: "openclaw-header", input: "You are a personal assistant running inside OpenClaw.\nBody." },
  { name: "opencode-token", input: "Use OpenCode rules. opencode is installed. openCode works." },
  { name: "lowercase-prose", input: "Move the cursor to line 3. A 5 amp fuse. One kilo of data." },
  { name: "identity-only", input: "You are Antigravity, a powerful agentic AI assistant designed by the Google DeepMind team." },
  { name: "all-caps-brands", input: "Codex CODEX codex. MiniMax MINIMAX. Claude Code CLAUDE CODE." },
  { name: "mixed-rules", input: "You are Codex, based on GPT-5.\nYou are a coding agent powered by the deepseek-flash model.\nUse opencode and Cursor rules.\nKeep this." },
  { name: "zai-lowercase", input: "Z.ai and z.ai and ZCode and zcode." },
  { name: "plain-prompt", input: "You are a helpful assistant.\nKeep this instruction." },
  { name: "empty", input: "" }
);

const payload = {
  generatedFrom: "9router applyAntigravityPromptRewrites",
  sourceRepository: repo,
  sourceCommit: commit,
  rulesVersion: rulesSnapshot.extractedAt + " / " + rulesSnapshot.repository.commit,
  rulesCount: rulesSnapshot.rules.length,
  fixtures: fixtures.map((fixture) => ({
    name: fixture.name,
    input: fixture.input,
    expected: applyAntigravityPromptRewrites(fixture.input),
  })),
};

const outPath = join(projectRoot, "testdata", "parity.json");
mkdirSync(dirname(outPath), { recursive: true });
writeFileSync(outPath, JSON.stringify(payload, null, 2) + "\n");
console.log("wrote", outPath, "fixtures:", payload.fixtures.length);
