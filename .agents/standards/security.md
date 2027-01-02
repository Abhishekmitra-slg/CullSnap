# Security standard

Photos, file names, downloads, answers of AI models and everything an agent says are untrusted.

## Files

- Paths that come from the window or a name from outside are checked before use. `SanitizeID` refuses "." and "..".
- Parsers of photo formats limit how much they read and how deep they go. A damaged file gives an error, never a loop or a crash.
- Nothing in the imports folder is deleted or replaced. The one exception is an `.xmp` file whose rating changes.

## Downloads and programs

- Every program, library and model of others is pinned to a hash and checked before each use, also when it is already on disk: `provision.Ensure` for programs, `VerifiedPath` of `ModelManager` for ONNX models, `internal/vlm/verify.go` for the engine of photo descriptions, `internal/agent/install` for agents.
- Updates of CullSnap itself are the other way: they come from the latest release and are checked by signature and checksum (`internal/updater`). This is for CullSnap's own releases only.
- An address of anything else names an exact version or revision, never "latest" or `main`.
- Check the licence of a model or program before you add it. InsightFace models are for non-commercial use only and can't be used.
- Programs are started with an argument list, never through a shell with text put together.
- Actions in `.github/workflows` are pinned to a commit. A workflow gets only the rights it needs.

## The window and the media server

- The media server listens on 127.0.0.1, needs a secret made at each start and serves only opened folders. Build its addresses with `mediaURL()`, never log them, and never add CORS headers.
- The page may load and call only what `internal/media/policy.go` allows. A new outside address has to be added there. The policy is off in `make dev` and in the interface tests, so try such a change in a built app.
- Text from a model, an agent or a file is shown as text, never as HTML. `src/assistant/parseMarkdown.ts` shows how.

## Keys, money and what leaves the computer

- API keys live in the system's keychain or in memory (`internal/secrets`), never in a file, a log, an event or an error.
- Only `internal/outbound` makes a photo that may leave the computer, without metadata.
- Requests to providers go through the one guarded transport in `internal/llm`, and their worst cost is reserved first.
- A provider, an assistant or a program gets photos only after the person agreed to exactly that.

## Agents and connected programs

- Closed is the default in `internal/actions`. Opening an action is a decision that names its guard.
- Tools answer an assistant with ids, never with names or paths of files.
- An agent's own tools are switched off at the start. What can't be switched off is refused, and a tool that runs anyway ends the conversation.

## This repository

- It is public. No secret, private address or person's data in code, tests, commits or these files. Gitleaks looks for keys in CI.
- A report of a weakness goes the way `SECURITY.md` describes, not into an issue.
