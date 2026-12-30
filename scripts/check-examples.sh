#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
root=$PWD
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
(cd cli && GOWORK=off go run -mod=readonly ./cmd/noxrail new bot --module github.com/notrodans/noxrail/examples/echo "$tmp/echo")
version=$(cd "$tmp/echo" && GOWORK=off go list -m -f '{{.Version}}' github.com/notrodans/noxrail/telegram/bot)
for example in "$root"/examples/*; do
    [[ -d "$example" ]] || continue
    name=$(basename "$example")
    for file in air.toml mise.toml .env.example .gitignore AGENTS.md VOCABULARY.md Dockerfile .dockerignore; do
        if ! cmp -s "$tmp/echo/$file" "$example/$file"; then
            echo "Example $name: $file differs from the bot template" >&2
            exit 1
        fi
    done
    (
        cd "$example"
        [[ "$(GOWORK=off go list -m -f '{{.Path}}')" == "github.com/notrodans/noxrail/examples/$name" ]]
        [[ "$(GOWORK=off go list -m -f '{{.Version}}' github.com/notrodans/noxrail/telegram/bot)" == "$version" ]]
    )
done
for name in bot/bot.go bot/bot_test.go main.go go.mod go.sum; do
    cmp "$tmp/echo/$name" "$root/examples/echo/$name"
done
printf 'Standalone examples match generated configuration and pin %s\n' "$version"
