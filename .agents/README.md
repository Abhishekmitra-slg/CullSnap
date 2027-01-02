# Files for AI agents

Everything that tells an AI agent how to work on CullSnap. People are welcome to read it too: it is the house's coding, architecture, testing and security standard.

| Where | What | Who writes it |
| --- | --- | --- |
| `AGENTS.md` | The house rules, loaded into every conversation | By hand, short |
| `CLAUDE.md`, `GEMINI.md` | Point to `AGENTS.md`, plus what only that tool needs | By hand |
| `.agents/standards` | How code is written here | By hand |
| `.agents/context` | How CullSnap works and where things are | By hand, except `code-map.md` and `build-facts.md` |
| `.agents/skills` | Step by step guides | By hand |
| `.claude/skills` | Copies of the skills, where Claude Code looks for them | `make generate` |
| `.agents/hooks` | The hook that stops an agent from common mistakes | By hand |
| `.claude/settings.json`, `.codex/hooks.json` | Start that hook | By hand |
| `.agents/generated-files.json` | Files that are never edited, with their command. The hook reads it | By hand |

## Which tool reads what

- **Codex** reads `AGENTS.md` and `.agents/skills`, and has no file of its own name. It runs hooks only after you have looked at them and trusted them (`/hooks`).
- **Claude Code** reads `CLAUDE.md`, which imports `AGENTS.md`, and `.claude/skills`. It ignores the hook until you trust the folder.
- **Gemini CLI** reads `GEMINI.md`, which imports `AGENTS.md`, and `.agents/skills`.
- **Antigravity**, **GitHub Copilot** and **Cursor** read `AGENTS.md`.

## How they stay up to date

`internal/agentdocs` does two things, and its test runs with all Go tests, so a pull request can't be merged while one fails:

1. **It writes what follows from the code:** the map of the packages from their package comments, the facts of the build from `ci.yml`, the Makefile and `frontend/package.json`, and the copies of the skills. `make generate` renews them.
2. **It checks what people write:** every path, link, make target, npm script, Go name and other identifier shown as code has to exist, every package needs a comment, every folder of the window a line in the map, and `AGENTS.md` has to stay short.

It can't see that a sentence has become untrue while all its names still exist. So whoever changes how something works searches these files for it (`git grep` with the package's or function's name) and corrects them in the same pull request.

## Rules for writing here

- One fact in one place. Link to it from elsewhere.
- Write a rule with its reason. A rule without a reason gets ignored or outlives its use.
- Show names as code, so that the check sees them. Show made-up names with angle brackets, such as `<name>`.
- What a linter or test already enforces needs one line that names it, not an explanation.
- Nothing about a person, a private folder or a secret. This repository is public.

## Hooks

A hook runs on the computer of everyone who opens this repository with an agent. So there is one script, it uses only what Node brings along, and it writes nothing, starts nothing and uses no network. A test holds the commands in both settings files to exactly this script. Change them only with a review for security.

Trust is given once, to the folder or to the command, and a changed `guard.mjs` may not be asked about again. So before you start an agent in somebody else's branch, look at what it changes in `.agents/hooks`, `.claude` and `.codex`.
