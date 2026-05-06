# Gophorward

A Go service that runs LLM-driven tasks behind an HTTP API and a Slack bot.

A client that uses Slack slash commands to submits a prompt. Gophorward spawns
an in-memory task that drives an agentic loop via [langchaingo][langchaingo]:
the model calls tools, the runner executes them, results feed back to the
model, and the loop continues until the model produces a final answer (or
hits a 10-turn cap). State changes stream over Server-Sent Events, and when
Slack is configured the post message updates in place with tool calls and
results posted as thread replies.

- **LLM provider:** OpenRouter (default, free models work) or Ollama.
- **Tools:** web search via [Tavily][tavily] (free tier).
  Tools without their required env var auto-disable; the agent runs without
  them.

[langchaingo]: https://github.com/tmc/langchaingo
[tavily]: https://tavily.com


| Package | Responsibility |
| --- | --- |
| [internal/agent](internal/agent) | `Agent` lifecycle, `Registry`, turn loop with per-turn retry, sliding-window history |
| [internal/api](internal/api) | Gin HTTP server, SSE streaming |
| [internal/llm](internal/llm) | LLM provider factory (OpenRouter / Ollama) |
| [internal/tools](internal/tools) | Tool registry and implementations (web search via Tavily) |
| [internal/notify](internal/notify) | Slack notifier — parent status block + thread replies |
| [internal/slackbot](internal/slackbot) | Socket Mode consumer — slash commands, mentions, button interactions |
| [internal/logging](internal/logging) | `slog` setup |

## Quick start

### 1. Get an LLM provider

**Option A — OpenRouter (recommended for first run).** Free models are
available; sign up at <https://openrouter.ai> and create an API key.

**Option B — Ollama (local, no key).** Install <https://ollama.com> and pull
a model:

```sh
ollama pull llama3.2
```

### 2. Set up the Slack app

Only needed if you want to drive tasks from Slack. The HTTP API works without
it.

1. Go to <https://api.slack.com/apps> → **Create New App** → **From a
   manifest** → paste [slack/manifest.yaml](slack/manifest.yaml).
2. **Basic Information → App-Level Tokens** → generate one with
   `connections:write`. That's your `xapp-...` token.
3. **Install to Workspace** → grab the **Bot User OAuth Token** (`xoxb-...`).
4. In Slack: `/invite @Gophorward` in the channel where you want it to post.
5. Get the channel ID: click the channel name → bottom of the popup.

### 3. Configure environment

Copy the example and fill it in:

```sh
cp .env.example .env
```

For the OpenRouter quick path, the only required field is
`OPENROUTER_API_KEY`. For Slack, set the three `GOPHORWARD_SLACK_*` vars.

### 4. Run

```sh
make run
```

Look for `slack consumer started (socket mode)` (if Slack is configured) and
`http listening`.

### 5. Submit a task

**Via Slack:**

```
/gophorward start Explain CAP theorem in two sentences.
/gophorward status <task_id>
/gophorward cancel <task_id>
@Gophorward status <task_id>
```

A failed task's parent block grows `Retry` and `Cancel` buttons.

## Testing

```sh
make test
```

This runs `go test -race ./...`. The agent's retry/cancel logic is tested
against an injected `taskFunc`, so no real LLM is called from unit tests.
Concurrency tests under `-race` cover the registry's mutex discipline and
the agent's history mutations.

If you want to test against a live LLM, just submit a task through the API
or Slack while the server is running — there's no separate integration suite.

## Deployment

### Docker

The repo's [Dockerfile](Dockerfile) builds a multi-stage Alpine image:

```sh
docker build -t gophorward .
docker run --rm -p 8080:8080 \
  -e LLM_PROVIDER=openrouter \
  -e OPENROUTER_API_KEY=sk-or-... \
  -e GOPHORWARD_SLACK_BOT_TOKEN=xoxb-... \
  -e GOPHORWARD_SLACK_CHANNEL_ID=C0... \
  -e GOPHORWARD_SLACK_APP_TOKEN=xapp-... \
  gophorward
```

The image runs as a non-root `coder` user, drops symbols (`-s -w`), and uses
`tini` as PID 1 for clean signal forwarding.

### Standalone binary

```sh
make build           # → ./gophorward
./gophorward
```


## Continuous integration

[.github/workflows/ci.yml](.github/workflows/ci.yml) runs `go test -race`,
`go build`, and a Docker image build on every push and pull request to
`main`.

## Coder workspace (optional)

A [Coder](https://coder.com) Docker-template workspace lives at
[coder/main.tf](coder/main.tf) for contributors who use Coder. It is
unrelated to running Gophorward itself.

## License

See [LICENSE](LICENSE).
