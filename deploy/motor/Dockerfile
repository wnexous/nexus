# The motor: the Claude Agent SDK, for the engines of kind claude, OpenAI's
# Codex, for those of kind codex, OpenCode, for those of kind opencode, and
# Google's Antigravity (agy), for those of kind antigravity. Nexus calls it for each turn of an
# agent on such an engine. Build it from the
# root of the repository: docker build -f deploy/motor/Dockerfile .
#
# It is for the private network only: publish no port. NEXUS_ENGINE_TOKEN is
# what it asks for: give the same to Nexus, with
# NEXUS_ENGINE_URL=http://<this service>:9444. It holds nothing of Nexus.
#
# An agent that works nowhere has its conversations in /data, which Claude
# Code writes as it goes: keep it in a volume, or a restart loses the thread
# of every such agent. An agent with an environment has them there instead.
#
# OpenCode runs in this process, and takes some 330 MB of it once loaded;
# its conversations are in /data too, a database for each agent.
#
# Antigravity (agy) keeps in /data too: the sign-in of each Google AI plan,
# and the conversations of its agents. Each turn under way is an agy process.
#
# Codex keeps in /data too: the conversations of its agents, and what is of
# each provider it runs on. NEXUS_ENGINE_CODEX_CONFIG, if set, is more of
# Codex's settings as JSON, like a model provider of another place that
# speaks the Responses API.
#
# Each turn under way is a Claude Code process of some 300 MB: give it 2 GB
# of memory for four at once. The Claude Code that the SDK carries is the
# one an environment needs, or newer: after a build that brought a newer one,
# an environment may need its engine installed again (Ambientes, Instalar
# motor).
FROM node:24-bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tini tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && useradd -u 10001 -m -d /home/nexus nexus && mkdir -p /data /app && chown nexus /data
WORKDIR /app
COPY deploy/motor/package.json deploy/motor/package-lock.json ./
RUN npm ci --omit=dev --no-audit --no-fund
# The engines are always the newest there is when this is built, as their
# owner here wants, and never a version written down: what the registry
# says is the newest of each is fetched first, so that a build after a new
# version doesn't reuse the layer of the one before.
ADD https://registry.npmjs.org/@anthropic-ai/claude-agent-sdk/latest /tmp/newest/claude.json
ADD https://registry.npmjs.org/@openai/codex-sdk/latest /tmp/newest/codex.json
RUN npm install --no-save --omit=dev --no-audit --no-fund @anthropic-ai/claude-agent-sdk@latest @openai/codex-sdk@latest \
 && npm cache clean --force && rm -rf /tmp/newest
# OpenCode is installed in a folder of its own: it brings a Claude Agent SDK
# of the version it wants, and beside another version of it each of
# OpenCode's packages would carry its own copy, a gigabyte more.
ADD https://registry.npmjs.org/@opencode/sdk/latest /tmp/newest/opencode.json
RUN mkdir /app/opencode && cd /app/opencode && echo '{"private":true,"type":"module"}' > package.json \
 && npm install --omit=dev --no-audit --no-fund @opencode/sdk@latest \
 && npm cache clean --force && rm -rf /tmp/newest
COPY deploy/motor/opencode.mjs deploy/motor/network.mjs ./opencode/
# Antigravity is Google's agy command, a program of its own: the newest
# there is, as its installer takes it, checked against the manifest's sum.
COPY deploy/motor/install-agy.mjs /tmp/
ADD https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/linux_amd64.json /tmp/newest/agy.json
RUN node /tmp/install-agy.mjs /tmp/newest/agy.json /app/antigravity && rm -rf /tmp/newest /tmp/install-agy.mjs
COPY deploy/motor/server.mjs deploy/motor/codex.mjs deploy/motor/antigravity.mjs deploy/motor/claude-account.mjs deploy/motor/network.mjs ./
USER 10001
ENV NODE_ENV=production TZ=America/Sao_Paulo NEXUS_ENGINE_PORT=9444 NEXUS_ENGINE_DATA=/data
VOLUME /data
EXPOSE 9444
ENTRYPOINT ["tini", "--"]
CMD ["node", "server.mjs"]
