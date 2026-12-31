<p align="center">
  <img src="docs/images/logo.svg" width="88" alt="Nexus">
</p>

<h1 align="center">Nexus</h1>

<p align="center">
  <b>A control room for AI agents that run for weeks.</b><br>
  Give them memory, tools, browsers and machines to work on. Watch them work, step in when they ask, and never lose a turn.
</p>

<p align="center">
  <a href="LICENSE"><img alt="MIT" src="https://img.shields.io/badge/license-MIT-e3b24a"></a>
  <img alt="Go" src="https://img.shields.io/badge/Go-server-0c0f22">
  <img alt="React" src="https://img.shields.io/badge/React-web%20app-0c0f22">
  <img alt="Self-hosted" src="https://img.shields.io/badge/self--hosted-docker%20compose-0c0f22">
</p>

<p align="center">
  <a href="README.pt-BR.md">Leia em português</a>
</p>

<p align="center">
  <img src="docs/images/home.jpg" alt="Nexus home: agents at work, events and what needs you" width="900">
</p>

Nexus runs on your own computer. Your agents live there with their memory, their files and their logins, and so do your keys. Nothing goes to a service of ours: there is none.

## What it does

- **Agents that keep going.** Each agent has its own rules, memory and skills, and one long conversation that Nexus sums up when it grows. A turn is saved as it happens: if Nexus restarts or a model is down, the turn picks up from its last step.
- **One bus of events.** People, agents, crons, webhooks, WhatsApp and scripts all speak in events. An agent wakes on the events it listens to, of anyone or of one person or agent, and answers by emitting more. You can see every one.
- **Pick the brain per agent.** An engine is the loop that makes an agent think:
  - Nexus's own loop, on an API key from Anthropic, OpenAI, DeepSeek, Groq, OpenCode Go or any OpenAI-compatible provider;
  - the **Claude Agent SDK** (Claude Code);
  - **OpenAI Codex**;
  - **OpenCode**;
  - Google's **Antigravity** (agy), on your Gemini plan.

  Swap an agent's engine without touching its memory.
- **Real work on real machines.** Connect a Linux over SSH and an agent works there in its own folder. Long commands become jobs that outlive the turn.
- **Real browsers.** Agents drive real Chrome, several in one browser, each in a tab of its own, and you watch it live. Take over the mouse to log in or solve a captcha, and the logins stay. Watchers wake an agent when a page changes.
- **Memory you can read.** Memory is plain Markdown files (`SOUL.md`, `IDENTITY.md`, `MEMORY.md` and daily notes) in cards you plug into agents. One memory can be shared by several agents, read-only or writable. Files are searchable by words, and by meaning with an optional local model.
- **Skills.** Folders in Anthropic's Agent Skills format, imported from GitHub or written by the agents themselves.
- **Everything else an operator needs:** a tasks board, questions (doubts and approvals, each with a conversation of its own), plans, crons, sentinels (sandboxed Deno scripts), webhooks, API tokens, WhatsApp through Evolution Go, Instagram direct messages, comments and every other webhook of an account through a Meta app, customer service in Chatwoot inboxes, a chat that takes images, audio and documents, a 3D map of what is plugged into what, users with two-step login, and English or Portuguese.

<p align="center">
  <img src="docs/images/agent.jpg" alt="An agent's page: its plan, its live log and its memory" width="900">
</p>

## Quick start

You need [Docker](https://docs.docker.com/get-docker/) with Compose, about 6 GB of free memory, and an API key from a model provider, such as [Anthropic](https://console.anthropic.com/) or [DeepSeek](https://platform.deepseek.com/).

```sh
git clone https://github.com/wnexous/nexus.git
cd nexus
scripts/env.sh                      # writes .env with a random password for each service
docker compose up -d --build        # the first build takes a while
docker compose exec -it nexus nexus user add you@example.com "Your Name"
```

Open **http://localhost:8080** and log in. Then, in the app:

1. **Providers:** add your API key.
2. **Engines:** create an engine on that provider and pick a model.
3. **Agents:** create an agent on that engine.
4. **Canvas:** say hi in the chat, at the bottom right.

To stop it, run `docker compose down`. Your data stays in Docker volumes, and `docker compose down -v` erases it.

**Updating.** When a newer release is out, the settings button and the settings say so. Update with:

```sh
git pull
docker compose up -d --build
```

Nexus asks GitHub for the latest release every 6 hours, with no data of yours. To turn this off, set `NEXUS_UPDATE_CHECK=off` in `.env`.

<details>
<summary>Optional: search files by meaning</summary>

Uncomment `EMBEDDINGS_URL` in `.env`, then start with `docker compose --profile search up -d`. It runs [EmbeddingGemma](https://huggingface.co/google/embeddinggemma-300m) locally (about 330 MB, downloaded on first start; Gemma's license applies).
</details>

<details>
<summary>Apple Silicon and Windows</summary>

The browser service uses Google Chrome for x86-64, so on Apple Silicon Docker runs it under emulation: it works, but slower. On Windows, use Docker Desktop with WSL 2 and run `scripts/env.sh` from WSL or Git Bash.
</details>

## How it fits together

```mermaid
flowchart LR
  you([You, in the browser]) --> nexus
  subgraph compose [docker compose, on your machine]
    nexus[Nexus<br/>server + web app]
    db[(Postgres)]
    files[(S3 files<br/>SeaweedFS)]
    motor[Motor<br/>Claude Agent SDK, Codex, OpenCode, Antigravity]
    browser[Browsers<br/>real Chrome]
    sentinels[Sentinels<br/>sandboxed scripts]
    emb[Embeddings<br/>optional]
    nexus --- db
    nexus --- files
    nexus --- motor
    nexus --- browser
    nexus --- sentinels
    nexus -.- emb
  end
  nexus -- SSH --> env[(Your Linux machines)]
  nexus -- HTTPS --> models[Model providers]
```

Three words make an agent:

| | What it is | Where |
|---|---|---|
| **Agent** | Who it is: name, rules, memory, skills | Agents, Memories, Skills |
| **Engine** | What makes it think: a loop on a model of a provider | Engines, Providers |
| **Environment** | Where it works: a Linux machine reached over SSH | Environments |

Each one changes without the others. An agent with no environment still works, with Nexus's own tools (files, web, browsers, events).

<p align="center">
  <img src="docs/images/map.jpg" alt="The map: every agent with its engine, memories, browsers and environment, wired" width="900">
</p>

More: [how Nexus works](docs/how-it-works.md) and the [HTTP API](internal/api/API.md) (also served at `/api/docs`). Agents use the same API through their `nexus_api` tool.

## Security

Nexus holds keys to your models, your servers and your logins. Treat it that way.

- **Localhost only.** Out of the box it answers on `localhost` only, and the other services have no ports. If you expose it, put it behind HTTPS and turn on two-step login for every user (Users page). If that proxy tells the caller's address, set `NEXUS_CLIENT_IP_HEADER`, because wrong logins are counted per address.
- **Everyone is an admin.** All users see and do everything. Only invite people you trust.
- **SSH means full access.** An agent you give an SSH environment runs commands there as that user. Use a machine or account made for it.
- **Secrets are stored as plain text.** Provider keys, SSH credentials and sentinel secrets live in the Postgres database, and the browsers' volume keeps their cookies and logins. Protect your Docker volumes and backups like passwords.
- **Agents read untrusted text.** Web pages, emails and WhatsApp messages can try to steer them. Give each agent only the tools and machines it needs.
  - An agent can't give itself more reach without you. It must ask for your approval on the Home page to create or change an environment, move an agent to one, change who uses a browser, unlock a read-only memory, point a webhook at your local network, or change another agent's rules.
  - Sentinel scripts run in a sandbox container that holds none of Nexus's secrets.

See [SECURITY.md](SECURITY.md) to report a vulnerability.

### About subscriptions

Nexus can run agents on a **Claude** or **ChatGPT** subscription instead of an API key. Check your provider's terms before you do.
- Anthropic's Agent SDK docs say that, unless previously approved, third-party developers may not offer claude.ai login or rate limits for their products.
- OpenAI documents ChatGPT plan usage for open-source and locally hosted apps.

API keys are the supported path.

## Development

You need Go 1.26+, Node 22+, Postgres 19 for the server, and [sqlc](https://sqlc.dev) to regenerate `internal/db` after changing SQL.

```sh
(cd web && npm ci && npm run build)
export DATABASE_URL=postgres://user:password@localhost:5432/nexus
go run ./cmd/nexus user add you@example.com "Your Name"
go run ./cmd/nexus                  # http://127.0.0.1:8080
go test ./...                       # starts its own Postgres
(cd deploy/motor && npm ci && node --test)  # the engines' own
```

For the web app with live reload, run `npm run dev` in `web/`. It sends `/api` to the server.

**Releasing.** To release a version:
1. Set the new number in `VERSION`, following semver.
2. Commit, and tag the commit `v<version>`.
3. Publish a GitHub release for the tag.

Running installs compare their `VERSION` with the latest release.

```
cmd/nexus           the server, `nexus user add` and `nexus browser-host`
internal/agent      runs the agents: one long session each, a turn at a time
internal/api        login, the JSON API (/api) and live events (/ws)
internal/engine     engine kinds; internal/provider, the providers and their models
internal/connection environments: SSH, and jobs that outlive a turn
internal/files      the files, in an S3 bucket; internal/index, their search
internal/browser    the browsers' host and the agents' browser tools
internal/cron, sentinel, webhook, whatsapp   the other sources of events
internal/db         schema (migrations/) and queries (queries/), generated by sqlc
web                 the web app (Vite, React, Tailwind), embedded in the server
deploy              the other services: motor, browser, files, embeddings
scripts/env.sh      writes .env with a random secret for each service
```

## License

[MIT](LICENSE).
