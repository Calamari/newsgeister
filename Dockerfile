# syntax=docker/dockerfile:1.7
#
# The NewsGeister image: the program (once, as web, with worker, fetcher
# and eval linked to it: the name picks the program, entry.Args) and the
# built frontend on Alpine, with the PostgreSQL 17 client tools the backups
# need. One image runs every process of deploy/compose.yml; the command
# picks the process. docs/how-to/deploy.md.
#
# Build:  docker build -t newsgeister:VERSION --build-arg APP_VERSION=VERSION .
#
# Behind a TLS-intercepting proxy, give its CA as a build secret
# (--secret id=ca,src=/path/to/ca-bundle.crt); it is used for the
# downloads only and never lands in a layer.

ARG GO_VERSION=1.27.5
ARG NODE_VERSION=22
ARG ALPINE_VERSION=3.23

FROM node:${NODE_VERSION}-alpine AS assets
WORKDIR /src
COPY package.json package-lock.json ./
RUN --mount=type=secret,id=ca,required=false \
    --mount=type=cache,target=/root/.npm \
    if [ -f /run/secrets/ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/ca; fi; \
    npm ci --no-audit --no-fund
COPY vite.config.ts tsconfig.json ./
COPY resources ./resources
COPY public ./public
RUN npm run build

FROM golang:${GO_VERSION}-alpine AS binaries
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod go.sum ./
RUN --mount=type=secret,id=ca,required=false \
    --mount=type=cache,target=/go/pkg/mod \
    if [ -f /run/secrets/ca ]; then export SSL_CERT_FILE=/run/secrets/ca; fi; \
    go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -ldflags='-s -w' -o /out/web ./cmd/web && \
    for b in worker fetcher eval; do ln -s web /out/$b; done && \
    go build -ldflags='-s -w' -o /out/age-keygen filippo.io/age/cmd/age-keygen

FROM alpine:${ALPINE_VERSION}
# pg_dump and pg_restore of the server's major version (backups), the time
# zones (digests go out at each person's local time) and the CA roots.
RUN --mount=type=secret,id=ca,required=false \
    set -e; \
    if [ -f /run/secrets/ca ]; then \
        cp /etc/ssl/certs/ca-certificates.crt /tmp/roots.crt; \
        cat /run/secrets/ca >> /etc/ssl/certs/ca-certificates.crt; \
        sed -i 's#^http://#https://#' /etc/apk/repositories; \
    fi; \
    apk add --no-cache postgresql17-client tzdata ca-certificates; \
    if [ -f /tmp/roots.crt ]; then mv /tmp/roots.crt /etc/ssl/certs/ca-certificates.crt; fi; \
    addgroup -S -g 10001 app && adduser -S -D -H -u 10001 -G app app
WORKDIR /app
COPY --from=binaries /out/ /usr/local/bin/
COPY --from=assets /src/public ./public
RUN mkdir -p storage/app storage/framework storage/logs && chown -R app:app storage
ARG APP_VERSION=dev
ENV APP_BASE_PATH=/app \
    APP_VERSION=${APP_VERSION} \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=8000 \
    LOG_FORMAT=json
USER app
EXPOSE 8000
STOPSIGNAL SIGTERM
CMD ["web"]
