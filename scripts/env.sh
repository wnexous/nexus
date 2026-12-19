#!/bin/sh
# Writes .env for docker compose, with a random secret for each service.
# It never overwrites an .env that exists: delete it first to start over
# (and then the volumes too, since the database keeps its first password).
set -eu
cd "$(dirname "$0")/.."
if [ -e .env ]; then
  echo ".env already exists: nothing changed" >&2
  exit 0
fi
secret() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 24
  else
    head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n'
  fi
}
umask 077
cat > .env <<EOF
# Made by scripts/env.sh. Keep it private: these are the services' passwords.
POSTGRES_PASSWORD=$(secret)
S3_SECRET_KEY=$(secret)
NEXUS_ENGINE_TOKEN=$(secret)
NEXUS_BROWSER_TOKEN=$(secret)
NEXUS_SENTINEL_TOKEN=$(secret)
EMBEDDINGS_KEY=$(secret)

# The port Nexus answers on, on this machine only.
NEXUS_PORT=8080
# The address you open Nexus at: links to public files start with it.
NEXUS_PUBLIC_URL=http://localhost:8080
# Time zone of the crons, like America/Sao_Paulo.
TZ=UTC

# Search files by meaning too: uncomment, and start with --profile search.
# EMBEDDINGS_URL=http://embeddings:8080/v1

# Behind a proxy that you trust, the headers in which it tells the caller's
# address (wrong logins are counted by address), like X-Forwarded-For.
# NEXUS_CLIENT_IP_HEADER=

# Nexus asks GitHub every 6 hours whether a newer release is out. off stops it.
# NEXUS_UPDATE_CHECK=off

# Who runs this Nexus and answers for its data, and their email: with both,
# Nexus serves a privacy policy at /privacy and data deletion instructions at
# /data-deletion, which a Meta app needs to go Live.
# NEXUS_OPERATOR_NAME=
# NEXUS_OPERATOR_EMAIL=
EOF
echo "wrote .env"
