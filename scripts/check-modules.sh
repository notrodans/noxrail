#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
root=$PWD
modules=$(scripts/modules.sh)
mode=${1:?verify, lint, test, race, build or vuln expected}
case "$mode" in test|race) command -v redis-server >/dev/null || { echo 'redis-server is required for the Redis contract tests' >&2; exit 1; } ;; esac
case "$mode" in
    test|race)
        if ! command -v initdb >/dev/null && ! { command -v pg_config >/dev/null && [[ -x "$(pg_config --bindir)/initdb" ]]; }; then
            echo 'PostgreSQL server binaries are required for isolated SQL contract tests' >&2
            exit 1
        fi
        ;;
esac
while IFS= read -r dir; do
    (
        cd "$dir"
        export GOWORK=off
        printf '\n== %s: %s ==\n' "$dir" "$mode"
        case "$mode" in
            verify)
                go mod edit -json | jq -e '((.Replace // []) | length) == 0' >/dev/null || { echo 'Released modules must not contain replace directives' >&2; exit 1; }
                go mod tidy -diff
                go mod verify
                ;;
            lint) GOWORK="$root/go.work" "${GOLANGCI_LINT:-golangci-lint}" run --config "$root/.golangci.yml" ./... ;;
            test)
                go test -mod=readonly -count=1 ./...
                # Standalone examples run above. Candidate examples also exercise the
                # bot module during its instrumented workspace test.
                if [[ "$dir" == examples/* ]]; then exit 0; fi
                mkdir -p "$root/.tools/coverage"
                # Instrument production packages across package-level tests; neither
                # example executables nor the test-only contract harness inflate totals.
                coverpkg=$(GOWORK="$root/go.work" go list -mod=readonly -f '{{if ne .Name "main"}}{{.ImportPath}}{{end}}' ./... | awk 'NF && !/\/examples(\/|$)/ && !/\/dialogue\/storetest(\/|$)/ && !/\/testkit(\/|$)/' | paste -sd, -)
                [[ -n "$coverpkg" ]] || { echo "No production packages in $dir" >&2; exit 1; }
                targets=(./...)
                if [[ "$dir" == telegram/bot ]]; then
                    while IFS= read -r example; do
                        if [[ "$example" == examples/* ]]; then targets+=("$root/$example/..."); fi
                    done <<< "$modules"
                fi
                GOWORK="$root/go.work" go test -mod=readonly -count=1 -covermode=atomic -coverpkg="$coverpkg" -coverprofile="$root/.tools/coverage/${dir//\//-}.cover.out" "${targets[@]}"
                ;;
            race)
                go test -mod=readonly -race -count=1 ./...
                GOWORK="$root/go.work" go test -mod=readonly -race -count=1 ./...
                ;;
            build)
                go build -mod=readonly ./...
                GOWORK="$root/go.work" go build -mod=readonly ./...
                ;;
            vuln)
                # Invoke the selected compiler directly rather than a wrapper whose
                # exec may otherwise report a different toolchain to go/packages.
                goroot=$(go env GOROOT)
                PATH="$goroot/bin:$PATH" GOTOOLCHAIN=local "${GOVULNCHECK:-govulncheck}" ./...
                ;;
            *) echo "unknown module check: $mode" >&2; exit 2 ;;
        esac
    )
done <<< "$modules"
