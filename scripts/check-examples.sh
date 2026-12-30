#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
root=$PWD
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
printf 'module github.com/notrodans/noxrail/telegram/bot\n\ngo 1.26.12\n' > "$tmp/go.mod"
mkdir "$tmp/examples"
(cd cli && GOWORK=off go run -mod=readonly ./cmd/noxrail new bot --context "$tmp/examples/echo")
for example in "$root"/telegram/bot/examples/*; do
    [[ -d "$example" ]] || continue
    for name in air.toml mise.toml .env.example .gitignore AGENTS.md VOCABULARY.md; do
        if ! cmp -s "$tmp/examples/echo/$name" "$example/$name"; then
            echo "Example $(basename "$example"): $name differs from the bot template" >&2
            exit 1
        fi
    done
done
for name in bot/bot.go bot/bot_test.go main.go; do
    cmp "$tmp/examples/echo/$name" "$root/telegram/bot/examples/echo/$name"
done
printf 'Example development configuration matches generated projects\n'
