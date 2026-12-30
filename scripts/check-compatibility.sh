#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
root=$PWD
modules=$(scripts/modules.sh)
command -v redis-server >/dev/null || { echo 'redis-server is required for reverse compatibility tests' >&2; exit 1; }
if ! command -v initdb >/dev/null && ! { command -v pg_config >/dev/null && [[ -x "$(pg_config --bindir)/initdb" ]]; }; then
    echo 'PostgreSQL server binaries are required for isolated SQL contract tests' >&2
    exit 1
fi
api=${APIDIFF:-apidiff}
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export GOWORK=off GOFLAGS=-mod=readonly

# Compare against the highest published stable tag for each independently versioned module.
# Full checkout history/tags are required in CI; a new module has no API baseline yet.
while IFS= read -r dir; do
    [[ "$dir" == examples/* ]] && continue
    version=$(git tag --list "$dir/v*" | sed "s#^$dir/##" | awk '/^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$/' | sort -V | tail -1)
    if [[ -z "$version" ]]; then
        echo "$dir: first release, no API baseline"
        continue
    fi
    module=$(cd "$dir" && go list -m -f '{{.Path}}')
    published=$(cd "$tmp" && go mod download -json "$module@$version" | jq -er '.Dir')
    printf '\n== %s: API against %s ==\n' "$dir" "$version"
    (cd "$published" && "$api" -m -w "$tmp/old.api" "$module")
    (cd "$dir" && "$api" -m -w "$tmp/new.api" "$module")
    # apidiff prints incompatibilities but returns success for a valid comparison;
    # its output must be empty, not merely exit status zero.
    incompatible=$("$api" -m -incompatible "$tmp/old.api" "$tmp/new.api")
    # v0.3.0 shipped exactly six executable examples inside the bot module.
    # They moved to standalone apps in examples/; no library package is excluded.
    if [[ "$dir" == telegram/bot && "$version" == v0.3.0 ]]; then
        incompatible=$(printf '%s\n' "$incompatible" | awk '!/^- package github[.]com\/notrodans\/noxrail\/telegram\/bot\/examples\/(dialogue|dice|echo|faq|inline-search|media-group): removed$/')
    fi
    if [[ -n "$incompatible" ]]; then
        printf '%s: incompatible API changes:\n%s\n' "$dir" "$incompatible" >&2
        exit 1
    fi
    printf '%s: API compatible\n' "$dir"

    case "$dir" in
        telegram/store/*)
            # Run the actual released adapter with the candidate bot module.
            # A local replace is permitted only inside this disposable consumer copy.
            consumer="$tmp/$(basename "$dir")"
            cp -R "$published" "$consumer"
            chmod -R u+w "$consumer"
            (
                cd "$consumer"
                go mod edit -replace "github.com/notrodans/noxrail/telegram/bot=$root/telegram/bot"
                GOFLAGS='' go mod tidy
                go test -mod=readonly -race -count=1 ./...
            )
            ;;
    esac
done <<< "$modules"
