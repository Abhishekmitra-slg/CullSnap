# Contributing to CullSnap

Thanks for your interest in contributing to CullSnap! Whether it's a bug fix, new feature, or documentation improvement, contributions are welcome.

## Code of Conduct

Please read and follow our [Code of Conduct](CODE_OF_CONDUCT.md) in all interactions.

## CLA (Contributor License Agreement)

CullSnap uses a dual license model (AGPLv3 + Commercial). Because of this, all contributors must sign a Contributor License Agreement before their first PR can be merged.

The CLA is managed via [CLA Assistant](https://cla-assistant.io/) and will automatically comment on your pull request when you open one. Simply follow the link in the comment to sign. This is a one-time requirement.

## Getting Started

### Prerequisites

- Go 1.26+
- Node.js 22.22.2 or newer (the range is in `frontend/package.json`)
- Wails CLI: not needed. `scripts/wails.sh` runs the version that `go.mod` requires
- FFmpeg (optional, for video features)

### Setup

```bash
git clone https://github.com/Abhishekmitra-slg/CullSnap.git
cd CullSnap
cd frontend && npm ci && cd ..
make dev  # runs in watch mode
```

### Running Tests

```bash
make test
```

### Linting

```bash
make lint                                 # go fmt and go vet
golangci-lint run . ./internal/...        # what CI runs
```

## Pull Request Process

1. Fork the repo and create a feature branch from `main`.
2. Write tests for new functionality. CI fails below the coverage in [the facts of the build](.agents/context/build-facts.md), which only goes up.
3. Explain new features in the guide in the app (`frontend/src/guide/pages/`). `npm run build` in `frontend` fails while something is missing there, and when words on screen changed and its pages were not looked at. Read and correct those pages, then run `npm run guide:reviewed`.
4. Ensure `make lint` and `make test` pass locally before pushing.
5. PR title should follow conventional commits: `feat:`, `fix:`, `docs:`, `chore:`, etc.
6. All PRs require at least one review from a maintainer.
7. CI must pass (lint, test, build, security scan).

## Code Style

[AGENTS.md](AGENTS.md) holds the house rules, and `.agents/standards` the standards for code, architecture, tests and security. They are for people and AI agents alike. In short:

- **Go**: Follow golangci-lint rules (see `.golangci.yml`).
- **TypeScript/React**: Standard React patterns, functional components.
- **Comments**: only where the code can't say it, such as the reason for something surprising or a safety condition. Exported Go names and packages keep a short doc comment.
- **Tests**: beside the code they test (`<name>_test.go`, `<name>.test.tsx`). A test across several parts may have its own folder, such as `internal/boundaries` and `frontend/interface`.
- **Commit messages**: Use [conventional commits](https://www.conventionalcommits.org/) format.

## Working with an AI agent

Codex, Claude Code, Gemini CLI and others find the house rules and the step by step guides by themselves. [.agents/README.md](.agents/README.md) says which tool reads what. For Claude Code and Codex the repository also brings a small hook, `.agents/hooks/guard.mjs`, which stops an agent from editing generated files and the like. Look at it before you allow it. Do so again, in `.agents/hooks`, `.claude` and `.codex`, before you start an agent in somebody else's branch: a changed script may run without another question. You are responsible for what you hand in, however it was written.

## Reporting Bugs

Use the [GitHub issue templates](https://github.com/Abhishekmitra-slg/CullSnap/issues/new/choose). For security vulnerabilities, see [SECURITY.md](SECURITY.md).

## License

By contributing, you agree that your contributions will be licensed under the AGPLv3 license. You also grant the maintainer the right to offer your contributions under a commercial license, as outlined in the CLA.
