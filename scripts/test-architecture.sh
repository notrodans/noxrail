#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
linter=$(command -v golangci-lint)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
cp -R cli examples telegram payments go.work go.work.sum .golangci.yml scripts "$tmp/"

rejects() {
    local description=$1 expected=$2
    shift 2
    if "$@" >"$tmp/probe.log" 2>&1; then
        echo "Gate accepted: $description" >&2
        exit 1
    fi
    grep -Fq "$expected" "$tmp/probe.log" || { cat "$tmp/probe.log" >&2; exit 1; }
    printf 'Rejected as expected: %s\n' "$description"
}

depguard() (
    cd "$tmp/telegram/bot"
    GOWORK="$tmp/go.work" "$linter" run --enable-only=depguard --config "$tmp/.golangci.yml" ./...
)

printf 'package dialogue\nimport _ "github.com/notrodans/noxrail/telegram/bot/ui"\n' > "$tmp/telegram/bot/dialogue/violation.go"
rejects 'dialogue imports UI' "from list 'dialogue-core'" depguard
rm "$tmp/telegram/bot/dialogue/violation.go"

printf 'package callback\nimport _ "github.com/notrodans/noxrail/telegram/bot/dialogue/storetest"\n' > "$tmp/telegram/bot/callback/violation.go"
rejects 'production imports storetest' "from list 'production-no-test-support'" depguard
rm "$tmp/telegram/bot/callback/violation.go"

printf 'package callback\nimport _ "github.com/notrodans/noxrail/telegram/bot/testkit"\n' > "$tmp/telegram/bot/callback/violation.go"
rejects 'production imports testkit' "from list 'production-no-test-support'" depguard
rm "$tmp/telegram/bot/callback/violation.go"

# The financial core must not import a provider or storage package.
printf 'package payments\nimport _ "github.com/notrodans/noxrail/telegram/bot/dialogue"\n' > "$tmp/payments/core/violation.go"
rejects 'payment core imports Telegram' "from list 'payments-core'"     bash -c 'cd "$1/payments/core" && GOWORK="$1/go.work" "$2" run --enable-only=depguard --config "$1/.golangci.yml" ./...' _ "$tmp" "$linter"
rm "$tmp/payments/core/violation.go"

# Stars implements a provider protocol, not application or storage policy.
printf 'package stars\nimport _ "github.com/notrodans/noxrail/payments/store/postgres"\n' > "$tmp/payments/stars/violation.go"
rejects 'Stars imports PostgreSQL' "from list 'payments-stars'" \
    bash -c 'cd "$1/payments/stars" && GOWORK="$1/go.work" "$2" run --enable-only=depguard --config "$1/.golangci.yml" ./...' _ "$tmp" "$linter"
rm "$tmp/payments/stars/violation.go"

# xRocket implements a provider protocol, not application or storage policy.
printf 'package xrocket\nimport _ "github.com/notrodans/noxrail/payments/store/postgres"\n' > "$tmp/payments/xrocket/violation.go"
rejects 'xRocket imports PostgreSQL' "from list 'payments-xrocket'" \
    bash -c 'cd "$1/payments/xrocket" && GOWORK="$1/go.work" "$2" run --enable-only=depguard --config "$1/.golangci.yml" ./...' _ "$tmp" "$linter"
rm "$tmp/payments/xrocket/violation.go"

# An example is an independent consumer, never a dependency of another example.
printf 'package bot\nimport _ "github.com/notrodans/noxrail/examples/dice/bot"\n' > "$tmp/examples/echo/bot/violation.go"
(
    cd "$tmp/examples/echo"
    GOWORK=off go mod edit -require github.com/notrodans/noxrail/examples/dice@v0.0.0 \
        -replace github.com/notrodans/noxrail/examples/dice=../dice
    GOWORK=off go mod tidy
)
rejects 'example imports another example' 'examples/echo: forbidden resolved dependencies' "$tmp/scripts/check-architecture.sh"
rm "$tmp/examples/echo/bot/violation.go"
cp examples/echo/go.mod examples/echo/go.sum "$tmp/examples/echo/"
rejects 'example is not a release module' 'examples are applications, not released modules' \
    "$tmp/scripts/check-release.sh" examples/echo v0.1.0

# A transitive optional dependency must fail the graph check independently.
mkdir -p "$tmp/telegram/bot/internal/probe"
printf 'package probe\nimport _ "go.etcd.io/bbolt"\n' > "$tmp/telegram/bot/internal/probe/probe.go"
printf 'package callback\nimport _ "github.com/notrodans/noxrail/telegram/bot/internal/probe"\n' > "$tmp/telegram/bot/callback/violation.go"
(cd "$tmp/telegram/bot" && GOWORK=off go mod edit -require go.etcd.io/bbolt@v1.4.3 && GOWORK=off go mod tidy)
rejects 'bot pulls bbolt through a helper' 'telegram/bot: forbidden resolved dependencies' "$tmp/scripts/check-architecture.sh"
grep -Fxq 'go.etcd.io/bbolt' "$tmp/probe.log"

rm -rf "$tmp/telegram/bot/internal/probe"
rm "$tmp/telegram/bot/callback/violation.go"
cp telegram/bot/go.mod telegram/bot/go.sum "$tmp/telegram/bot/"

# HTTP Bot API consumers must not acquire gotd even through an indirect package.
mkdir -p "$tmp/telegram/bot/internal/probe"
printf 'package probe\nimport _ "github.com/gotd/td/session"\n' > "$tmp/telegram/bot/internal/probe/probe.go"
printf 'package callback\nimport _ "github.com/notrodans/noxrail/telegram/bot/internal/probe"\n' > "$tmp/telegram/bot/callback/violation.go"
(cd "$tmp/telegram/bot" && GOWORK=off go mod edit -require github.com/gotd/td@v0.166.1 && GOWORK=off go mod tidy)
rejects 'bot pulls gotd through a helper' 'forbidden resolved dependencies:' "$tmp/scripts/check-architecture.sh"
grep -Fxq 'github.com/gotd/td/session' "$tmp/probe.log"

mkdir "$tmp/telegram/unlisted"
printf 'module example.com/unlisted\n\ngo 1.26.12\n' > "$tmp/telegram/unlisted/go.mod"
rejects 'unlisted workspace module' 'Go module inventory does not match go.work' "$tmp/scripts/modules.sh"
