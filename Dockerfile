FROM node:26-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web .
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /web/dist web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /nexus ./cmd/nexus

# What makes video of the browsers' live pictures, whole in one file.
FROM alpine:3 AS film
RUN apk add --no-cache gcc musl-dev x264-dev libjpeg-turbo-dev libjpeg-turbo-static
COPY deploy/film/film.c /
RUN gcc -O2 -Wall -Wextra -static -s -o /nexus-film /film.c -lx264 -lturbojpeg -lm

# Alpine, for a shell to run "nexus user add", with Deno for the sentinels.
FROM denoland/deno:alpine-2.9.7
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /nexus /usr/local/bin/nexus
COPY --from=film /nexus-film /usr/local/bin/nexus-film
USER nobody
ENV NEXUS_ADDR=:8080 TZ=America/Sao_Paulo NEXUS_DENO=/bin/deno NEXUS_DENO_DIR=/tmp/nexus-deno
EXPOSE 8080
ENTRYPOINT []
CMD ["nexus"]
