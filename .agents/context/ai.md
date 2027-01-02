# AI in CullSnap

## Four kinds that stay apart

| Kind | Packages | Leaves the computer |
| --- | --- | --- |
| CullSnap's own models | `internal/scoring`, `internal/vlm`, and `internal/analysis` for their setup, runs and what they found | Nothing |
| A provider, with the person's own key | `internal/llm`, `internal/describe/provider`, `internal/budget`, `internal/secrets`, `internal/outbound` | Copies of photos without metadata, after consent |
| An assistant, a program CullSnap starts | `internal/agent`, `internal/assistant` | What the person allowed that agent |
| CullSnap's own assistant, on a provider with the person's key | `internal/agent/ownkey`, `internal/assistant`, `internal/llm`, `internal/budget` | What the person agreed to for it, which is more than for an analysis |
| A connected program, which the person starts | `internal/connect` | What the person allowed that program |

`internal/boundaries` tests that they stay apart. `internal/describe` holds what describing means for both the own model and a provider, and knows no key, money or provider itself. The record (`internal/trace`) says for every result which kind made it, and the window names it.

## A feature is an action

- Whatever a person can do in the window has an entry in `internal/actions/list.go`: its effect, who may use it, and why it is closed if it is. An exported method of `App` without one fails a test.
- Open an action with `actions.Open`, which takes both kinds of caller. Close it with `actions.Closed` and a reason. Closed is the default. Never open an action to save time.
- `List.Invoke` is the only way a handler runs. Tools read the app only through `actions.Library` (`internal/app/agent_library.go`, `agent_work.go`) and put things before the person only through `actions.Desk`.
- Tools answer an assistant with ids, never with a file's name or path. Every field of an answer has a `sees` tag that names its line of the setup sheet. A program of the person's own is given paths, and may name photos by them (`actions.Named`).
- The keys of settings that a caller may ask for are in `AskableSettings`.
- After a change, run `make generate`. People's scripts depend on the names of tools, parameters and fields: renaming or removing one, or making a parameter required, needs a higher `actions.ToolsVersion`.

Suggestions and requests wait in `internal/review` until the person decides. Nothing is marked before, and then through the same `ChangeMarks` as a key press. The one exception is an assistant the person let mark by itself: only photos with no mark, none it marked before, and only while their folder is shown. Every such mark can be taken back. `internal/review` and `internal/assistant` must not import `storage`.

## Scoring on this computer

- **Plugins**: `ScoringPlugin`, a `Registry` and a `Pipeline`, with between 1 and 8 workers that share the loaded models.
- **Models**: YuNet finds faces (MIT), AuraFace v1 compares them (Apache-2.0, about 260 MB), and two of MediaPipe's judge eyes (Apache-2.0, built in, made by `tools/eyemodels/convert.py`).
- **The eye check** only advises ("eyes may be closed"). It never changes a score or a ranking. How often it is wrong on real photos is not measured.
- **Memory**: models are loaded only while photos are scored, and `Pipeline.Unload` frees them before a description model starts. Hand freed native memory back with `returnFreedMemory`, or it grows with every analysis.
- **The overall score** is worked out when it is read, with the person's weights, from the measured parts only. A stored 0 means not measured.
- **People**: faces are grouped by their mean cosine similarity with a threshold of 0.35, measured with AuraFace. Beyond 2000 faces, each joins the closest group. Names, merges and hidden people carry over to the next analysis.
- **Rankings** are stored by person. Call `RemoveOutdatedRankings` of `internal/analysis` after grouping faces.
- **New models**: every score stores the names of its models (`Pipeline.Provider`), and photos are analyzed again once when a new name is there. Give a replaced model a new `ModelSpec.Name`.
- **ONNX Runtime** comes through `third_party/onnxruntime-purego`, a copy with Windows support (see its `CULLSNAP.md`). On Windows it needs the Visual C++ Redistributable, which the error message names.

## Descriptions and rankings on this computer

- `internal/vlm` runs Gemma 4 through llama.cpp, or MLX on a Mac, as a separate program. Windows has no engine. The model (E4B with about 5.6 GB, or E2B with about 3.8 GB) and its image projector are downloaded from an exact revision, never from `main`.
- After scoring, only the best photos are described, then compared in pairs. Pass the whole list of photos to these stages: the number of scored photos is a counter, not an index.
- The manager is a state machine that stops an idle engine and restarts a crashed one, waiting longer each time.
- Prompts, requests and answers are in `internal/describe`, for a provider as well. Answers are read with `extractFirstJSONObject`, which counts braces. A regular expression breaks on nested objects.

## Providers

- `internal/llm` holds one guarded transport, the profiles and the prices. `openaicompat` and `anthropic` below it speak the APIs.
- Every request reserves its worst cost in `internal/budget` first.
- In a conversation with tools, an answer that was cut off runs no call, and a call that `CheckCalls` refused is answered but never run. Anthropic's blocks go back exactly as they came.
- In the window, `src/cloudai/runRequest.ts` is the one way to start an analysis.

## Assistants

- `internal/agent` is what the app sees of agents. `internal/agent/acp` is the only code that knows the protocol, and `internal/agent/toolserver` the only one that knows the library for tools.
- `internal/agent/acp` refuses every permission that is not for a tool of CullSnap. It goes by the agent's metadata, never by a title. `Recognise` names the rule, and a new agent needs one that was tried with the real program.
- The pins of the known agents are in `internal/agent/catalog/catalog.json`. `heldInstalls` lists the agents CullSnap may not install.
- `internal/agent/find` looks for assistants the person installed themselves, without starting them. It refuses a program another user could change, and is asked again before each start.
- An agent is offered on a system only where `internal/agent/conformance` passes. It runs other companies' programs, so run it only on a computer with nothing of worth. The workflow in `.github/workflows/agents.yml` does so for changes of agents and every night.
- None of this is switched on for users yet: `internal/app/agents.go` connects it to the window, and its methods refuse unless `CULLSNAP_AGENTS=1` is set.

CullSnap's own assistant (`internal/agent/ownkey`, set up in `internal/app/own_assistant.go`) is a second `agent.Runner` behind the same gate, but it calls the tools itself. Every request is held against `budget.Run` before it is sent, under one run id per conversation, and asks again whether the agreement and the address still hold. The window hears what a conversation has cost as `agent:cost`, where the price is known. It is hidden unless `CULLSNAP_OWN_ASSISTANT=1` is set as well, until it has been tried with a real key.

## Connected programs

- `internal/connect` keeps the connections of the person's own programs. Only the hash of a secret is stored, and the private socket listens only while a connection is on. What a connection may do, its limits per hour, its folders and its record are its `Scopes`.
- `internal/connect/pipe` is what `cullsnap mcp` and the commands run. It sends the secret only into a folder and to a program of the same user, and it writes pictures itself, into the folder given with `--to` and never over a file.
- The app reads a command line and writes its answer (`internal/connect/cli`), so that a new tool needs nothing new in the program people call.
- `cullsnap open` only starts the app; it can't show a folder until `folder_open` exists. `requests wait` asks `requests_status` until the person has answered.
- `internal/connect/install` puts the `cullsnap` command in place and takes it away, and replaces or removes nothing it did not put there.
- Settings, AI, Connected programs (`frontend/src/connect`) is where the person adds a program and sets what it may do. The methods behind it (`internal/app/connect_setup.go`) are closed actions: no program can widen what it may. Nothing there is "without asking": marks are only ever suggested, and nothing counts the files a connection moves or exports. The window shows no suggestions of a connected program yet.
- This is not switched on for users yet: `internal/app/connect.go` connects it, and it stays off unless `CULLSNAP_CONNECT=1` is set.
