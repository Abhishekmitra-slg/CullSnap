// A hook of Claude Code and Codex, run before an agent changes a file or starts
// a command. It reminds the agent of house rules that are easy to forget. It is
// no protection against a program that wants to get around it.
//
// It only reads what it is given and .agents/generated-files.json. It writes
// nothing, starts nothing and uses no network. Whatever goes wrong in here lets
// the call through: CI checks the same rules again.
import { readFileSync } from 'node:fs';
import { dirname, relative, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..');
// Codex can't ask the person from a hook: there, what needs a yes is refused.
const canAsk = process.argv.includes('--can-ask');

const AI_COAUTHOR = /co-authored-by:[^\n]*(claude|anthropic|openai|codex|chatgpt|gemini|copilot|cursor)/i;
const COMMIT = /\bgit\b[^;&|\n]*\scommit\b/;
const STANDALONE_GOFUMPT = /(^|[;&|(\n]\s*)(\S*\/)?gofumpt(\s|$)/;
const PUBLISHES = /\bgit\b[^;&|\n]*\spush\b[^;&|\n]*\s(--tags|--follow-tags|--mirror|(\S*:)?(refs\/tags\/)?v\d+\.\d+\.\d+\S*)|\bgh\s+release\s+(create|upload|edit|delete)\b/;

function changedFiles(tool, input, cwd) {
    if (tool === 'apply_patch') {
        const files = String(input.command ?? '').matchAll(/^\*\*\* (?:(?:Add|Update|Delete) File|Move to): (.+)$/gm);
        return [...files].map(match => resolve(cwd, match[1].trim()));
    }
    const path = input.file_path ?? input.notebook_path;
    return typeof path === 'string' ? [resolve(cwd, path)] : [];
}

function aboutFile(file) {
    const path = relative(root, file).split(sep).join('/');
    const generated = JSON.parse(readFileSync(resolve(root, '.agents', 'generated-files.json'), 'utf8'));
    const entry = generated.find(each => (each.path.endsWith('/') ? path.startsWith(each.path) : path === each.path));
    return entry && { decision: 'deny', reason: `${path} is generated, so a change by hand is lost. It is made by: ${entry.by}` };
}

function aboutCommand(command) {
    if (COMMIT.test(command) && AI_COAUTHOR.test(command)) {
        return { decision: 'deny', reason: 'Commits of this repository carry no Co-Authored-By line for an AI. Leave it out.' };
    }
    if (STANDALONE_GOFUMPT.test(command)) {
        return { decision: 'deny', reason: 'Format with "golangci-lint fmt ./internal/...": another gofumpt version fails CI.' };
    }
    if (PUBLISHES.test(command)) {
        return { decision: canAsk ? 'ask' : 'deny', reason: 'This publishes a release to everyone who uses CullSnap. Only the maintainer decides that.' };
    }
    return undefined;
}

function judge({ tool_name: tool, tool_input: input = {}, cwd = root }) {
    if (tool === 'Bash') return aboutCommand(String(input.command ?? ''));
    return changedFiles(tool, input, cwd).map(aboutFile).find(Boolean);
}

try {
    const verdict = judge(JSON.parse(readFileSync(0, 'utf8')));
    if (verdict) {
        console.log(JSON.stringify({
            hookSpecificOutput: {
                hookEventName: 'PreToolUse',
                permissionDecision: verdict.decision,
                permissionDecisionReason: verdict.reason,
            },
        }));
    }
} catch (error) {
    console.error(`guard: let through without a check: ${error.message}`);
}
