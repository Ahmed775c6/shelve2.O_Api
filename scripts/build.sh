#!/usr/bin/env sh
set -eu

root_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root_dir"

(cd internal/api/usage_next && pnpm build)

mkdir -p bin
go build -o bin/shelve ./cmd/shelve
