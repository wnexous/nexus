# Product

<!-- impeccable:product-schema 1 -->

Written on 2026-12-05 from the repository and from the owner's messages over the project. The
owner asked for the redesign with an open brief and no interview was held: facts marked
(inferred) were not confirmed by him in these words.

## Platform

web

## Users

One owner, who runs a handful of AI agents for his own work. He is a developer, checks on
the agents many times a day, often from his phone, and talks to them mostly through WhatsApp.
He opens Nexus to see what an agent is doing, to find out why something is stuck, and to set
things up (agents, crons, connections, skills). The agents are users too: everything a person
does on a page, an agent does through the same API.

## Product Purpose

Nexus is an orchestrator of AI agents. Events are its only bus: messages, crons, sentinels and
agents create events, and agents wake up for the events meant for them, work with tools (files,
SSH servers, the web, WhatsApp, the Nexus API itself) and answer by creating more events.
Success is agents that finish long jobs without losing work, and an owner who can see at a glance
what each one did, is doing and will do, and step in.

## Positioning

An orchestrator, not a coding agent: its agents have no sandbox of their own, they act on the
owner's real servers, numbers, files and browsers. It runs on any model provider, cheap and
unreliable ones included, and the owner sees every limit stated in plain text.

## Operating Context

- Self-hosted with docker compose, on the owner's own computer or server.
- UI text is English or Brazilian Portuguese (each profile chooses), plain and informal. Code, API
  and docs are English.
- Pages: Home, Tasks, Map, the agents and their pages, Crons, Sentinels, Webhooks, Integrations,
  Events, Memories, Files, Skills, Environments, Browsers, Engines, Providers, Users, Secrets, API
  tokens, Settings.
- Live updates arrive on a WebSocket; lists change while the owner looks at them.

## Capabilities and Constraints

- Vite, React 19, Tailwind 4, shadcn/ui (radix), lucide icons, TanStack Query. The app is
  embedded in the Go binary; no CDN at runtime, fonts are self-hosted packages.
- No prettier: files are edited by hand in the surrounding style, linted with oxlint.
- Tables are the main pattern; forms open in dialogs; a code editor (CodeMirror) for sentinels.

## Brand Commitments

- The name is Nexus.
- The owner asked for: own logo, branding, a hand-picked font, a dark design.
- Standing UI preferences of his: icon buttons with tooltips; the on/off switch in the row and
  last; a plus on "Novo" buttons; short text; every limit stated as text on its page.

## Evidence on Hand

Real data exists in production (agents, events, files). No logo, mark or brand assets existed
before this redesign. No customers, pricing or public claims: it is a private tool.

## Product Principles

1. Transparent: what the system does and where it stops is written on the page, not hidden.
2. Agents and people are equals: the same actions, the same API, the same profiles.
3. Events are the truth: every screen is a view over what happened and what is pending.
4. Nothing is lost: work in progress survives failures, and the owner can always see it.
5. Brief: few words, dense screens, phone-friendly.
