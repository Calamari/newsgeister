# The development image of the app service (docker-compose.yml, `make start`):
# Go and Node only. The source is mounted at /app, so changes reload without a
# rebuild; node_modules and the Go caches live in volumes.
FROM golang:1.27-trixie AS go

FROM node:22-trixie
COPY --from=go /usr/local/go /usr/local/go

# The container runs as the host user (HOST_UID), who has no home directory
# here, so every cache gets a path that user may write.
ENV PATH=/usr/local/go/bin:/cache/go/bin:$PATH \
    HOME=/tmp \
    GOPATH=/cache/go \
    GOCACHE=/cache/go-build \
    GOFLAGS=-modcacherw \
    npm_config_cache=/cache/npm \
    npm_config_update_notifier=false

# New volumes copy these directories, with their mode, from the image.
RUN mkdir -p /cache /app/node_modules && chmod 1777 /cache /app/node_modules

WORKDIR /app
