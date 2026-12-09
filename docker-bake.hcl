# Copyright (C) 2026 Tizian Bahr
# SPDX-License-Identifier: GPL-3.0-or-later

# image    the site built from source, for this platform
# dist     an existing build/ instead (`just build` first)
# release  dist for every published platform, pushed by the release workflow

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
  contexts = {
    site = "build"
  }
}

# Filled by docker/metadata-action's bake file in the release workflow.
target "docker-metadata-action" {}

target "release" {
  inherits  = ["dist", "docker-metadata-action"]
  platforms = ["linux/amd64", "linux/arm64", "linux/riscv64"]
  attest = [
    "type=provenance,mode=max",
    "type=sbom",
  ]
}
