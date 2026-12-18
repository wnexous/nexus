# Security

## Reporting a vulnerability

Please don't open a public issue for a security problem. Use GitHub's private vulnerability report instead: the **Security** tab of this repository, then **Report a vulnerability**. Include what you found, how to reproduce it, and what an attacker gets.

## What Nexus protects, and what it doesn't

Nexus is meant to run on your own machine, for you and people you trust. The README's [Security section](README.md#security) explains the model. In short:

- **Answering on the network.** The web app answers on `localhost` only, and the other services (database, files, motor, browsers, embeddings) have no ports. Each service asks for its own random secret, written to `.env` by `scripts/env.sh`.
- **Users.**
  - Logins use a password, plus an optional authenticator code.
  - Wrong logins are limited per address.
  - All users have the same rights.
- **What agents can reach.**
  - Agents fetch web pages and run sentinels only on the internet, never on the local network.
  - Browsers reach the internet through a proxy that refuses the local network.
  - An agent given an SSH environment runs commands there as that user. Nexus does not sandbox that machine.
- **Where secrets are kept.** Provider keys, SSH credentials and secrets are stored in the database without encryption. The browsers' saved logins are in their volume. Protect both like passwords.
- **Untrusted text.** Text from the web, email or WhatsApp can try to steer an agent. Give each agent only what it needs.
- **What an agent can't do alone.** An agent can't widen its own reach: those calls wait for a person's approval. The full list is in [API.md](internal/api/API.md#approvals).
- **Sentinels.** Sentinel scripts run in their own container (`nexus sentinel-host`), which holds no secret of Nexus's. Each service shares a network only with Nexus.

## Known limits

- **One address for everyone.** Behind a proxy or Docker's port mapping, all callers may look like one address unless `NEXUS_CLIENT_IP_HEADER` names the header your proxy sets. Ten wrong logins then lock everyone out for 15 minutes. Name only a header your proxy overwrites: anyone can send the others.
- **Sessions.** A login lasts 30 days, and API tokens don't expire. Log out on shared computers, and delete tokens you no longer use.
- **Webhooks and integrations.** People can point them at the local network, which is often what you want. Agents need approval for that.
