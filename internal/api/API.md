# Nexus API

What the web app uses, and what agents use with nexus_api: anything a person does in Nexus is one of
these routes. Events that an agent creates here, in a turn, follow from the turn's events. Bodies and answers are JSON. Errors answer {"error": "..."}, with 400 for a wrong
value, 404 for what doesn't exist and 409 for what already exists or changed. Slugs are lowercase
letters, digits, - and _, and never change. Event types are lowercase letters, digits, dots, - and
_; where a route takes patterns, * matches a part (pedido.* takes pedido.novo) and * alone takes
every type. To change something, read it first: PUT replaces all its fields, so send them all. Only
enabled (and a browser's keep_open and notifications), when left out, stays as it is: a PUT turns
something on or off only when it says so.

## Docs

GET /api/docs
: This text.

## Events

GET /api/events
: The newest 100 events first. Query: type (a pattern, may repeat), status (new, pending, done),
  agent (events from or to that agent), before (an event id, for the next page), q (words that the
  content has, in any order: accents and case don't count, and the start of a word is enough), since
  and until (a date, like 2026-12-21, or a moment, like 2026-12-21T18:00:00-03:00; until is left
  out), limit (1 to 100). Each has id,
  event_type, context, source (user, agent:<slug>, cron:<slug>, sentinel:<slug>, whatsapp:<slug>, instagram:<slug>, chatwoot:<slug>, nexus),
  person (the handle of the person who made it, logged in; "" otherwise), status, parent_ids, hops, created_at and deliveries: {"<agent>", "sentinel:<slug>" or
  "whatsapp:<slug>": {status, reason}}. While a turn of the agent has the event, its delivery is still
  new, even if the agent already answered, and has reading: true, or waiting: true if that turn waits
  for its provider. Events nexus.agent.<slug>.waiting and .failed are Nexus telling that an
  agent's turn waits for its provider, or failed or was
  stopped; their context is a sentence for a person.

POST /api/events
: {event_type, context, agents: [slugs, optional]}. Creates an event, for the agents subscribed to its
  type and those given, but not of a type that starts with nexus., which is Nexus's own. Its source is
  user, even when an agent creates it: for an agent's own event,
  use the emit tool. Made by a person logged in, it names them in person, and the agents that get it
  are told who they are by their profile.

POST /api/events/{id}/retry
: {agent}: gives the event to that agent again, or to "sentinel:<slug>", or sends it again by
  "whatsapp:<slug>", "instagram:<slug>" or "chatwoot:<slug>".

POST /api/events/{id}/media
: Fetches again the media of a WhatsApp message that arrived and has no file: one whose event has
  file_error, or one that an older Nexus left out, like the HD version of a video. Nexus downloads
  it by the number, keeps it in the files (up to 20 MB) and writes file, file_type and file_size in
  the event's context, and transcript for an audio; the event isn't given to anyone again. Answers
  those fields, with part_of and note if the message is a part of another. An event that has its
  file answers the same, and nothing is fetched. 400 if the event isn't such a message or kept no
  message to fetch with; 502 with the reason if WhatsApp no longer has the media, which it keeps
  for some weeks.

GET /api/event-types
: Every type that has events, and every subscription, without who it is of.

What listens to event types, an agent, a sentinel or a webhook, has each as a type or a pattern, where
* is any text (order.*, or * for all), of anyone, or of one profile only, with its handle after an @:
chat@ana is what ana, a person or an agent, says in the chat, and *@ana is all that ana does. 400 if
nobody has the handle; when an agent is deleted, nothing listens to it any more.

## Agents

An agent is who it is: its name, instructions, rules, memory and skills. What makes it think is its
engine (see Engines), which has the provider, the model and the effort; where it works is its
environment (see Environments). Any of the three changes without the others.

An agent's system prompt is its rules, then its slug and its instructions (prompt), then its prompt
files. A turn takes up to 20 of its events: the others go in the next turns. Those that arrive during
a turn join it after each round of tools, up to the 20.

A turn is saved as it happens, so nothing it did is lost. A model call that fails in a way that may
pass (429, 500, 502, 503, 504, 529, no answer) is tried again after 5s, 20s, 1m and 2m; then the turn
waits, and goes on by itself from where it was after 5 minutes, and then every 15. A restart of Nexus
interrupts a turn, which goes on at the next start. What an agent emits is created once. A call that
changes something outside (ssh, fs_append, nexus_api other than GET) and was interrupted is not run
again: the agent is told that it may or may not have happened. A turn that fails for another reason
keeps what it did, and its events become pending, with the reason, until someone gives them again.
The same call with the same result in 6 replies of the model in a row stops the turn.

GET /api/agents
: Each with slug, name, prompt (its instructions), rules, engine_slug, and, to read only, what its
  engine is (engine_kind, engine_name, provider_slug, model, effort), environment_slug and workdir
  (where it works, or null and ""),
  enabled, event_types (its subscriptions, which may be patterns, of anyone or of one profile) and turn: its open turn, or else
  its last one, or null. A turn has id, status (running, waiting, done, failed, stopped), reason (why
  it waits, failed or was stopped), retry_at (when a waiting one goes on), calls (to the model so
  far), doing (what it is at: "model", "summary", or a tool and its main arguments), doing_since,
  reviewed (Nexus asked it, once, to check what it delivered: a turn of 20 calls or more in which
  the agent created an event is asked before it ends), started_at and ended_at. And plan, the plan the agent keeps with its plan tool: its steps, in
  order, each {text, status: done, doing or todo, since: when it got there}, with plan_at, when it
  last changed. And jobs: the commands it left running on SSH servers, each with id,
  connection, command, last_line (the last it wrote, when Nexus last looked) and started_at. A
  command an agent runs with its ssh tool runs on the server by itself; when it takes more than
  2 minutes, or in the background, its result comes as an event ssh.<connection>.result
  directed to the agent, with {job, connection, command (cut in the middle if long), seconds, exit_code, stdout, stderr}, or
  error if it was lost or killed (after 24 hours). And wake: the wake-up the agent set for itself with
  its wake tool, {at, note, created_at}, or null. At that time (looked at every 30 seconds) the agent
  gets an event wake.<slug> with the note, whose source is agent:<slug>. It has one at a time, at most
  a week ahead. And said: what it wrote as text in its open turn, which is what it says while it
  works and reaches no one as a message: the last 4 lines, the oldest first, each {at, text (up to
  600 characters)}; empty without an open turn. And preamble: the text Nexus itself puts in front of the agent's rules at every call
  to the model, the same for the same grants: the kinds of text that reach it, what a pause means,
  and what it can do, with the tool and the form of each (its SSH servers, the WhatsApp numbers that
  are on).

POST /api/agents
: {slug, name, prompt, rules, engine_slug, event_types, environment_slug, workdir, service}.
  engine_slug is one of GET /api/engines: the provider, model and effort are the engine's, and are
  not given here. An empty engine_slug, here or in PUT, leaves the agent unplugged: it has no engine
  (null, as are engine_kind, engine_name, provider_slug, model and effort in GET), starts no turn,
  and what comes for it waits until it is on an engine again; so does an agent on an engine without
  a provider. An empty rules copies the default rules,
  of the settings. A turn has no limit of calls to the model: what stops one is the same call with
  the same result in 6 replies in a row. environment_slug is the environment the agent works in, one of GET
  /api/environments, and workdir the folder its commands start in there, as a program opened in a
  folder: an absolute path, or one in the home, with or without ~/; "" is the home. Neither is a
  limit: the agent may go to other folders, and use the other environments it was given. Working in
  an environment lets the agent use it, also when it is not among that environment's agents. A
  workdir that isn't on the server fails the command, with words that say so. Nexus writes its
  prompt files from templates, in a new memory plugged into it to read and write: memory/<slug>/, or
  memory/<slug>-2/ and on if that is taken. It is a memory like any other, of no agent.
  service true makes it one that serves customers, who are strangers: whatever they talk it into, it has
  only the tools emit, conversation (what was said in a conversation of its turn), fs_list, fs_read,
  fs_search, fs_see, pending and done. It reads the memories plugged into it, even those it could write
  in, and no other file, and writes in none. It emits only chatwoot.<slug>.send, in the conversations its turn is about, and the
  answer to a person who wrote to it in Nexus. It has no environment (400 with one), nor anything it is
  granted elsewhere, like a server for all agents, a wallet or the API. An empty rules are then rules
  for serving.

GET /api/agents/{slug}
: One agent, whole, as GET /api/agents has each.

PUT /api/agents/{slug}/event-types
: {event_types}: only its subscriptions, all of them (like account.*.email or chat@ana), leaving the
  rest of the agent as it is; it answers {event_types}.

PUT /api/agents/{slug}
: {name, prompt, rules, engine_slug, event_types, enabled, environment_slug, workdir, service}. A null service keeps
  it, and another one closes the agent's session: what it saw as one isn't for the other. An
  empty rules keeps them; a null environment_slug or workdir keeps it, and an
  empty environment_slug takes the agent out of its environment. A change to the prompt, rules or engine counts at
  the agent's next turn, in the same session: a turn that is running ends as it started, and one that
  waits for its provider goes on at once if the engine changed, with the new one. The agent
  is told that its rules or instructions changed, or that it was moved to another model; what the other
  model wrote stays in the conversation, without its reasoning.

DELETE /api/agents/{slug}
: {files} (optional): deletes the agent, with its sessions, turns, commands, grants, wake-up and
  requests, and what was delivered to it, and answers {files: how many were deleted}. The events
  stay, and so do its tasks and the memories plugged into it. With files true, the memories plugged
  into it and into no other agent go too, with all their files. 409 while the agent is at work: a turn of it is open, or a
  command of it runs on a server. An agent that asks waits for a person to approve, to delete any
  agent, itself too. It can't be undone.

GET /api/memories
: Every memory, the cards: each folder of memory/, in order. A memory is its whole folder, like a
  bucket of its own; files/ is Arquivos. A memory has no owner, not even the one with an agent's
  name, and there is no memory for all agents: to share one, plug it into each. Each with folder,
  files (how many files its folder has, up to 500), tokens (what it puts in a prompt, an estimate:
  its SOUL.md, IDENTITY.md and MEMORY.md), updated (when one of its files last changed, or null) and
  plugged (the agents it is plugged into: {agent, writable}). Query: folder, like
  memory/clientes/, for only that one (none if it isn't a memory), with contents: its files, [{path,
  size, modified, prompt}], prompt if the file goes in the prompt.

GET /api/public
: The public files of Arquivos, the newest first: [{token, path, made_by, created_at, url, exists}].
  url is the link, which anyone opens without logging in; exists is false if the file was deleted
  or moved by other means than this API, and then the link doesn't open.

POST /api/public
: {path}: makes a file of Arquivos, in files/, public, and answers as one of GET /api/public. A file
  already public keeps its link. Memory is never public: paths outside files/ are refused, as are
  names that look like a secret's (.env, *.key, *.pem, id_*). Anyone with the link sees the
  file; an HTML page is downloaded, not opened. Deleting or moving the file through this API, or
  deleting it with fs_delete, takes its link away; a new file at the same path isn't public.

DELETE /api/public/{token}
: Stops sharing: the link no longer opens.

GET /api/agents/{slug}/memory
: What of the files goes in the agent's prompt, and the memories plugged into it: {cards: [{folder,
  writable}], files: [{path, card, writable, exists, chars, tokens}], tokens}. The files are the
  covers of each card (card is its folder): its MEMORY.md, and its SOUL.md and IDENTITY.md if it has
  them; and the index of the skills (files/skills/). An agent with no memory plugged has only the
  skills. chars counts what goes
  in, which is cut at 20000 characters per file; tokens is an estimate, one for each 4 characters,
  and the tokens of the whole are their sum. The rest of the prompt (the agent's rules and prompt,
  what Nexus says, the tools, the conversation) isn't counted here.

PUT /api/agents/{slug}/cards
: {cards: [{folder, writable}]}: the memories plugged into the agent, all of them, in order, up to
  30, or none; it answers as GET /api/agents/{slug}/memory. A memory card is a folder of memory/, of
  no agent, and its SOUL.md (who the agent is), IDENTITY.md (its name and style) and MEMORY.md (what
  it must always remember) are its cover: they go in the prompt of every agent it is plugged into,
  and the agent is told when someone else changes them, or when it is unplugged. The rest of the folder the agent reads and searches with
  the fs tools when it needs to. writable lets the agent write in the folder; without it the agent
  only reads it, and its writes there are refused (the fs tools and the files routes). A folder with
  no MEMORY.md gets one. An
  agent that plugs memories into another waits for a person to approve. The same folder may be
  plugged into many agents.

POST /api/agents/{slug}/new-session
: The agent's next turn starts a new session: it forgets the conversation, not its files. A turn
  that is going ends, and its events go to the new session.

DELETE /api/agents/{slug}/wake
: Cancels the wake-up the agent set; 404 if it has none.

GET /api/agents/{slug}/turns
: The agent's latest 30 turns, the newest first.

GET /api/turns/{id}/messages
: {turn, messages, more}: the turn's journal, in order, 200 at a time. Each message has at
  ("<session>:<seq>": give it as the query after for what follows), created_at, message (as the model
  got or wrote it: role, content, tool_calls or tool_call_id), and for a model's answer or a tool's
  result took_ms, and for an answer tokens_in, tokens_out and tokens_cached, as the provider counts.

POST /api/agents/{slug}/turn/stop
: Asks the agent's turn to stop. It does between two steps: its events are done, with the reason,
  and the session is told. 409 if it has none.

POST /api/agents/{slug}/turn/continue
: A turn that waits for its provider tries again now. 409 if none waits.

## Profiles

Everyone has a profile, under a handle: each agent (its slug) and each person (made from the first
name). A profile's mark is drawn from its handle, in a colour its handle gives, unless it chose.

GET /api/profiles
: Each with handle, kind (person or agent), name, bio, color (0 to 7, or null for the one its handle
  gives), mark (what its mark is drawn from, or "" for its handle), photo (the path, in the
  files, of the photo it shows instead of its mark, or "") and language (en or pt-BR): what the web
  app shows a person in, and what an agent writes in, as Nexus tells it at every call. The first
  person's is also the one Nexus writes its own sentences in: notices, and the what of approvals.

PUT /api/profiles/{handle}
: {bio, color, mark, name, photo, language}: what the profile shows of itself. language, if given,
  is en or pt-BR; not giving it keeps the one there is. bio has up to 500 characters;
  bio, color and mark are replaced by what is given. name, if given, is its new name, of up to 80
  characters: an agent's is also the name it has everywhere. photo, if given, is the path of an
  image in the files (JPEG, PNG, GIF or WebP) to make its photo from, as one that web_fetch saved
  or that arrived on WhatsApp: Nexus keeps the middle of it, square, at 256 pixels, as a new file in
  files/perfis/, and answers with that file's path in photo; "" takes the photo away, and not giving it keeps the
  one there is. A person changes any profile; an agent, all of its own and only its own.

## Tasks

Work that someone asked of a profile, a person's or an agent's. A task has id (shown as T-<id>),
title, body (what is wanted, and how to know it is done), status (todo, doing, waiting or done),
waiting_for (who or what, while it waits), owner (the handle of who does it), requester (the
handle of who asked), result (what came of it), position (its place in its column, the lowest
first), created_at, updated_at and done_at.

An agent is told about its tasks with events directed to it: task.<agent>.new when a task becomes
its, task.<agent>.changed when someone else changes one, task.<agent>.note when someone else says
something about one it owns or asked for, and task.<agent>.done when a task it asked for is done.
Their context has the task: {task: "T-<id>", title, body, status, owner, requester, by, and
waiting_for, result and note if any}. People are not told with events: they have the board.

GET /api/tasks
: Up to 500 tasks, by column and place; those done in the last 30 days only, the newest first.
  Query: owner (a handle), status, q (words that the task or its notes have, or its number, like
  T-12): with q, tasks done long ago come too, and the latest to change is first.

POST /api/tasks
: {title, body, owner, status, waiting_for}. owner is the caller if empty, and status todo. A task
  that waits says what for. The requester is the caller: an agent, the person logged in, or for an
  API token the first person.

GET /api/tasks/{id}
: {task, notes}: the task and what was said about it, each note with id, author, text and
  created_at. id may be given as T-<id>.

PUT /api/tasks/{id}
: {title, body, owner, status, waiting_for, result, position}: those given change. A task that
  changes column goes to its end, unless position says where.

DELETE /api/tasks/{id}

POST /api/tasks/{id}/notes
: {text}: says something about the task, as the caller. Up to 10,000 characters.

## Questions

What someone needs of someone else to go on: a doubt, a choice, an approval. A question has id (shown
as Q-<id>), title, asker (the handle of who opened it) and asked (of who is asked), each a person or
an agent, status (waiting, resolved or cancelled), waiting_for (the handle of who speaks next, while
it waits), task_id (the task it is about, or null), closed_by, created_at, updated_at and closed_at.
It has a conversation of its own: messages with id, author, text, files ([{file, name, file_type,
file_size, transcript}]), options (answers ready to be chosen) and created_at.

A task whose owner opens a question about it waits for the question, and goes back to doing when the
question closes. A question asked by someone else doesn't hold it.

An agent is told of what others do in its questions with events directed to it: question.<agent>.new,
question.<agent>.said, question.<agent>.resolved and question.<agent>.cancelled. Their context is
{question: "Q-<id>", title, status, asker, asked, by, text, files, options, task, earlier (what was
said before) and next (how to go on)}. For a person the same types have the person's handle, with
no task, earlier nor next, and are not directed to anyone: their devices notify it.

GET /api/questions
: Up to 500 questions, those that wait first and in each part the latest to change first, each with
  last_author, last_text and last_files: the last thing said. Closed ones come for 30 days. Query:
  status, task (like T-12), q (words that it or its messages have, or its number, like Q-12): with
  task or q, those closed long ago come too.

POST /api/questions
: {title, text, to, options, task, files}: asks, as the caller. to is a handle; an agent may leave it
  empty, for the person its turn is about. options are up to 6 answers of up to 60 characters, and
  files [{file}], paths in the files. It answers as GET /api/questions/{id}.

GET /api/questions/{id}
: {question, messages, task}. id may be given as Q-<id>.

POST /api/questions/{id}/messages
: {text, files, options}: says something in it, and it waits for the other one. In a closed one, what
  a person says opens it again; an agent gets 409. An agent speaks only in the questions it is in.

POST /api/questions/{id}/close
: {status, text, files}: status is resolved or cancelled, and text a last word, if any. An agent
  closes only those it opened; a person, any. 409 if it is closed.

## Providers

The accounts of model providers that engines use. Their keys are never shown.

GET /api/provider-kinds
: The kinds there are: kind, name, need_key, auth and engines (the names of the kinds of engine
  that run on it). auth is "token", a key of an API, or "subscription", a person's plan (the kind
  claude: a Claude plan, by the token that the command "claude setup-token" gives), which only the
  engine made for it uses: Nexus's own engine never gets it, since calling an API with a plan's
  token is what its owner forbids. The kind openai is OpenAI's API by a key, which only the Codex
  engine uses: Codex calls it itself. sign_in is true for a plan that has no key and is signed in
  to instead, and sign_in_with says whose account (Claude's too, which is signed in to besides its token): the kind chatgpt, a ChatGPT plan, which only Codex
  runs on (ChatGPT), and the kind gemini, a Google AI plan (Pro, Ultra), which only Antigravity runs
  on (Google): see POST /api/providers/{slug}/login.

GET /api/providers
: Each with slug, kind, name and connected (whether it has a key).

POST /api/providers
: {slug, kind, name, api_key}.

PUT /api/providers/{slug}
: {name, api_key}: an empty api_key keeps the old one.

DELETE /api/providers/{slug}
: Also when engines use it: they are unplugged (provider_slug null), and their agents wait until
  each engine is on another provider. The sessions that used it close.

GET /api/providers/{slug}/models
: The models of the provider: id and name. For a subscription, the names Claude Code takes for the
  newest of each family (opus, sonnet, haiku), since Nexus calls nobody with a plan's token; an
  engine may name any other model by its id. For openai and chatgpt, the models that the motor's
  Codex lists; for gemini, the ones the signed-in plan offers, as agy says (502 before a sign-in).

POST /api/providers/{slug}/login
: For a provider with sign_in_with: starts signing its plan in, and answers {url, code, paste}. For
  chatgpt, url is a page of OpenAI's, where a person signs in to the account and types the code,
  which lasts 15 minutes: Codex's own sign-in by a code ("codex login --device-auth"). The account
  must allow sign-in by a device code (in ChatGPT's security settings). For gemini, code is "" and
  paste is true: url is a page of Google's, where a person signs in to the account and gets a code,
  which they paste back with POST /api/providers/{slug}/login/code: agy's own sign-in from a
  terminal ("agy acp --login"). Either is run in the motor: what proves the sign-in is kept there,
  in the provider's own folder, and never reaches Nexus. For claude, which has a token already, this
  is the account besides it, as gemini's goes ("claude auth login"): it only serves for Nexus to show
  how much of the plan is used (GET /api/usage), which the token may not see, and no agent runs on it.

POST /api/providers/{slug}/login/code
: {code}: for a sign-in with paste, the code that Google's page ended on, or that page's address.
  It waits for agy to take it, and answers as GET does; 502 if agy didn't take it (no sign-in under
  way, or a wrong code), and the sign-in has to be started again.

GET /api/providers/{slug}/login
: {signed_in, status (in the engine's own words), signing (a sign-in was started and waits for the
  person)}, as the motor says now. For one with sign_in, it also sets the provider's connected to that.

DELETE /api/providers/{slug}/login
: Signs the plan out: Codex, or agy, forgets it. Deleting the provider does the same.

## Usage

GET /api/usage
: What the agents spent of the models since the start of today, or, with ?days=7, of the last days (up
  to 31, today counted): {since, agents, limits}. agents has a line for each agent, provider and model: {agent,
  provider, model, turns, calls (to the model), read, cached, written}, in tokens; cached is the part
  of read that came from the provider's cache, which costs a tenth or less of the rest. limits is
  what each subscription said last of its limits: {provider_slug, name (five_hour, seven_day, of one
  model: seven_day_opus, model:<its name>, or of another length: minutes:<n>), used (0 to 1, or null
  if it wasn't told), status (allowed, allowed_warning, rejected, or empty), resets_at, seen_at}.
  plans are the subscriptions that tell how much of them is used, to who signed in to their account
  (a Claude plan's, and a ChatGPT plan's): {provider_slug, signed_in, account (its email), asking,
  error (why the last time failed, or empty), asked_at}. This route has the ones that weren't asked in
  the last 5 minutes asked, and doesn't wait: asking is true meanwhile, and the next answer has their
  limits. No model is called for it. Google shows its plan's only in its own app.

## Engines

What makes agents think: a loop that reads what arrives, calls a model and runs its tools. An
engine is set up once and serves the agents connected to it, so the model of several agents
changes in one place, and an agent changes engines and stays itself. There are five kinds. The
ones that run in the motor are the newest version of each that there was when the motor was built:

- nexus: Nexus's own loop, which runs on any provider of auth "token", and never on a subscription.
- claude: the Claude Agent SDK, which is Claude Code as an engine. It runs on a Claude subscription
  or on a provider of kind anthropic, with Claude's models only: its maker supports no other model
  through it, so Nexus offers none. It runs apart from Nexus, in the motor (deploy/motor), and only
  where one is set up. The agent has the same tools of Nexus (as mcp__nexus__<name>), but fs_look.
  The SDK keeps the conversation and sums it up by itself. An agent with no environment has only
  Nexus's tools. An agent that works in an environment has Claude Code itself there, started over
  SSH in its folder, with the Claude Code tools that work on that machine (Bash, Read, Edit, Write, Glob,
  Grep, NotebookEdit) and its web search, and none that Nexus has itself (no page fetching, subagents,
  list of its own or skills of its own); a command that opens, installs or looks for a browser of that
  machine's own (Playwright, Puppeteer, Selenium, Chrome, Chromium, Firefox) is refused and the model
  is told to use Nexus's browser, though `playwright test` runs a project's own tests. These tools no
  approval of Nexus covers; that environment needs Claude Code installed, of the motor's version or
  newer, and keeps the conversation in ~/.claude. A turn's page shows what the model said and
  called, without its reasoning, and of each result of Claude Code's own tools the first and the
  last 10000 characters. Moving an agent between an engine of kind nexus and one of kind claude
  starts a new session: its files stay. A turn interrupted by a restart of Nexus goes on later, and
  a call that was under way may then be made again.

- codex: OpenAI's Codex, by its own SDK, which runs the codex command. It runs on a provider of
  kind openai (OpenAI's API by a key) or chatgpt (a ChatGPT plan that Codex itself is signed in
  to), in the motor too, and only where one is set up with it.
  The agent has the same tools of Nexus (as mcp__nexus__<name>), but fs_look, and none of Codex's
  own: no shell, no patches and no web search of its own. So an agent that works in an environment
  works there with Nexus's ssh tools, as on Nexus's own engine, and Codex itself stays in the
  motor. Codex keeps the conversation, on the motor's disk, and sums it up by itself. It reads
  what arrives in the middle of its work only when it ends what it is at. A turn's page shows what
  the model said and called, without its reasoning; the tokens of what it did between two things
  it was told are counted with the last message of that stretch. The models are the ones that
  version of Codex lists, which is not what the account may use: one it may not use fails at the
  first turn. Moving an agent to or from an engine of kind codex starts a new session.

- opencode: OpenCode, the open agent, by its own SDK, in the motor too, and only where one is set
  up with it. It runs on the providers with a key that the kind nexus runs on, but the fake one
  (Anthropic's API, and those that speak as OpenAI's chat completions do), and never on a
  subscription: OpenCode itself calls the provider, with the key, which it keeps only while the
  turn lasts. The agent has the same tools of Nexus, by their own names, but fs_look, and none of
  OpenCode's own: no shell, no patches, no web, no subagents. So an agent that works in an
  environment works there with Nexus's ssh tools. What the model is told before anything is
  Nexus's text alone, and nothing of that machine's files reaches it. OpenCode keeps the
  conversation, in a database for each agent on the motor's disk, and sums it up by itself. What
  arrives in the middle of its work is read at the model's next step. On Anthropic's API the model
  must be one that version of OpenCode knows. A turn's page shows what the model said and called,
  without its reasoning. Moving an agent to or from an engine of kind opencode starts a new
  session.

- antigravity: Google's Antigravity, its agy command unchanged, run in the motor as an ACP server
  (agy acp), and only where one is set up with it. It runs on a provider of kind gemini, a Google
  AI plan that agy itself is signed in to: calling the unchanged agy from another harness is what
  its terms allow, for the plan's owner alone, never shared by several people; and the plan's
  limits are the same as its owner's own use of Antigravity. The agent has the same tools of Nexus
  (as mcp__nexus__<name>), but fs_look, and none of agy's own: its settings in the motor deny it
  that machine's files, commands and the web, and Nexus refuses any permission it asks for. So an
  agent that works in an environment works there with Nexus's ssh tools. What Nexus says goes after
  agy's own instructions, which it lets only add to. agy keeps the conversation, on the motor's
  disk, and sums it up by itself. The models are the ones the signed-in plan offers; effort is
  agy's thinking level. A turn's page shows what the model said and called, without its reasoning.
  Moving an agent to or from an engine of kind antigravity starts a new session.

GET /api/engine-kinds
: The kinds there are: kind, name, providers (the kinds of provider an engine of that kind may
  use: an engine with a provider of another kind is refused), ready (whether one can run here now)
  note (what it runs on, like the versions of the SDK and of Claude Code, or why it can't) and
  installs: what an engine of that kind needs installed in the environment of an agent that works
  in one, like "Claude Code 2.1.346", or "" for a kind that needs nothing there (see POST
  /api/environments/{slug}/engines/{kind}).

GET /api/engines
: Each with slug, kind, name, provider_slug, model, effort, summary_at, instructions and agents
  (the slugs of the agents on it).

POST /api/engines
: {slug, kind, name, provider_slug, model, effort, summary_at, instructions}. effort is "" for the model's
  default, or low, medium, high, xhigh or max. summary_at is how many tokens a conversation has when
  Nexus has the agent sum it up and go on in a new session with the summary: 0 for Nexus's own
  number, which is 150000, or from 20000 to 2000000. The tokens are those the provider counted at
  the last call to the model, plus an estimate of what came after it. When a turn starts, two thirds
  of the number are enough; a conversation that the model refuses for its size is summed up at once.
  For the kind claude, summary_at is 0, and model is one the provider lists or any id of a Claude
  model. For the kind codex, summary_at is 0, and effort may also be minimal. For the kinds
  opencode and antigravity, summary_at is 0. instructions (up to 50000 characters) are what the engine is told
  before anything, in the place of its maker's own, and before what Nexus says (the preamble, the
  agent's rules and files); "" keeps the maker's. For the kind claude they replace Claude Code's
  own system prompt; for codex, Codex's own instructions; for opencode and nexus, which have none
  of their maker's here, they come first; for antigravity, which lets only add to its own, they
  come after agy's and before Nexus's. They count from each agent's next call to the model.

PUT /api/engines/{slug}
: {name, provider_slug, model, effort, summary_at, instructions}, all of them: the slug and the kind don't
  change. It counts for every agent on the engine, at each one's next turn, in the same session; a
  turn that waits for its provider goes on at once if the provider or model changed. An empty
  provider_slug unplugs the engine: it has no provider (null), and its agents wait, with what comes
  for them, until it has one again. POST needs a provider.

DELETE /api/engines/{slug}
: Also when agents are on it: they are unplugged (engine_slug null), and wait until they are on
  another engine.

## Crons

A cron creates an event of its type at set times, for the agents and sentinels that listen to it.
Its events come from cron:<slug>.

GET /api/crons
: Each with slug, name, description (the content of its events), expression, event_type, enabled,
  last_run_at and next_run_at.

POST /api/crons
: {slug, name, description, expression, event_type}. expression has 5 fields: minute, hour, day,
  month and day of the week, in the server's time zone (TZ); 0 9 * * 1-5 is weekdays at 9.

PUT /api/crons/{slug}
: {name, description, expression, event_type, enabled}.

DELETE /api/crons/{slug}

POST /api/crons/{slug}/run
: Creates its event now.

## Sentinels

A sentinel is a script, run by Deno for each event of the types it listens to. It gets
{event, last, secrets}: the event, its last output (null at first) and the secrets chosen for it, each
named as wallet/KEY, which it reads as secrets.KEY.
What it returns is its output: a text, or JSON for anything else; nothing is "". It creates an
event of its event_type with the output every time there is one (fires "output") or when it
differs from the last (fires "change", where the first output is only kept). A script reaches only
the internet: not the disk, the environment or the local network, where Nexus keeps its keys and
its database. Scripts run in a sandbox of their own (`nexus sentinel-host`, in its own container,
found with NEXUS_SENTINEL_URL), where nothing of Nexus's is. It may import npm:package@1. A run stops after 1 minute, has 256 MB of memory, and
returns up to 1 MB; what it prints is kept up to 16 KB. One that fails is tried again after 1 and 2
minutes, and then the event is pending for it.

GET /api/sentinels
: Each with slug, name, description, code, fires, event_type, secrets, event_types (that it listens
  to), enabled, last_output, last_run_at, last_error and last_log (what it printed).

POST /api/sentinels
: {slug, name, description, code, fires, event_type, secrets, event_types}. An empty event_type is
  sentinel.<slug>. A script looks like:
  export default async function ({ event, last, secrets }) { return "..." }

PUT /api/sentinels/{slug}
: {name, description, code, fires, event_type, secrets, event_types, enabled}.

DELETE /api/sentinels/{slug}

DELETE /api/sentinels/{slug}/state
: Forgets the last output: the next one is only kept.

POST /api/sentinels/test
: {code, secrets, slug (optional, for its last output)}: runs the code for a test event and answers
  {output, log, error}. It keeps nothing and creates no event. In what a script returns or prints,
  here and when a sentinel runs, the value of a secret (of 6 characters or more) comes as
  [secret KEY].

## Environments

Where agents work: a Linux that Nexus reaches by SSH. An agent's tools call it a connection, or an
SSH server. There is one kind, ssh. Secrets are never shown. An agent may use the environments it
was given (agents, or all_agents) and the one it works in (see environment_slug in Agents), where
its commands start in its folder.

GET /api/environments
: Each with slug, kind, name, enabled, config, info, agents (who may use it), all_agents and
  homes: the agents that work there, each {agent, dir}, dir being the folder its commands start in
  ("" for the home).

POST /api/environments
: {slug, kind, name, config, secret, agents, all_agents}. For ssh, config is {host, port, user,
  auth}: auth "password", with the password as secret, or "key", where an empty secret makes
  Nexus create a key, whose public key is in info.public_key.

PUT /api/environments/{slug}
: {name, config, secret, agents, all_agents, enabled}. An empty secret keeps the old one; a
  password must be given again when the host or port changes. For ssh, config.forget_host_key trusts
  the server's key again from the next connection.

DELETE /api/environments/{slug}

POST /api/environments/{slug}/test
: Connects, and answers {ok, result, engines}. engines is what each engine that runs inside an
  environment finds on that machine: {kind, name, has, needs, ok}. Today that is the kind claude,
  whose agents need Claude Code there to work in it: has is like "Claude Code 2.1.346", or "" if
  there is none, needs is the version the motor carries, and ok is whether what is there is that
  one or newer. It is [] where no such engine is set up.

GET /api/environments/{slug}/usage
: What the machine uses, read over SSH when it is asked, at most every 4 seconds: {at, now, history}.
  now is {host, system, kernel, uptime (seconds), cpus, cpu (percent of all of them), load (of 1, 5
  and 15 minutes), memory, memory_of, swap, swap_of, disks ([{mount, used, of}]: the root, and the
  home if it is on another disk), processes ([{name, count, memory}]: the programs that take the most
  memory)}, in bytes. history has the last 180 readings, {at (unix seconds), cpu, memory}, since Nexus
  started: nothing is read while nobody asks. An environment that is off is a 409, and one that
  doesn't answer, or is no Linux, a 502.

POST /api/environments/{slug}/engines/{kind}
: Installs on the machine what an engine of that kind needs to run there. For claude, the Claude
  Code of the version the motor carries, with Anthropic's own installer (curl -fsSL
  https://claude.ai/install.sh | bash -s <version>), for the user of the connection, in its home:
  the machine needs curl, bash and the internet. It takes a minute or two, and answers {ok, result
  (the end of what the installer said), engines (as in the test)}. Asked again, it updates what is
  there. An engine of kind nexus runs in Nexus and needs nothing there: that is a 400. Nexus never
  installs anything by itself.

## Browsers

Real Chromes that agents drive and people watch and drive, each with its own saved data, so its
logins stay between uses. They run in a container apart from Nexus, and reach the internet but not
the local network. Each has up to 8 tabs; one closes by itself after
its idle_minutes without use (while someone watches it, or a window shows it, after an hour at
least), unless an agent's request waits in it, or it has keep_open, which also makes Nexus open it
again whenever it finds it closed.

Several agents and people use a browser at once, each in a tab of theirs, with the same logins: who
signs out of an account signs everyone out. A tab has one driver at a time: an agent drives by
acting, and a person takes the tab at once by acting on it, from an agent or from another person,
while the others go on. An agent that
has no tab yet gets the last one used, if no agent worked in it, or else a new one; a tab is its
while it acts there, and nobody's 2 minutes after. A window that a page opens belongs to who was on
that page. What a person types is never recorded. Events about a browser have the source browser:<slug>:
browser.<slug>.returned (a person is done; the page isn't in it, since it may show what they typed), .declined (they declined what
an agent asked), .unanswered (nobody answered a request in 24 hours) and .crashed (it stopped by
itself), directed to the agent they are for. An agent asks with the tool browser_ask, which also
creates browser.<slug>.help.

A watcher is a script that runs in the pages of a site, in a browser, and tells Nexus when
something happens there, so that nobody has to look again and again: a notification that came, a
number that changed. It is JavaScript that calls nexus.emit(data), with any data that goes in
JSON, up to 4,000 characters; each call becomes an event browser.<slug>.watch.<watcher>, with the
source browser:<slug> and the context {browser, watcher, url, title, data}, for who subscribes
to it and for the watcher's agents. With only_changes, which is the default, a call that tells the
same as the last one makes no event, and neither does the first one, which only says where things
start: so `setInterval(() => nexus.emit(document.title), 5000)` is a whole watcher, of a page
whose title tells of what is new. The script runs each time a page of the site of its url loads,
apart from the page's own scripts, as a browser extension's does: it sees and changes the page, but
shares no variables with it, and the page can't call nexus.emit. Nexus keeps a tab on that url
while the browser is open, and a watcher only runs while it is: give the browser keep_open. An
error in the script, and events past max_per_hour, which are left out, are told in last_error;
an error inside a timer or a listener isn't seen, so catch your own.

A browser with notifications lets its sites show notifications without asking, and each one becomes
an event browser.<slug>.notification, with the source browser:<slug> and the context {browser, from,
site, url, title, body, tag}, for who subscribes to it. from is "service worker" for the ones a
site's service worker shows, as a push that comes with no tab of the site open (Chrome tells
these itself, and keeps them for Nexus while it is away; the browser must be open, so give it
keep_open), or "page" for the ones a page shows while it is open, which a few lines that Nexus puts
in each page tell. Past 60 in an hour, the rest are left out until the hour passes. Without
notifications, no site may show one. Turning it on or off opens the browser again, if it is open.

GET /api/browsers
: {browsers, host, setup, max_tabs}. Any number may be open, while the host has memory: from 90% of
  its limit, no other opens until one closes. Each browser has slug, name, description (for
  agents: what it is for), enabled, agents (who may use it), all_agents, idle_minutes, tabs (the
  addresses it had when it last closed), memory and disk (bytes), requests (what agents asked a
  person to do in it and wait for: [{id, agent_slug, reason, created_at, tab (0 if it isn't open)}])
  and state, null if it is closed: {open, viewers, tabs: [{n, url, title, current, loading, width,
  height, mobile, driver ("", user:<handle> or agent:<slug>), agent (the last one that worked in it), waiting
  (the agent that is told when the person gives it back), request (the id of the one that waits in
  it), dialog, cursor, taps (the clicks of people that ended in it), field (whether the last one left
  the page waiting for text)}]}. owners is whose each tab was, as Nexus keeps it for when it restarts. Each also has keep_open, notifications and watchers: [{slug, name, url, script, agents,
  only_changes, max_per_hour, enabled, last_payload (what it last told), last_event_at,
  last_error}]. host
  is how the browsers' container is: {chrome (its version), sandbox (whether Chrome's own sandbox
  runs there), memory, memory_limit, disk_free}, or null if it doesn't answer. setup is false when
  Nexus has no browsers' container.

POST /api/browsers
: {slug, name, description, agents, all_agents, idle_minutes (15 if not given), keep_open,
  notifications, from}. With from, the slug of another browser, the new one is a copy of what that
  one saved: its logins and the tabs it had, not its watchers. If from is open, it closes for the
  copy and opens again. Some sites don't take the same login in two places and ask for it again in
  one of them. A slug never changes: to give a browser another one, copy it and delete the old.

PUT /api/browsers/{slug}
: {name, description, agents, all_agents, idle_minutes, keep_open, notifications, enabled}. Turned
  off, it closes.

POST /api/browsers/{slug}/watchers
: {slug, name, url, script, agents, only_changes (true if not given), max_per_hour (20 if not
  given, up to 600)}. An agent may give watchers to the browsers it was given. A script that isn't
  JavaScript is refused, when a browser is open to check it. The pages of the site are loaded again.

PUT /api/browsers/{slug}/watchers/{watcher}
: {name, url, script, agents, only_changes, max_per_hour, enabled}. A script or a url that changes
  starts over: what it last told is forgotten.

DELETE /api/browsers/{slug}/watchers/{watcher}

DELETE /api/browsers/{slug}
: Deletes the browser and what it saved: its logins are lost.

DELETE /api/browsers/{slug}/data
: Deletes what it saved, its logins above all, and keeps the browser.

POST /api/browsers/{slug}/start
: Opens it, with the tabs it had. Answers its state.

POST /api/browsers/{slug}/stop
: Closes it. Its logins are kept.

POST /api/browsers/{slug}/act
: Does in it what the agents' browser tools do, and answers {text}: the page as text, with what
  can be acted on numbered, like [7] button "Entrar". {action, ...}: open {url (or back, forward,
  reload), new_tab}; read {start, wait_for, tab}; click {ref, double}; type {ref, text, enter};
  key {key, times}; mouse {strokes, button, double}, for what has no number: each stroke is a list
  of numbers x1, y1, x2, y2, ... in pixels of the page's picture, one point to click there and more
  to press at the first, go through the others and let go at the last (a line drawn, a drag), up to
  60 strokes and 4000 points, with button left, right or none (only going over the points);
  size {width, height, mobile}, which gives the current tab's page another size,
  as 390 by 844 with mobile for a phone, and loads it again; upload {ref, field, file}, which puts a
  file of the files (up to 300 MB) in a file field and says which got it: ref is the field, or the
  button that chooses the file, which is clicked, and the field is the one the page opens; without
  ref it is the one file field of the page, even a hidden one, or, when there are several, the one
  that field says, from 1; close {tab; without it, the whole browser}. ref is a number of the last page
  you got. It acts in the caller's own tab, and read with tab goes to another. An agent may act only
  in a browser it was given, and gets 409 while a person or another agent uses that tab; it closes
  the whole browser only when nobody else is in it. As a person, it takes the tab.

POST /api/browsers/{slug}/go
: For a person at the page: {url, new_tab} opens an address in the last tab they used, without
  waiting for the page; url
  "new" opens a new tab with no page, as Chrome's +.

GET /api/browsers/{slug}/screenshot
: A JPEG of the caller's tab, or of the last one used, at its page's size. ?tab=<n> is that tab: of
  one nobody uses it is the last picture taken, if there is one.

GET /api/browsers/{slug}/downloads/{n}
: A file that a page downloaded, to keep: n is its number, from downloads in the browser's state,
  [{n, name, size, got (bytes that came), state (coming, ready, failed), tab (0 if it is gone), at}],
  the newest first and up to 20. One that is coming is waited for, up to a minute. They are kept for 6
  hours, up to 300 MB each and 2 GB for a browser, and are gone when it closes.

POST /api/browsers/{slug}/downloads/{n}
: {file}. Puts it in the files, as the agents' browser_download does, and answers {text}. file is a
  path, whose file it replaces, or a folder ending in /, where it keeps its name and replaces none. n
  0 is the caller's last one that didn't go to the files yet.

POST /api/browsers/{slug}/take
: {tab}, or the last one used. The person calling drives that tab from now on. Only for people. It is given back by itself 15 to 45
  seconds after the person stops watching the tab, and after 2 minutes of doing nothing in
  it while watching, unless an agent's request for help is open.

POST /api/browsers/{slug}/give
: {tab, note}; without tab, every one they drive. The person is done: the agent that asked for the
  tab, or that was driving when the
  person took it, gets browser.<slug>.returned with the note, what the person did in kinds and
  counts, and the tab's number. An open request in it is closed as done. Only for people.

GET /api/browsers/{slug}/actions
: What was done in it, the newest 100 first: {id, at, actor (agent:<slug>, user:<handle> or nexus; user
  alone, before it was kept which person), kind,
  url, detail}. Query: before (an id, to go on). Never what was typed. Kept for 30 days.

GET /api/browser-memory
: How much memory the browsers used, sampled every 2 minutes and kept for 7 days: {step (seconds
  between points), limit (the container's, 0 if unknown), container: [[unix seconds, bytes]],
  browsers: {slug: [[unix seconds, bytes]]}}, the oldest first. A closed browser has no points,
  so a gap longer than step is a time it was closed. Query: hours (1 to 168, 24 by default); a
  point is the highest of its stretch when the hours hold more than 360 samples.

GET /api/browser-requests
: What agents asked people to do in browsers. Query: status (open, done, declined, expired).

POST /api/browser-requests/{id}/done
: {note}. A person did what was asked: the agent gets browser.<slug>.returned. Only for people.

POST /api/browser-requests/{id}/decline
: {note}. A person won't do it: the agent gets browser.<slug>.declined. Only for people.

GET /ws/browsers/{slug}
: A WebSocket, for people: a tab of the browser live, ?tab=<n> or the last one used, and then the
  one they go to with {t: "tab", n}, which takes it from nobody. Binary messages are its picture,
  sent when the page paints: JPEGs or, with ?video=1, frames of H.264 as those of GET
  /ws/phones/{slug}. Where the video can't be made, JPEGs come to all: a JPEG never starts with 0 or
  1. Text messages are its state, as in GET /api/browsers, or {error}. It takes what the person
  does, as JSON: {t: "mouse", type (mousePressed, mouseReleased, mouseMoved, mouseWheel), x, y,
  button, buttons, clicks, mods, dx, dy}, {t: "key", type (keyDown, keyUp), key, code, vk, mods},
  {t: "text", text} (typed or pasted text), {t: "nav", url (or back, forward, reload)}, {t: "tab",
  n}, {t: "closetab", n}, {t: "size", w, h, mobile} and {t: "dialog", accept, text}. Coordinates
  are pixels of the picture, which has the size of the tab's page:
  1280x800 unless it was given another.

## Phones

Real Androids (redroid, Android 15) that agents drive and people watch and touch. Each is a
container, nexus-phone-<slug>, on an SSH environment, with a volume of the same name where its apps,
logins and files stay. Nexus talks to it with adb on that server, where its port is only on the
loopback: the server needs Docker, adb and the kernel's binder module. The first phone of a server
downloads Android, and builds there the image phones run, nexus-phone, which also runs apps made only
for ARM. A phone uses up to 4 GB of its server's memory while on, and stops by itself
after 30 minutes with nobody acting in it or watching it. There is no Play Store: apps come from
APKs. Typing with act takes only ASCII. Whoever acted last is its driver, until they do nothing for 2
minutes; a person, until they give it back too, or stop watching it. An agent gets 409 while a person
is, and, when they are done, an event phone.<slug>.returned.

GET /api/phones
: {phones, image (the Android a new phone runs), memory}. Each phone has slug, name, description
  (for agents: what it is for), environment, port (of its adb, on that server), width, height, dpi,
  enabled, agents (who may use it), all_agents and state: {running, booting, driver ("",
  user:<handle> or agent:<slug>), waiting (the agent that waits for the person to give it back), viewers}.

POST /api/phones
: {slug, name, description, environment (an SSH environment's slug), width (720 if not given),
  height (1440), dpi (320), agents, all_agents}. It doesn't start: the first action does. The
  screen's size never changes.

PUT /api/phones/{slug}
: {name, description, agents, all_agents, enabled}. Turned off, it stops. An agent that changes
  who may use it waits for a person's approval.

DELETE /api/phones/{slug}
: Deletes the phone, its container and its volume: its apps and logins are lost. An agent waits
  for a person's approval.

POST /api/phones/{slug}/start
: Starts it, making its container the first time, and waits for Android, up to 3 minutes. Answers
  its state.

POST /api/phones/{slug}/stop
: Stops it. What it has is kept.

POST /api/phones/{slug}/act
: Does in it what the agents' phone tools do, starting it if it is stopped, and answers {text}: the
  screen as text, with what can be touched numbered, like [3] button "OK". {action, ...}: read;
  tap {ref, or x and y; long, double}; type {ref (the field, whose text it replaces; optional),
  text, enter}; swipe {direction (up, down, left, right), or x, y, x2, y2; ms}; key {key (back,
  home, recents, enter, delete, tab, escape, space, up, down, left, right, power, volume_up,
  volume_down, menu, search, or a KEYCODE_ name), times}; open {app (a package) or url}; apps (the
  packages that open from the launcher); install {file (an APK of the files, up to 20 MB) or url
  (an APK's address, downloaded by the phone's server)}. ref is a number of the last screen read.
  An agent may act only in a phone it was given.

POST /api/phones/{slug}/take
: Makes the person the driver, as touching it does. Only for people. Answers its state.

POST /api/phones/{slug}/give
: The person is done: an agent may use it, and the one that waits is told. Only for people. Answers
  its state.

GET /api/phones/{slug}/screenshot
: A PNG of the screen. 409 if it is stopped.

GET /ws/phones/{slug}
: A WebSocket, for people: the phone live. Text messages are its state, as in GET /api/phones, or
  {error}. Binary ones are its screen, sent when it changes: PNGs or, with ?video=1, frames of
  H.264 with start codes, each with a byte in front, 1 for a whole frame, which starts with what a
  decoder needs, and 0 for one that says only what changed. A phone that can't be filmed sends PNGs
  to all: a PNG never starts with 0 or 1. It takes what the person does, as JSON, in pixels of the
  screen: {t: "tap", x, y}, {t: "long", x, y}, {t: "swipe", x, y, x2, y2, ms}, {t: "key", key} and
  {t: "text", text}, which takes any text while the phone is filmed, and ASCII if not. While it is
  filmed, a finger can also be followed: {t: "down", x, y, w, h}, then "move" and at last "up" or
  "cancel", with w and h the size of the picture it is on. Doing something makes the person the
  driver.

## Canvas

The web app is one endless canvas that everyone shares. On it are windows, each showing a thing of
Nexus by its path: /agents/{slug}, /browsers/{slug} and /phones/{slug} (live), /environments/{slug}
(what its machine uses), /control (all of them, to turn on and off), /chat, /now, /tasks, /questions, /files,
/events and /map. What is set, like /engines, opens in the settings, over it. There are notes of text too, and areas: a named, colored ground
behind the rest. Each is at x and y, w wide and h high, in the canvas's units (at zoom 1, pixels). z
is the order in which windows and notes cover each other: the highest is in front. What has its
middle in an area is of it, and so is a smaller area whole in it. People see who else has it open and where each one's mouse is. An agent may
see it only if it was given, and change it only if it was given that too.

GET /api/canvas
: {items, agents, people}. Each item has id, kind (window, note or area), path (of a window), text and
  color (of a note; the text of an area is its name), x, y, w, h, z, pinned (it stays where it is,
  with its size), fit (a window as high as what it shows, up to 6000), created_by, updated_by (a
  person's handle or agent:<slug>),
  created_at and updated_at. agents are the agents given it: {agent_slug, can_change}. people are
  who has it open now: {id, who, name, cursor {x, y}, view {x, y, zoom}}, view being the middle of
  what they see.

POST /api/canvas/items
: {kind (window, note or area), path (a window's page, starting with /), text and color (a note's or
  an area's: white, yellow, orange, red, pink, purple, indigo, blue, teal, green, lime or empty), x, y, w, h, pinned, fit}. A window is 640 by
  480 if not given, a note 260 by 180, an area 1200 by 800; without x and y it goes to the right of all there is. It goes in front. Answers the item.

PUT /api/canvas/items/{id}
: {path, text, color, x, y, w, h, pinned, fit, front, along}: only what is given changes; with
  front: true it goes in front of the others, and with along: true what is in an area goes along
  when it is moved, but for what is pinned. What is pinned isn't moved nor resized: 409, unless
  pinned: false comes too. Answers the item.

PUT /api/canvas/items
: {items: [{id, ...}]}: changes up to 1000 items at once, all or none, each with what the route above
  takes. Answers the items, and then those that went along with an area.

DELETE /api/canvas/items/{id}
: Takes it off the canvas.

PUT /api/canvas/agents
: {agents: [{agent, change}]}: the agents that may see the canvas, and with change: true also change
  it. The ones not given may do nothing on it. An agent that calls this waits for a person's
  approval.

GET /ws/canvas
: A WebSocket, for people: the canvas live. It sends, as JSON: {type: "hello", you, peers} at once;
  {type: "join", peer} and {type: "leave", id} as people open and close it; {type: "cursor", id,
  cursor} and {type: "view", id, view} as they move; {type: "drag", id, items: [{id, x, y, w, h}]}
  while one drags or resizes items; {type: "item", item, by} and {type: "removed", id, x, y, by} as items
  change; and {type: "agents"} when the agents given it change. It takes {type: "cursor", x, y}
  (without x and y, the mouse left), {type: "view", x, y, zoom} and {type: "drag", items}.

## Files

The files, in a bucket with two folders. memory/ has the memories, each a folder of its own, of no
agent, plugged into agents. files/ has
the rest, Arquivos: work, deliverables, files/skills/, files/perfis/ (the profiles' photos) and
files/whatsapp/<slug>/ (the media that arrives on WhatsApp). Nothing is written outside the two
folders. Everyone reads and writes everywhere else, except an agent in a memory plugged into it to
read only. A text file has up to 100,000 bytes to be read and written as text. A file of any kind has
up to 5 GB, sent in parts; what an agent brings from a server with ssh_download, up to 300 MB; and
what looks at a file whole, like fs_look, takes up to 20 MB. Until 2026-12-15 the folders
were agents/, cards/, shared/, skills/ and whatsapp/: Nexus moved them when it started, and an old
path that isn't found says where it went.

GET /api/files
: What is in a folder. Query: dir, like files/ (none for the top). Answers {folders, files: [{path,
  size, modified}], more}.

GET /api/files/{path}
: {content, author, version}, for a text file. With ?raw, the file as it is, of any kind, like the
  media that arrives on WhatsApp, of any size and with ranges, as a video player asks. Agents look at images and PDFs with the fs_look tool instead.

PUT /api/files/{path}
: {content, version}: creates the file with an empty version, or replaces it with the version that
  was read. 409 if it changed meanwhile or already exists.

DELETE /api/files/{path}

POST /api/transcribe
: {path}: what an audio of the files says, as {text}, by the provider that transcribes (the
  setting audio_transcription, or else the first provider of a kind that does, like Groq). 409 if
  none does, 404 if the file isn't there, 502 if the provider failed. The chat sends a voice
  message with what it says.

PUT /api/uploads/{path}
: The body is the file itself, as it is, of any kind and up to 20 MB: an image, a video, a PDF. It
  is kept at that path, replacing the file there, with its type by its name or else its content.
  Answers {path, version, size}. 413 if it is larger. For text that people and agents edit, use
  PUT /api/files/{path}, which checks the version. An agent brings a file from a server with the
  ssh_download tool: nexus_api sends JSON only. With ?upload=<id>&part=<n>, the body is a part of a
  larger file, as POST /api/uploads/{path} starts one: it answers {part, size}, and one sent again
  replaces itself.

POST /api/uploads/{path}
: {size}: starts a file larger than what goes at once, up to 5 GB, and answers {upload, part_size}.
  Send its parts with PUT, numbered from 1, in any order and some at once, each with part_size bytes
  but the last, which has the rest. Then {upload, size} makes the file of them, replacing the one at
  that path, and answers {path, version, size}: 400 says which part is missing. Until then nothing is
  at the path. 404 if there is no such upload: one left for more than a day is deleted. A restart of
  Nexus doesn't lose it.

DELETE /api/uploads/{path}
: Gives up an upload in parts, ?upload=<id>, and deletes what was sent of it.

POST /api/file-moves
: {from, to}: takes a file of any kind to another path, with its content, author and type. Answers
  {path, version}. 400 if there is a file at that path already; 404 if there is none to move. A
  file moved to files/tmp/ leaves the search. With from and to ending in /, it moves a folder with
  all it has, keeping where each file is inside it, and answers {path, files}: up to 2000 files, and
  nothing moves if any would replace a file. What moves stops being public. A whole memory moved to
  another folder of memory/ stays plugged where it was, and moved out of memory/ it is unplugged.

POST /api/file-copies
: {from, to}: copies a file of any kind to another path, with its content and type, as written by
  who copies; or, with both ending in /, a folder with all it has, up to 2000 files. Answers {path,
  version} or {path, files}. 400 if a file is at that path already: nothing is replaced.

DELETE /api/folders/{path}
: Deletes a folder with every file in it, up to 2000, and answers {files}; an empty folder the
  store kept goes too. A whole memory deleted is unplugged from every agent. A folder exists while it has a file: to make an empty one, the web writes an
  empty .keep in it, which it doesn't show.

## Search

Text files are indexed by what they say, in passages: all of them but those in files/tmp/, those with a
secret's name (.env, *.key, *.pem, id_*), those over 1 MB, and data (.json, .csv, .log) over 20 KB.
A file written through Nexus is indexed in seconds; one written straight to the bucket, within 10
minutes. Agents search with their fs_search tool, read a passage it found with fs_read and its lines,
and each turn starts with up to 3 pointers to notes
in the agent's memory, in those plugged into it and in the skills that match what arrived, by meaning. What an
audio that arrives on WhatsApp says is kept beside it, as <audio>.md, so that it is found too.

GET /api/search
: Query: q (a question, or words), also (other ways to say it, may repeat), folder (only paths that
  start with it), author (only files last written by it), since (a date), limit (1 to 10; 5 if not
  given). It answers {results, index}: up to two passages of a file, each with path, lines, match
  (strong, fair or weak; or "has the words"), score, title, author, modified and text. index says how
  they were found: "by meaning and words", or "by words only" and why. Without q, it answers how the
  index is: {files, skipped, waiting, chunks, with_vector, model}.

## Skills

Skills, as in Anthropic's Agent Skills: each is a folder files/skills/<name>/, with a SKILL.md
that starts with name and description between --- lines, then has the instructions; the other files
of the folder, like scripts or references, are read when the instructions say so. Every agent has
every skill: its prompt lists each one's name and description (up to 1,024 characters), and it reads
the SKILL.md when one fits. A new or changed skill reaches open sessions with their next events. Edit
a skill's files with the files routes. Names have lowercase letters, digits and -, up to 64.

GET /api/skills
: Each with name (its folder), title (the name in its SKILL.md, if another), description, files,
  modified and missing (true if it has no SKILL.md, so agents don't see it).

POST /api/skills
: {name, description, instructions}: writes files/skills/<name>/SKILL.md. 400 if it exists.

POST /api/skills/import
: {url, name}: copies a skill from a folder of a repository on GitHub, with all its files, like
  https://github.com/anthropics/skills/tree/main/skills/pdf, or the URL of its SKILL.md. Without a
  name, it is the one in its SKILL.md, or the folder's. Up to 200 files and 50 MB in all, 20 MB each.
  GitHub lets each address list folders only 60 times an hour without a key. It doesn't replace a
  skill that exists.

DELETE /api/skills/{name}
: Deletes all the files of the skill. Answers {deleted}: how many.

## Approvals

What an agent does here it does as a person would, but for some calls, which wait for a person:
- POST /api/tokens (a token acts as a person, outside of any turn);
- PUT /api/agents/{slug} that changes another agent's rules, instructions or engine, or the
  environment of any agent, itself too (its engine goes there with its provider's key); POST
  /api/agents with an environment; DELETE /api/agents/{slug};
- POST /api/environments and PUT /api/environments/{slug};
- POST /api/wallets and PUT /api/wallets/{slug} that put agents in a wallet, itself too, and DELETE
  /api/wallets/{slug} of one that has keys;
- PUT /api/agents/{slug}/cards on another agent, or that takes out of the agent calling, or makes
  writable, a memory plugged into it to read only;
- PUT /api/browsers/{slug} that changes which agents use the browser (it keeps people's logins),
  and POST /api/browsers with from (a copy of a browser's logins);
- POST and PUT of webhooks and integrations whose URL isn't on the internet (this machine, its
  network, a cloud's metadata), which agents' own tools don't reach;
- POST /api/sentinels, PUT /api/sentinels/{slug} that changes the script or the secrets, and POST
  /api/sentinels/test, when the sentinel reads
secrets. Asked by an agent, these answer 202 with {approval: "A-<id>", status: "waiting", note} and do
nothing yet; the same call asked again is the same approval. People are told with an event
nexus.agent.<slug>.approval. When a person decides, the agent gets an event approval.<slug>.approved,
with what the call answered then (it ran exactly as the agent wrote it, as the agent's), or
approval.<slug>.denied, with the person's note if any.

GET /api/approvals
: Those that wait, the oldest first, then the latest 30 decided. Each has id, agent_slug, what (the
  call in a sentence, for a person), method, path, body (the JSON the agent sent, as text), status
  (waiting, approved, denied), decided_by (a person's handle), decided_at, note, answer_code (the
  status the call answered, once approved) and created_at.

GET /api/approvals/{id}
: One of them; the id may come as A-<id>. For the agent that asked, it has answer too: what the call
  answered, given once and then forgotten, since it may be a key.

POST /api/approvals/{id}/approve and POST /api/approvals/{id}/deny
: Only for a person logged in on the web: not for agents, and not with an API token. deny takes
  {note}, optional. approve runs the call and answers the approval with its answer_code; 409 if it
  was decided already.

## API tokens

Tokens to use this API from elsewhere, as a person: send Authorization: Bearer <token>.

GET /api/tokens
: Each with id, name, created_at and last_used_at. The tokens themselves are never shown again.

POST /api/tokens
: {name}: answers {id, token}. The token is shown only here.

DELETE /api/tokens/{id}
: The token stops working.

## Webhooks

A webhook gets each event of the types it listens to: a POST of {id, type, context, source,
parent_ids, created_at}, with the headers X-Nexus-Event (the type) and X-Nexus-Delivery (the id),
and its own headers, as the place it posts to wants them (an Authorization, an API key). One that
fails (no answer in 15 seconds, or not 2xx) is tried again after 1, 2, 4 and 8 minutes. Webhooks
don't count in an event's status.

GET /api/webhooks
: Each with slug, name, url, headers (the names of its own headers), enabled, event_types, waiting
  (events still to send), last_sent_at, last_status and last_error. The headers' values are never
  shown.

POST /api/webhooks
: {slug, name, url, headers, event_types}. url starts with http:// or https://; headers is
  {name: value}, up to 20, without Host, Content-Length, Transfer-Encoding or Connection, and a
  value has no line break.

PUT /api/webhooks/{slug}
: {name, url, headers, event_types, enabled}. In headers, an empty value keeps the old one, and a
  header left out goes; headers null keeps them all. When the url changes, the headers' values must be
  given again: kept ones don't follow the webhook to another address (400 otherwise).

DELETE /api/webhooks/{slug}

POST /api/webhooks/{slug}/test
: Sends a test event, of the type test, now: answers {ok, status, error}.

## WhatsApp

Numbers of WhatsApp that are instances, already linked, in an Evolution Go server: Nexus never
creates, links or deletes an instance. To get the events of a number, Nexus makes its instance send
them on WebSockets too, of the categories its kinds need: it keeps the instance's webhook, RabbitMQ,
NATS and categories, but a webhook of the instance also gets the categories added. Nexus listens on
the broadcast WebSocket of each server (an integration) that has an enabled number, and checks the
instances every 30 seconds. For the kinds the
number chose, it creates events whatsapp.<slug>.<kind>, from whatsapp:<slug>. The kinds are
message (what arrives), sent (what the number sends, from Nexus or from the phone), read,
presence, archive, history, call, connection, label, contact, profile, group and channel. A
message has chat, from, name, id, from_me, group, time, type, media, text, and message as
Evolution Go sends it; from_alt is the sender's other address (a number or a LID), quoted is the
message it answers ({id, from, text}), edit says it edits one, and group_name is the name of the
group it is in. The others have event and data.
What only WhatsApp's apps use is left out of message and data: keys, hashes, thumbnails, where the
media is on WhatsApp's servers, and any other text of more than 400 characters with no spaces; a
message whose media wasn't kept stays whole. WhatsApp sends the HD version of a video apart from
the video, and each photo of an album apart from the first: that message has part_of, the id of
the message it is a part of, a note that says what it is, and its own file. Media that arrives (image, audio, video,
document, sticker, up to 20 MB) is kept in files/whatsapp/<slug>/<date>/<id>.<ext>, and the message says
where in file, with file_type and file_size, or why not in file_error. Agents look at images and
PDFs with fs_look. Audio is transcribed, in transcript, by the provider of the setting
audio_transcription, or transcript_error says why not. A context of more than 100,000 bytes keeps
only its small fields, like chat, id, text, file and reply, and says what it left out. Events that arrive while Nexus is not listening are lost. An agent that
listens to whatsapp.<slug>.* also gets what it sent, as sent.

To send, create an event whatsapp.<slug>.send (an agent emits it): its context is the text, and
it goes to the chat of the message it answers: the nearest message of the number among those it
follows from, also through a command's result, a wake-up or another agent's event; or its context is
{"to": "<number with the country code, or a JID>", "text": "..."}. To send a file, the context is
{"file": "<path in the files>", "caption": "..."} or {"url": "https://...", "caption": "..."}, with
to if it answers no message (text works as the caption too). It goes as a photo (JPEG, PNG, WebP),
video (MP4), audio (any, as a voice note) or else a document, by its type; "type" (image, video,
audio or document) chooses, and "filename" names a document. A file of the files of any size goes
as it comes; WhatsApp may still refuse a big one.
Every message that arrives says so in its reply field. Its delivery to whatsapp:<slug> is done when sent, with the chat and the id
of the message in its reason; one that fails is tried again after 1 and 2 minutes, and then is
pending; one that can't go as it is (no chat to answer, no such file, a wrong type) is pending at
once, and so is one that Evolution Go took without answering in time (504, 524, or none in 15
minutes): it may still go, and trying again could send it twice, so the send_failed says it may
have been sent. A number sends one text and one file at a time, and those of a chat go in order: a
file that takes long holds the other files of its number and what comes after it in its chat, and
nothing else. An agent's emit refuses what can't go, creating nothing; and when an event an agent created
ends pending, the agent gets an event whatsapp.<slug>.send_failed, directed to it, with the reason. For anything else, like polls, stickers or reactions, use the call route below.

GET /api/integrations
: The integrations: outside services Nexus is joined to, as many of each kind as wanted. Each has
  slug, kind, name, url, created_at and updated_at; its key is never shown. The kinds:
  - evolution: an Evolution Go server, whose instances are the WhatsApp numbers.
  - instagram: a Meta app of the Instagram API, whose accounts are the Instagram accounts. It also
    has app_id, login, verify_token (which Nexus makes) and callback: the address its webhooks go
    to, NEXUS_PUBLIC_URL + /hooks/instagram/<slug>. Set both on Meta's app dashboard, with the
    fields its accounts take (see Instagram). With NEXUS_OPERATOR_NAME and NEXUS_OPERATOR_EMAIL set,
    it also has privacy_url and data_deletion_url: the public pages Nexus serves, which the app
    needs to go Live. Its login is how its accounts log in, as the dashboard calls it:
    - unified: the API setup with Unified Login, the only one new Meta apps have, on
      graph.facebook.com. The token is a system user's (Facebook Login for Business), of the
      accounts assigned to it, and doesn't expire.
    - instagram: the API setup with Instagram Login, on graph.instagram.com. Each account's token
      is its own, and lasts 60 days, so Nexus refreshes it.
  - google and microsoft: an OAuth app, whose accounts are Google or Microsoft accounts (see
    Accounts). It has app_id, the client ID, and callback: where its logins come back,
    NEXUS_PUBLIC_URL + /api/accounts/callback, to register in the app as an authorized redirect
    URI. The app is a web client of a Google Cloud project with the APIs of its services on
    (Gmail, Drive, Calendar, People), or an app registration in Microsoft Entra.
  - chatwoot: an account of a Chatwoot, whose inboxes agents serve (see Chatwoot). It has app_id, the
    account's number.

POST /api/integrations
: {slug, kind, name, url, api_key, app_id, login}. For evolution, api_key is the server's global
  key, and Nexus checks it first. For instagram, login is unified if left out, and url is left
  out, for its Graph API. app_id and api_key are the app's ID and secret, on Meta's app dashboard:
  with unified, the Meta app's (App settings > Basic), which signs its webhooks; with instagram,
  the Instagram app's (API setup with Instagram Login). The login doesn't change later. For google
  and microsoft, app_id and api_key are the client's ID and secret, which Nexus checks first, and
  url is left out (of microsoft, it may end in a tenant instead of common). For chatwoot, app_id is
  the account's number, the one after /accounts/ in Chatwoot's address, and api_key the access token
  of an administrator of it (in their profile there), which Nexus checks first.

PUT /api/integrations/{slug}
: {name, url, api_key, app_id}: an empty api_key keeps the old one, unless the url changed: then
  give the key again; an empty url or app_id of a Meta app keeps the old one. Nexus checks a new url
  or key of a server first. A chatwoot with inboxes keeps its url and account.

DELETE /api/integrations/{slug}
: Takes it out of Nexus, with its numbers, accounts or inboxes; on the server, or in Meta's app,
  everything stays as it is, but for the robots Nexus made in a Chatwoot, which go.

GET /api/integrations/{slug}/instances
: The instances of its server: id, name, connected, phone, events (the categories it sends),
  websocket, webhook (whether it has one) and used_by (the slug of its number in Nexus, or "").

GET /api/whatsapps
: {numbers, kinds, default_kinds}. Each number has slug, name, integration, instance_id, kinds, enabled (whether
  Nexus listens to it), connected, listening (Nexus gets its events now), phone, last_event_at and
  last_error.

POST /api/whatsapps
: {slug, name, integration, instance (its id or name), kinds}: integration is the slug of the
  server, and may be left out when there is one; kinds null is the default ones. An instance is one
  number. The slug is unique in all of Nexus: it is in the event types.

PUT /api/whatsapps/{slug}
: {name, kinds, enabled}.

DELETE /api/whatsapps/{slug}
: Nexus stops using it; the instance stays as it is.

GET /api/whatsapps/{slug}/status
: {connected, logged_in, name}, from the server.

GET /api/whatsapps/{slug}/groups
: {groups: [{jid, name, participants}]}: the groups the number is in, and how many people are in each.
  To send to one, its jid is the to. Who is in it, POST /group/info {groupJid} says, by the route below.

POST /api/whatsapps/{slug}/call
: {method, path, body}: calls any route of Evolution Go as the number, and answers {status, body}.
  For a number, use the digits with the country code, or a JID (like 5511999999999@s.whatsapp.net
  or a group's ...@g.us). Some routes: POST /send/text {number, text}, /send/media {number, url,
  type: image, video, audio or document, caption, filename}, /send/poll, /send/location,
  /send/contact, /send/sticker, /send/link, /send/button, /send/list, /send/carousel,
  /send/status/text; /message/react {number, id, reaction}, /message/markread, /message/presence,
  /message/edit, /message/delete, /message/downloadmedia {message}; /chat/archive, /chat/pin,
  /chat/mute; /group/create, /group/info, /group/participant, /group/name, /group/description,
  /group/invitelink, /group/leave, GET /group/list; /community/create; /label/chat, GET
  /label/list; /user/check {number: [...]}, /user/info, GET /user/contacts, /user/block,
  /user/profileName, /user/profileStatus; /call/reject; /newsletter/list. A body has up to 1 MB:
  send media by url. The full list is in the server's /swagger/index.html.

## Instagram

Instagram accounts are professional accounts (business or creator) that logged in to a Meta app,
an integration of the kind instagram, in the way its login says. What Meta's webhooks send of an
account becomes events instagram.<slug>.<kind>, of the kinds it chose. The kinds are the webhook
fields, as Meta names them (GET /api/instagrams lists them):
- messages: a direct message to it, {from (the person's id), text, id, attachments [{type, url}],
  reply_to (the message it answers), story (the URL of the story it answers)};
- comments and live_comments: a comment on one of its posts or live videos, {comment_id, from,
  username, text, media_id, media_type, parent_id (the comment it answers)};
- message_edit, message_reactions, messaging_handover, messaging_optins, messaging_postbacks,
  messaging_referral, messaging_seen and standby (what comes while another app has the
  conversation): {from (the person's id), <the key Meta sends it under>: <what Meta sent>}, as
  {"from": "...", "reaction": {"mid": "...", "action": "react", "emoji": "..."}};
- the rest, as mentions and story_insights: the value Meta sent, as it is, as {"comment_id",
  "media_id"} for a mention in a comment.

Six kinds are in none of Meta's documentation nor on its app dashboard, but an account's
subscription takes them: comment_poll_response, follow, messaging_optins,
onboarding_welcome_message_series, share_to_story and story_poll_response. Meta may never send them.
An account gets the fields the app subscribed to on Meta's app dashboard; messaging_handover is
only there, and the account isn't subscribed to it. A field the token has no permission for
(story_insights needs instagram_manage_insights) is refused: it is in the account's refused, and
last_error says why, while the other kinds still come.

Their source is instagram:<slug>. Meta's webhooks come to /hooks/instagram/<integration>:
- Meta checks the address there with the verify token.
- Every notification must be signed with the app's secret, in X-Hub-Signature-256. One that isn't
  is refused.
- What Meta sends again is created once.
- What the account itself sends (its echoes, its replies) is no event.

An event instagram.<slug>.send is sent by the account. The context is the text, to answer the
nearest event of the account that it follows from and that says who did it: a public reply under a
comment (of comments or live_comments), or else a direct message to its from. It can also say whom:
- {"to": "<the person's id>", "text": "..."} for a direct message;
- {"comment": "<comment id>", "text": "..."} for a public reply under a comment, with
  "private": true for a direct message to who wrote it instead (one, within 7 days of the comment).

A direct message has up to 1000 bytes, and Meta lets it go only within 24 hours of the person's
last message. Its delivery to instagram:<slug> is done when sent, with the id in its reason. One
that fails is tried again after 1 and 2 minutes, and then is pending. One that Meta refuses as it
is, or that can't go as it is, is pending at once. An agent's emit refuses what can't go, creating
nothing; and when an event an agent created ends pending, the agent gets an event
instagram.<slug>.send_failed, directed to it, with the reason.

A token of Instagram Login lasts 60 days from its last refresh, and Nexus refreshes it every week.
One that can't be refreshed says so in last_error: give the account a new token. A system user's
token, of Unified Login, doesn't expire; it stops working if the account leaves the app or the
business, and then needs a new one.

GET /api/instagrams
: {accounts, kinds, default_kinds}. Each account has slug, name, integration, account_id (as Meta's webhooks name
  it), username, kinds, enabled, subscribed (Meta sends its events to the app), refused (the kinds
  Meta wouldn't subscribe it to), token_at (when its
  token was given or refreshed), token_expires_at, last_event_at and last_error. Its token is never
  shown.

POST /api/instagrams
: {slug, name, integration, token, account, kinds}: kinds are the default ones (comments and
  messages) if left out, and integration may be left out when there is one Meta app. The token is, with Unified Login, the system user's
  access token, which the app's Facebook Login for Business configuration makes; with Instagram
  Login, the account's long-lived token. Nexus reads whose the token is: a system user's may be of
  several accounts, and then account says which, by its id or username. Then it has Meta send the
  account's webhooks of its kinds to the app; if that fails, the account is kept, with subscribed
  false and why.

PUT /api/instagrams/{slug}
: {name, kinds, enabled, token}: a token, if given, of the same account, replaces the one there is.
  Other kinds or a new token subscribe the account again, to its kinds; with no kinds, Meta isn't
  asked, and what it sends is let go.

DELETE /api/instagrams/{slug}
: Only takes it out of Nexus: Meta's app keeps it.

POST /api/instagrams/{slug}/subscribe
: Has Meta send the account's events to the app again, and answers the account.

## Chatwoot

An inbox of a Chatwoot account, an integration of the kind chatwoot, is served by agents through a
robot: an agent bot of Chatwoot, which Nexus makes there and puts in the inbox. It needs Chatwoot
4.18 or newer, and an inbox has one robot. Chatwoot says whose a conversation is: pending is the
robot's, and so a new one is; open is the team's. Nexus tells agents only of the robot's:
- chatwoot.<slug>.message: a customer wrote, {conversation (its number), from {contact (their
  number), name, email, phone, identifier}, text, attachments [{type, url, transcription}], id,
  channel (like WebWidget or Whatsapp), labels};
- chatwoot.<slug>.returned: a person of the team gave a conversation back to the robot (made it
  pending), {conversation, from, channel, labels}.

Their source is chatwoot:<slug>. When someone of the team answers in a conversation of the robot,
Nexus makes it the team's (open). Chatwoot calls /hooks/chatwoot/<slug>, signed with the robot's
secret; what isn't is refused, and what comes twice is one event. While Nexus is out, Chatwoot gives the
robot's conversations where a customer writes to the team, so that nobody is left waiting.

An event chatwoot.<slug>.send is done by the robot. The context is the text to the customer, in the
conversation of the nearest event of the inbox that it follows from; or it is
{"conversation": <number>, "text", "file": "<path in the files>", "note", "status"}, with at least one
of the last four, done in this order: the text or the file goes to the customer; the note is private,
only the team sees it; the status is open, which hands the conversation over to the team, or resolved,
which closes it. The customer isn't told anything in a conversation that is the team's, nor when the
channel doesn't let it, as WhatsApp 24 hours after their last message; a note goes. Its delivery to
chatwoot:<slug> is done when all is. What fails is tried again after 1 and 2 minutes, from where it
stopped, and then is pending; what can't go as it is, is pending at once. An agent's emit refuses what
is wrongly written, creating nothing; and when an event an agent created ends pending, the agent gets
an event chatwoot.<slug>.send_failed, directed to it, with the reason.

GET /api/integrations/{slug}/inboxes
: The inboxes of the account, from Chatwoot: id, name, channel and used_by (its slug in Nexus, or "").

GET /api/chatwoots
: The inboxes served here: slug, name, integration, inbox_id, inbox_name, channel, bot_id, bot_name
  (what customers see), enabled, last_event_at and last_error. The robot's token and secret are never
  shown.

POST /api/chatwoots
: {slug, name, integration, inbox_id, bot_name}: makes the robot and puts it in the inbox, whose new
  conversations are the robot's from then on. integration may be left out when there is one; bot_name
  is the name if left out. An inbox that has another robot is refused. The slug is in the event types.

PUT /api/chatwoots/{slug}
: {name, bot_name, enabled}: off, the robot leaves the inbox, and new conversations go to the team.

DELETE /api/chatwoots/{slug}
: Takes it out of Nexus, and deletes its robot in Chatwoot. The inbox and its conversations stay.

POST /api/chatwoots/{slug}/call
: {method, path, body}: calls Chatwoot's API under the account, and answers {status, body}. Only what
  serving a customer needs, and nothing that deletes:
  - GET /conversations, /conversations/meta, /conversations/search?q=, /conversations/<id>,
    /conversations/<id>/messages (20 at a time: ?before=<message id> for the ones before), /labels and
    /attachments of one; /contacts, /contacts/search?q=, /contacts/<id>, /contacts/<id>/conversations,
    /labels and /notes of one; /labels, /canned_responses, /agents, /teams, /teams/<id>,
    /teams/<id>/team_members, /custom_attribute_definitions;
  - POST /conversations/filter, /contacts/filter, /conversations/<id>/assignments {assignee_id or
    team_id}, /conversations/<id>/labels {labels: [all it will have]}, /conversations/<id>/toggle_priority
    {priority: urgent, high, medium, low or null}, /conversations/<id>/custom_attributes
    {custom_attributes}, /contacts/<id>/labels {labels}, /contacts/<id>/notes {content};
  - PUT /contacts/<id> {name, email, phone_number, custom_attributes}.
  To answer, hand over or close, use the event.

## Accounts

Google and Microsoft accounts are the ones that logged in to an OAuth app, an integration of the
kind google or microsoft, giving the services chosen then:
- mail: read the emails (Gmail, Outlook); mail_send: send them;
- files: read the files (Drive, OneDrive); files_write: change them too;
- calendar: read the calendars; calendar_write: change their events too;
- contacts: read the contacts.
Their tokens are never shown: an agent calls the services' APIs through Nexus, which adds the
token and refreshes it. Each new email in the inbox of an account that gave mail becomes an event
account.<slug>.email, from account:<slug>, within a minute: {id, thread, from, to, subject, date,
text (up to 4000 characters), truncated}. Emails start from when the account connected.

GET /api/accounts
: {accounts, services}. Each account has slug, name, integration, kind, email, services (that it
  gave), enabled, mail_checked_at, last_event_at, last_error and created_at.

POST /api/accounts/connect
: {integration, services, slug, back}: answers {url}, where a person logs in to the app giving the
  services; integration may be left out when there is one app. Open it in a browser and log in:
  the login comes back to Nexus, which keeps the account (its slug made of its address) and goes
  back to back, a page address, with ?account=<slug>, or ?account_error=<why>. With slug, that
  account logs in again, as to give other services or after its login was revoked. A login lasts
  15 minutes.

PUT /api/accounts/{slug}
: {name, enabled}: an account that is off makes no events and no calls.

DELETE /api/accounts/{slug}
: Only takes it out of Nexus: the account stays connected to the app until its owner removes it
  (myaccount.google.com/connections, or account.microsoft.com/privacy/app-access).

POST /api/accounts/{slug}/call
: {method, url, body, content_type, headers, save}: calls the service's API as the account, and
  answers {status, content_type, body}: the body as JSON, as text, or in base64 with base64 true.
  url is a full address of its kind's APIs: of google, https://*.googleapis.com/ (like
  https://gmail.googleapis.com/gmail/v1/users/me/messages?q=is:unread,
  .../messages/<id>?format=full, https://www.googleapis.com/drive/v3/files?q=...,
  https://www.googleapis.com/calendar/v3/calendars/primary/events,
  https://people.googleapis.com/v1/people/me/connections?personFields=names,emailAddresses); of
  microsoft, https://graph.microsoft.com/ (like /v1.0/me/messages, /v1.0/me/drive/root/children,
  /v1.0/me/events). body is JSON, or a string sent as it is with its content_type. With save, a
  path in the files, an answer that worked goes there instead, as a file's content, like a Drive
  file's (alt=media) or an Outlook attachment's (.../attachments/<id>/$value): up to 20 MB. A Gmail
  attachment (.../messages/<id>/attachments/<id>) comes as JSON, its data in base64url: read it
  without save. A service refuses what the account didn't give.

## Map

The map is the whole Nexus in 3D, on a floor: every agent, its engine and that engine's provider, the
memories, browsers and environments, with a cable for each connection, and the events machine, with a
hose to every agent. It places each piece itself; a piece moved by hand stays where it was put. A
piece is named agent:<slug>, engine:<slug>, provider:<slug>, memory:<folder>, browser:<slug>,
env:<slug>, or hub:events for the events machine; x runs from left to right and z
from the back to the front, in the map's units (an agent stands on about 20 of them).

GET /api/map/places
: Where the pieces that were moved stand: [{item, x, z}]. A piece that isn't here is where the map
  puts it.

PUT /api/map/places
: {places: [{item, x, z}], forget: [item]}: keeps where pieces stand, and forgets where others
  were, so that the map places them again; up to 500, all or none. x and z are from -10000 to
  10000. It answers as GET /api/map/places.

DELETE /api/map/places
: Forgets where every piece was put: the map places them all itself again.

## Version

GET /api/version
: {version, checking, latest: {version, url, checked, error}, outdated}. version is this Nexus's,
  from the file VERSION. Every 6 hours Nexus asks GitHub for the latest release of wnexous/nexus (or
  NEXUS_UPDATE_REPO): latest is what it said, and outdated is true when that release is newer than
  this one. With NEXUS_UPDATE_CHECK=off it never asks: checking is false and latest stays empty.

## Settings

GET /api/settings
: {agent_rules, audio_transcription, alerts_whatsapp}. agent_rules are the default rules, which each
  new agent copies: a change counts for the agents created after it. audio_transcription is
  "<provider>/<model>", the provider that transcribes the audio that arrives on WhatsApp; empty is
  the first provider of the kind Groq, with whisper-large-v3-turbo. alerts_whatsapp is
  "<whatsapp slug>:<number>": Nexus sends there, by itself, what it tells in the events
  nexus.agent.<slug>.waiting and .failed; empty is nowhere.

PUT /api/settings
: {agent_rules, audio_transcription, alerts_whatsapp}: changes those given.

## Wallets

The keys of other services, in wallets: each has a name, what it is for, its keys, and the agents
that may use them. A value goes in and is never shown. An agent of the wallet names a key as
wallet/KEY in the secrets of its tool ssh, and that command gets it as the environment variable KEY;
wallet_list tells it which there are. A sentinel is given its keys one by one, by the same names, and
its script reads them as secrets.KEY. In what a command or a script gives back, a value (of 6
characters or more) comes as [secret KEY]: one that was changed on the way, as cut or encoded, isn't
found. Who uses a key can do with it all that the key allows.

GET /api/wallets
: Each with slug, name, description, agents, sentinels (those that read a key of it), created_at,
  updated_at and secrets: [{key, updated_at (when its value last changed), used_at, used_by
  (agent:<slug> or sentinel:<slug>)}].

POST /api/wallets
: {slug, name, description, agents}. An agent that puts agents in it, itself or others, waits for a
  person to approve.

PUT /api/wallets/{slug}
: {name, description, agents}: agents are all that stay in it. The same approval, for those it adds.

DELETE /api/wallets/{slug}
: With its keys, which can't be had back. Asked by an agent, it waits for a person when it has any.

PUT /api/wallets/{slug}/secrets/{key}
: {value}: creates or replaces it. A key is named like an environment variable: letters, digits and _.

DELETE /api/wallets/{slug}/secrets/{key}

## Only for people

POST /api/logout and GET /api/me are about a person's login: an agent asks neither. What follows is
only for a person logged in on the web: not for agents, and not with an API token, which is nobody
in particular. The people who use Nexus are all the same: each sees and does what the others do,
and lets others in.

POST /api/login
: {email, password, code}: answers {email, name, handle, must_change, two_step} and sets the cookie
  of the login, which lasts 30 days. code is the six digits of the person's authenticator app, for
  one who set it up: without it the answer is 401 "the code of your authenticator app is needed",
  and a code works once. Wrong attempts are counted in a quarter of an hour: 10 of an address (an
  IPv6 one by its /64), and 20 of a user from addresses it never logged in from in the last 90
  days; past that the answer is 429 until they are older than that. A user that is turned off
  gets 403. The counts are in memory: Nexus starting again forgets them.

GET /api/me
: {email, name, handle, must_change, two_step}. While must_change is true, the password was
  chosen by someone else: everything but this, PUT /api/me/password and POST /api/logout answers
  403 "choose a new password first".

PUT /api/me/password
: {current, password}: changes one's own password, which has 12 characters or more and up to 72
  bytes, and logs out everywhere else.

GET /api/me/push
: {key}: the public key of this Nexus, with which a device gives an address for notifications (Web
  Push). A device is told of what agents answer its person, of what they say by themselves in the
  chat, and of when an agent asks for approval, for help in a browser, or fails. What is sent goes by
  the maker of the browser (Google, Apple, Mozilla), encrypted so that only the device reads it.

PUT /api/me/push
: A PushSubscription as the browser gives it, {endpoint, keys: {p256dh, auth}}: this device gets
  notifications while it is logged in.

DELETE /api/me/push
: {endpoint}: it no longer does.

POST /api/me/push/test
: {endpoint}: sends one to it now. 404 if it has none on, 502 if it didn't go, and why.

POST /api/me/two-step
: {password}: starts setting up the two-step login, and answers {secret, uri}: what an
  authenticator app takes, typed or as a QR code of uri. Nothing changes until a code is given.

PUT /api/me/two-step
: {code}: a code of the app that got the secret turns the two-step login on. Codes are the ones of
  RFC 6238: six digits, each 30 seconds, and the one before and the one after are taken too.

POST /api/me/two-step/off
: {password}: turns one's own two-step login off.

GET /api/users
: Everyone: {handle, email, name, enabled, must_change, two_step, created_at, last_login,
  sessions (where it is logged in now)}.

POST /api/users
: {email, name, password}: lets someone in, and answers {handle}. The password is passed on by who
  creates the user, which chooses its own at the first login.

PUT /api/users/{handle}
: {email, name, enabled}. A user is never deleted: one that is off logs in nowhere, and what it did
  keeps its name. Nobody turns itself off, so there is always someone who gets in.

POST /api/users/{handle}/password
: {password}: gives another user a password, for one who forgot its own. It is logged out
  everywhere and chooses another at the next login.

DELETE /api/users/{handle}/two-step
: Turns another user's two-step login off, for one who lost the phone.

DELETE /api/users/{handle}/sessions
: Logs a user out everywhere.

GET /api/logins
: The newest 100 attempts to log in that were checked: {id, at, email, handle ("" if the email is
  nobody's), ok, why ("", password, code or off), ip, agent (the browser)}. They are kept 90 days.
  The ones refused for being too many aren't kept.
