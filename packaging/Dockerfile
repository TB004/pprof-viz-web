# Copyright (C) 2026 Tizian Bahr
# SPDX-License-Identifier: GPL-3.0-or-later

# Build it through `docker buildx bake` (see docker-bake.hcl), which picks the
# target platforms and where the site comes from:
#
#   docker buildx bake --load image   # site built from source
#   docker buildx bake --load dist    # site taken from an existing build/
#
# The image is a static Go binary on scratch. It speaks plain HTTP on port 8080
# and is meant to sit behind a reverse proxy that terminates TLS: serving over
# plain HTTP on anything other than localhost leaves the browser without a
# secure context, which disables the service worker and persistent storage.
#
# Nothing runs on the target platform. The site is the same files on every
# architecture and Go cross-compiles, so both build stages run on the builder's
# own platform and a multi-arch build needs no emulation.

ARG BUN_VERSION=1.4.5
ARG GO_VERSION=1.27.4

FROM --platform=$BUILDPLATFORM docker.io/oven/bun:${BUN_VERSION}-alpine AS site-build
WORKDIR /app
COPY package.json bun.lock ./
RUN bun install --frozen-lockfile
COPY . .
RUN bun run build

# The static site at the root of an otherwise empty stage. The `dist` bake
# target replaces this stage with the local build/ directory, which skips the
# Bun stage entirely.
FROM scratch AS site
COPY --from=site-build /app/build /

FROM --platform=$BUILDPLATFORM docker.io/library/golang:${GO_VERSION}-alpine AS server
WORKDIR /src
COPY server/ ./
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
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
