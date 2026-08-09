ARG NODE_IMAGE=node:24.16.0-alpine3.24
ARG GO_IMAGE=golang:1.26.5-alpine3.24
ARG RUNTIME_IMAGE=alpine:3.24.1

FROM ${NODE_IMAGE} AS frontend-build
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; else npm install --no-audit --no-fund; fi
COPY frontend/ ./
RUN npm run check && npm run build

FROM ${GO_IMAGE} AS backend-build
RUN apk add --no-cache build-base sqlite-dev
WORKDIR /src/backend
COPY backend/go.mod ./
COPY backend/ ./
RUN rm -rf cmd/server/webdist && mkdir -p cmd/server/webdist
COPY --from=frontend-build /src/frontend/dist/ ./cmd/server/webdist/
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=1 go test ./... \
 && CGO_ENABLED=1 go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o /out/microgarden ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/microgarden-agent ./cmd/agent \
 && CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w" \
    -o /out/microgarden-static ./cmd/staticserver \
 && CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w" \
    -o /out/microgarden-probe ./cmd/probe

FROM ${RUNTIME_IMAGE}
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
LABEL org.opencontainers.image.title="microgarden" \
      org.opencontainers.image.description="A small private application control plane" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}"
RUN apk add --no-cache ca-certificates sqlite-libs tzdata \
 && addgroup -g 10001 -S microgarden \
 && adduser -u 10001 -S -D -H -G microgarden microgarden \
 && mkdir -p /srv/microgarden/control/backups /srv/microgarden/releases \
 && chown -R microgarden:microgarden /srv/microgarden/control /srv/microgarden/releases
COPY --from=backend-build /out/microgarden /usr/local/bin/microgarden
COPY --from=backend-build /out/microgarden-agent /usr/local/bin/microgarden-agent
COPY --from=backend-build /out/microgarden-static /usr/local/bin/microgarden-static
COPY --from=backend-build /out/microgarden-probe /usr/local/bin/microgarden-probe
WORKDIR /app
USER 10001:10001
ENV ADDR=:8080 DATA_DIR=/srv/microgarden/control RELEASES_DIR=/srv/microgarden/releases APP_ENV=production COOKIE_SECURE=true LOG_FORMAT=json HOME=/tmp TMPDIR=/tmp
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/microgarden"]
