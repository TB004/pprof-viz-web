# Copyright (C) 2026 Tizian Bahr
# SPDX-License-Identifier: GPL-3.0-or-later

# Build through docker-bake.hcl, e.g. `docker buildx bake --load image`. Both
# build stages run on the build platform, so multi-arch builds need no emulation.

ARG BUN_VERSION=1.4.5
ARG GO_VERSION=1.27.4

FROM --platform=$BUILDPLATFORM docker.io/oven/bun:${BUN_VERSION}-alpine AS site-build
WORKDIR /app
COPY package.json bun.lock ./
RUN bun install --frozen-lockfile
COPY . .
RUN bun run build

# Replaced by the local build/ in the `dist` and `release` bake targets.
FROM scratch AS site
COPY --from=site-build /app/build /

FROM --platform=$BUILDPLATFORM docker.io/library/golang:${GO_VERSION}-alpine AS server
WORKDIR /src
COPY server/ ./
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod \
	--mount=type=cache,target=/root/.cache/go-build \
	CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
	go build -trimpath -ldflags="-s -w" -o /out/pprof-viz-web .

FROM scratch
COPY --from=server /out/pprof-viz-web /pprof-viz-web
COPY --from=site / /srv

LABEL org.opencontainers.image.source=https://github.com/TB004/pprof-viz-web
LABEL org.opencontainers.image.description="A self-hostable, installable web dashboard for visualizing Go runtime telemetry in real time."
LABEL org.opencontainers.image.licenses=GPL-3.0-or-later

USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD ["/pprof-viz-web", "healthcheck"]
ENTRYPOINT ["/pprof-viz-web"]
