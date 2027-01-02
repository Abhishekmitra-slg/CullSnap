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

const AI_NAME = /claude|anthropic|openai|codex|chatgpt|gemini|copilot|cursor/i;
const COAUTHOR = 'co-authored-by:';

/**
 * The words of every single command, without quotes. Going word by word instead
 * of with one pattern keeps a long line from taking so long that the call goes
 * through unchecked.
 */
function commandsOf(text) {
    return text.replace(/\\\r?\n/g, ' ').split(/[;&|()\n]/).map(part => part.replace(/["'`]/g, '').split(/\s+/).filter(Boolean));
}

/** What follows a program's name in a command, or undefined. */
function after(words, program) {
    const at = words.findIndex(word => word === program || word.endsWith(`/${program}`));
    return at < 0 ? undefined : words.slice(at + 1);
}

function commits(words) {
    return after(words, 'git')?.includes('commit') ?? false;
}

function coauthoredByAI(text) {
    return text.split('\n').some(line => {
        const at = line.toLowerCase().indexOf(COAUTHOR);
        return at >= 0 && AI_NAME.test(line.slice(at));
    });
}

/** release.yml starts on every tag v*, so a name that begins like a version counts. */
function publishes(words) {
    const git = after(words, 'git') ?? [];
    const pushed = git.includes('push') ? git.slice(git.indexOf('push') + 1) : [];
    const tags = pushed.some(word => ['--tags', '--follow-tags', '--mirror'].includes(word)
        || word.includes('refs/tags/') || /^\+?v\d/.test(word.slice(word.lastIndexOf(':') + 1)));

    const gh = after(words, 'gh') ?? [];
    const release = gh[0] === 'release' && ['create', 'upload', 'edit', 'delete'].includes(gh[1]);
    // gh sends a POST as soon as there is a field, unless a method is named.
    const line = gh.join(' ');
    const method = /(?:^| )(?:-X ?|--method[ =])(\w+)/.exec(line)?.[1].toUpperCase();
    const writes = method ? method !== 'GET' : gh.some(word => /^(-[fF]|--(raw-)?field|--input)/.test(word));
    const api = gh[0] === 'api' && writes && /\/releases([/? ]|$)|\/git\/tags|refs\/tags\//.test(line);
    return tags || release || api;
}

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
    const commands = commandsOf(command);
    if (coauthoredByAI(command) && commands.some(commits)) {
        return { decision: 'deny', reason: 'Commits of this repository carry no Co-Authored-By line for an AI. Leave it out.' };
    }
    if (commands.some(([first = '']) => first === 'gofumpt' || first.endsWith('/gofumpt'))) {
        return { decision: 'deny', reason: 'Format with "golangci-lint fmt ./internal/...": another gofumpt version fails CI.' };
    }
    if (commands.some(publishes)) {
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
