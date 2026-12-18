# The browsers that agents drive and people watch: real Chrome, one process
# for each saved browser, kept by "nexus browser-host". Build it from the
# root of the repository: docker build -f deploy/browser/Dockerfile .
#
# It is for the private network only: publish no port. NEXUS_BROWSER_TOKEN is
# what it asks for: give the same to Nexus, with
# NEXUS_BROWSER_URL=http://<this service>:9333. What the browsers save, their
# logins above all, is in /data: keep it in a volume, and treat it as the
# passwords themselves, since Chrome keeps cookies in plain text there.
#
# Chrome's own sandbox needs what a container doesn't give, so it runs without
# it and the container is what holds a page: it has nothing but the browsers,
# runs as an ordinary user, and its only way out is a proxy that reaches the
# internet and not the local network. Give it 2 GB of memory.
#
# Chrome only moves forward: data that a newer version wrote, an older one
# doesn't open. Change CHROME_VERSION (and its checksum) to a newer one, never
# to an older one.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The web app isn't needed here, but the program is built with its folder.
RUN mkdir -p web/dist && touch web/dist/.gitkeep
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /nexus ./cmd/nexus

FROM debian:stable-slim
ARG CHROME_VERSION=159.0.8154.58-1
ARG CHROME_SHA256=5ab9d93f3a84a2b1d9b5f40ef0561a5f67a242c073988054654f97ba2fa98e9a
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl tini tzdata fonts-liberation fonts-dejavu-core fonts-noto-color-emoji \
 && curl -fsSL -o /tmp/chrome.deb "https://dl.google.com/linux/chrome/deb/pool/main/g/google-chrome-stable/google-chrome-stable_${CHROME_VERSION}_amd64.deb" \
 && echo "${CHROME_SHA256}  /tmp/chrome.deb" | sha256sum -c - \
 && apt-get install -y --no-install-recommends /tmp/chrome.deb \
 && apt-get purge -y curl && apt-get autoremove -y \
 && rm -rf /tmp/chrome.deb /var/lib/apt/lists/* /etc/apt/sources.list.d/google-chrome.list /etc/cron.daily/google-chrome \
 && useradd -u 10001 -m -d /home/nexus nexus && mkdir -p /data && chown nexus /data
COPY deploy/browser/policy.json /etc/opt/chrome/policies/managed/nexus.json
COPY --from=build /nexus /usr/local/bin/nexus
USER 10001
ENV TZ=America/Sao_Paulo NEXUS_BROWSER_ADDR=:9333 NEXUS_BROWSER_DATA=/data
VOLUME /data
EXPOSE 9333
ENTRYPOINT ["tini", "--"]
CMD ["nexus", "browser-host"]
