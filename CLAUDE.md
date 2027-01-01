@AGENTS.md

## Only for Claude Code

- The skills above are also in `.claude/skills`, as generated copies. Change them in `.agents/skills` and run `make generate`.
- `.claude/settings.json` runs `.agents/hooks/guard.mjs` before commands and edits. If it stops you, do what it says instead of going around it.

### Which model for which work

Use the cheapest model that keeps the quality.

| Work | Model |
| --- | --- |
| Searches, simple renames, formatting | Haiku |
| Everyday coding, bug fixes, tests, docs, reviews | Sonnet |
| Architecture, design across many files, problems Sonnet needed several attempts for | Opus |

Start low and move up after a failure. Keep prompts short, and ask subagents for short answers.
