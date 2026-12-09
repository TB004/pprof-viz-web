# Copyright (C) 2026 Tizian Bahr
# SPDX-License-Identifier: GPL-3.0-or-later

# Container image builds, run with `docker buildx bake <target>`.
#
#   image    the site built from source, for the platform you are on
#   dist     the same, packaging an existing build/ instead (`just build` first)
#   release  dist for every published platform, with provenance and an SBOM;
#            the release workflow adds tags and labels and pushes it

variable "TAG" {
  default = "pprof-viz-web"
}

group "default" {
  targets = ["image"]
}

target "image" {
  context    = "."
  dockerfile = "packaging/Dockerfile"
  tags       = [TAG]
}

target "dist" {
  inherits = ["image"]
  # Replaces the Dockerfile's `site` stage, so the Bun build never runs.
  contexts = {
    site = "build"
  }
}

# Empty here; in CI, docker/metadata-action writes a bake file defining it with
# the release's tags and OCI labels, passed after this one with a second --file.
target "docker-metadata-action" {}

target "release" {
  inherits  = ["dist", "docker-metadata-action"]
  platforms = ["linux/amd64", "linux/arm64", "linux/riscv64"]
  attest = [
    "type=provenance,mode=max",
    "type=sbom",
  ]
}
