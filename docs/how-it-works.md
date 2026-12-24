# How Nexus works

This page is for people who run Nexus, or work on it, and want to know what happens inside. For installation, see the [README](../README.md). For the routes, see the [HTTP API](../internal/api/API.md), which Nexus also serves at `/api/docs`.

## Events

Nexus has one table of events, and everything else hangs off it.

- **Who creates events.** People, agents, crons, sentinels, webhooks, WhatsApp numbers, browsers' watchers and notifications, and Nexus itself all create them. An event has a type (like `chat`, `order.paid` or `whatsapp.sales.message`), a context (text or JSON) and a source (`user`, `agent:<slug>`, `cron:<slug>`, `sentinel:<slug>`, `whatsapp:<slug>`, `nexus`).
- **Who gets an event.** It goes to the agents it is directed to, and to every agent subscribed to its type, or to a pattern like `order.*`, or to `*`.
- **How agents speak.** Agents speak only by emitting events. What a model writes as plain text is shown live to whoever watches it work, and reaches nobody else. An agent that emits nothing stays silent.
- **No limits on chains.** A chain of events may go as long as it goes, and an agent may create as many events as it needs. An agent that loops is stopped by turning it off.
- **Webhooks** get a POST of each event of the types they listen to, with headers of their own (for a token, for example), and are tried again on failure.
- **API tokens** let other programs use the API as a person, with `Authorization: Bearer <token>`.

## Agents, turns and sessions

An agent is a name, rules, instructions, memory and skills. It runs on an **engine**, and may work in an **environment**.

- **Turns.** When events arrive, the agent takes a turn. Events that arrive while it works join that turn after each round of tools, up to 20 a turn.
- **Saved as it happens.** A turn is saved as it happens, message by message, so it is never lost. A restart of Nexus, or a provider that is down, interrupts it, and it goes on from its last message.
- **Side effects happen once.** What an agent emits is created once, keyed by where the call sits in the conversation. A call that changes something outside (`ssh`, `fs_append`, the API other than GET) and has no result is not run again: the agent is told it may or may not have happened.
- **Failures.** A turn that fails for good keeps what it did, and its events wait as pending. Nexus tells people with events `nexus.agent.<slug>.waiting` (waiting for the provider) and `.failed` (failed or stopped).
- **Loops.** The same call with the same result in six replies in a row stops a turn.
- **Sessions.** Each agent has one long session. On Nexus's own engine, when the conversation grows past a size (150,000 tokens by default, set per engine), the model writes a summary, and the summary starts the next session. The other engines sum up their conversations themselves.
- **Rules.** An agent's system prompt starts with its rules. The Settings page holds the default rules, which each new agent copies. Each agent's copy is edited on its own form.
- **Plans and tasks.** Agents keep a plan of the work at hand (the `plan` tool), drawn on their page. Tasks are work asked of a profile, person or agent, on a board. An agent hears about its tasks with events `task.<agent>.new`, `.changed`, `.note` and `.done`, starts each turn knowing the ones it has, and keeps them with `task_list` and `task_save`.
- **Using Nexus itself.** Agents can do all that people do in Nexus. Their `nexus_api` tool calls the same API as the web app, as the agent, and `API.md` tells them the routes.

## Engines and providers

An engine is the loop that makes an agent think, on a model of a provider. Engines are shared by the agents connected to them. There are five kinds:

| Kind | What runs | Providers |
|---|---|---|
| Nexus | Nexus's own loop (`internal/agent`) | Any with an API key: Anthropic, OpenAI, DeepSeek, Groq, OpenCode Go, SubQ, Abliteration, or OpenAI-compatible |
| Claude Agent SDK | Claude Code, in the motor (`deploy/motor`) or on an environment | An Anthropic API key, or a Claude subscription |
| Codex | OpenAI's Codex, in the motor | An OpenAI API key, or a ChatGPT plan Codex signs in to |
| OpenCode | OpenCode, in the motor | The providers with a key |
| Antigravity | Google's Antigravity CLI (agy), in the motor, by ACP | A Gemini (Google AI) plan agy signs in to |

How the engines fit together:

- **The motor.** It is a separate service. Nexus calls it for each turn and serves its own tools to the engine as an MCP server.
- **Agents on an environment.** An agent on the Claude Agent SDK that works in an environment has Claude Code started there, over SSH, in its folder. What the folder says of itself applies to every turn, as when a person opens Claude Code in it: its `CLAUDE.md`, and the hooks and other settings of its `.claude/settings.json`. The settings of the server's user don't.
- **Versions.** The motor carries the newest version of each engine at the time it was built. An environment needs at least the motor's Claude Code: the Environments page has a button to install it.
- **Instructions.** An engine may have instructions of its own, which take the place of its maker's (Claude Code's, Codex's).
- **Prompt cache.** Claude Code records its system prompt once per conversation, so the prompt cache holds from one turn to the next. When what Nexus says at the start changes later, Nexus tells the agent in a message.

Read your provider's terms before you run agents on a subscription. API keys are the supported path.

## Memory, files and skills

Files live in an S3 bucket with two folders. Nothing is written outside them.

- `memory/`: a folder for each memory.
- `files/`: everything else, shown on the Files page.

**Memories.** A memory is a folder that plugs into agents like a card, read-only or writable. The same memory can be plugged into as many agents as wanted, and no memory belongs to an agent.

- **What goes in the prompt.** Of each memory plugged into an agent, `SOUL.md`, `IDENTITY.md` and `MEMORY.md` go in its prompt, up to about 20,000 characters each. A session starts with them, and the agent gets them again when someone else changes them.
- **New agents.** A new agent gets a new memory with its name, already plugged in.
- **Daily notes.** Agents keep notes per day in `memory/<name>/memory/<date>.md`.

**Search.** Files are found by what they say. Text files are cut into passages, indexed in Postgres, and searched by agents (`fs_search`), on the Files page and through `GET /api/search`. With `EMBEDDINGS_URL`, an OpenAI-compatible `/v1/embeddings` route, passages are found by meaning too. `deploy/embeddings` is a small local model for that.

**Public links.** A file in `files/` can be made public, with a link anyone opens without logging in. Links start with `NEXUS_PUBLIC_URL`. Memory is never public.

**Skills.** Skills are folders `files/skills/<name>/` in Anthropic's Agent Skills format: a `SKILL.md` with a name and description, then instructions and other files. Every agent's prompt lists every skill's name and description, and the agent reads the rest when one fits. Skills can be imported from a folder on GitHub, and agents write skills too.

## Environments

An environment is a Linux machine that Nexus reaches over SSH. Nexus logs in with a password or a key, and can make the key. It trusts the server's key from the first connection.

- **Working there.** An agent may work in one environment, in a folder where its commands start, and may be let into others.
- **Commands are jobs.** A command runs on the server by itself, in `~/.nexus/jobs/<id>`, so it outlives its call, its turn and a restart of Nexus.
  - The call waits up to 2 minutes for it. Past that, or in the background, its result comes as an event `ssh.<server>.result`.
  - A job is killed after 24 hours, or when its turn is stopped.
- **Moving files.** `ssh_upload` copies a file of any size from Nexus's files to the server, and `ssh_download` brings one of up to 300 MB.

## Browsers

Browsers are real Chromes that agents drive and people watch. They run apart from Nexus, in the `browser` service (`nexus browser-host`), which starts one Chrome for each open browser. Several agents and people use one browser at once, with the same logins, each in a tab of theirs: a tab has one driver at a time, and a person takes over only the tab they act on.

- **How agents and people see a page.**
  - An agent gets the page as text, with what can be acted on numbered, so a model without vision can drive it.
  - A person gets the picture, live, and takes the mouse and keyboard by clicking on it. That is how you log in or solve what an agent can't.
- **Asking for help.** An agent that needs you asks (`browser_ask`) and ends its turn. An event wakes it when you are done.
- **Logins stay.** Each browser keeps its own saved data, so a login made once stays.
- **Watchers.** Scripts run in the pages of a site and call `nexus.emit(data)` when something happens there. That becomes an event `browser.<browser>.watch.<watcher>`, so an agent is woken by a page instead of checking it again and again.
- **Notifications.** With notifications on, a browser's sites may show notifications, and each becomes an event `browser.<browser>.notification` with the site, the title and the text: a push that a site's service worker shows with no tab open (Chrome tells it, so the browser must stay open), or one a page shows while it is open.
- **Network and sandbox.** Browsers reach the internet through a proxy that refuses the local network. Chrome's own sandbox can't start in a container, so the container is the sandbox: keep nothing else in it.

## Crons, sentinels and integrations

- **Crons** create events at set times, in `TZ`.
- **Sentinels** are scripts that run with [Deno](https://deno.com) for each event of the types they listen to.
  - A script gets the event, its last output and the secrets chosen for it, and returns an output.
  - The sentinel creates a `sentinel.<slug>` event every time, or only when the output changes.
  - Scripts reach only the internet: not the disk, the environment variables, other programs or the local network. They run in a sandbox container of their own, which holds no secret of Nexus's.
- **WhatsApp** works through Evolution Go servers, one or more, on the Integrations page.
  - Numbers are instances that already exist there. Nexus listens on the server's WebSocket and turns what happens into events `whatsapp.<slug>.<kind>`.
  - An event `whatsapp.<slug>.send` sends a message or a file.
  - Audio is transcribed by a provider that transcribes, such as Groq.
- **Instagram** works through a Meta app (the Instagram API), also on the Integrations page.
  - The app's accounts are professional accounts (business or creator). New Meta apps use Unified Login: an account is added by a system user's token, which doesn't expire. Older apps may use Instagram Login, where each account gives its own token, and Nexus refreshes it every week.
  - Meta's webhooks come to `/hooks/instagram/<integration>`. Nexus checks them with the app's secret, and turns each webhook field an account takes into events `instagram.<slug>.<field>`, named as Meta names the fields: `messages`, `comments`, `message_reactions`, `mentions`, `follow`, `story_insights` and the rest. A new account takes `messages` and `comments`. A field Meta refuses for an account, such as one its token has no permission for, is left out and shown on the account, and the others still come.
  - An event `instagram.<slug>.send` sends a direct message, a public reply under a comment, or a private reply to who wrote it. Meta's limits apply: a direct message only within 24 hours of the person's last one, and up to 1000 bytes.
- **Chatwoot** works through an account's administrator token, also on the Integrations page.
  - Each inbox chosen there gets a robot, an agent bot of Chatwoot that Nexus makes. Its webhook comes to `/hooks/chatwoot/<slug>`, signed.
  - A conversation that is pending is the robot's: what the customer writes becomes an event `chatwoot.<slug>.message`. An open one is the team's, and agents don't hear of it, until it comes back as `chatwoot.<slug>.returned`.
  - An event `chatwoot.<slug>.send` answers the customer, leaves a note to the team, hands the conversation over or closes it.
  - If Nexus is out, Chatwoot gives the conversations to the team.
  - Customers are strangers, so an agent that talks with them should be one that **serves customers**, a switch of the agent. It reaches only the memories plugged into it, to read, and the conversations its turn is about: no API, server, browser, wallet or other file, whatever a customer talks it into.

## Users

All the people who use Nexus have the same rights.

- **New users.** People let others in on the Users page. A new user gets a password from whoever created them and chooses their own at the first login.
- **Two-step login.** Each user can add an authenticator app to their login. Turn it on wherever Nexus is reachable from the internet.
- **Wrong logins.** Wrong logins are counted per address. Behind a proxy, set `NEXUS_CLIENT_IP_HEADER` to the headers that proxy writes. Without it, everyone behind the proxy counts as one address.
- **Getting back in.** `nexus user add` with the email of an existing user gives it a new password, turns it on and turns its two-step login off. It is the way back in for someone who lost everything else.

## Configuration

These are the environment variables of the server, `nexus`. `docker compose` sets them from `.env`.

| Variable | What |
|---|---|
| `DATABASE_URL` | Postgres (required). Nexus creates its tables when it starts. Only one server runs at a time on a database. |
| `NEXUS_ADDR` | Address to listen on (default `127.0.0.1:8080`; `:8080` in the image) |
| `S3_ENDPOINT`, `S3_BUCKET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY` | The files' bucket. The service must support conditional writes (If-Match), as SeaweedFS and R2 do. |
| `NEXUS_ENGINE_URL`, `NEXUS_ENGINE_TOKEN` | The motor, for the Claude Agent SDK, Codex, OpenCode and Antigravity engines |
| `NEXUS_BROWSER_URL`, `NEXUS_BROWSER_TOKEN` | The browsers' host. Without it there are no browsers. |
| `NEXUS_SENTINEL_URL`, `NEXUS_SENTINEL_TOKEN` | The sentinels' sandbox (`nexus sentinel-host`). Without it sentinels run in Nexus's own container, where a script could read its environment. |
| `EMBEDDINGS_URL`, `EMBEDDINGS_KEY`, `EMBEDDINGS_MODEL` | Search by meaning (optional) |
| `NEXUS_PUBLIC_URL` | Where public file links start |
| `NEXUS_CLIENT_IP_HEADER` | Headers in which a trusted proxy tells the caller's address, like `X-Forwarded-For` |
| `NEXUS_DENO`, `NEXUS_DENO_DIR` | The `deno` that runs sentinels, and where it keeps packages |
| `NEXUS_OPERATOR_NAME`, `NEXUS_OPERATOR_EMAIL` | Who runs this Nexus and answers for its data, and their email. With both, Nexus serves public pages without login: a privacy policy at `/privacy` and data deletion instructions at `/data-deletion`, in English or Portuguese by the reader's browser (`?lang=pt-BR` or `?lang=en` chooses). A Meta app needs both to go Live. |
| `NEXUS_UPDATE_CHECK`, `NEXUS_UPDATE_REPO` | `off` stops the check, every 6 hours, for a newer release on GitHub. The repository it checks is `wnexous/nexus` by default. |
| `TZ` | Time zone of the crons |

When you update a Nexus you run yourself, stop the old server before you start the new one: a second server on the same database exits with an error.
