#!/usr/bin/env bash
# The local equivalent of .github/workflows/ci.yml.
#
# Why a script and not "just run the CI": the CI cannot be triggered from this
# machine, so the only honest claim is "these commands passed locally". Keeping
# them in one file means the claim names exactly what ran.
#
# Every step is recorded with its own exit code. A step whose tool is missing is
# reported as SKIP (and counted), never as a pass: `node` absent is not
# "the frontend is fine".
#
# Usage:
#   bash scripts/gate.sh              # build, vet, test, race, vuln, encoding, secrets
#   WITH_NODE=1 bash scripts/gate.sh  # + frontend syntax
#   WITH_FFMPEG=1 bash scripts/gate.sh # + real-media tests
#   WITH_DOCKER=1 bash scripts/gate.sh # + image build and no-camera smoke
set -u

cd "$(dirname "$0")/.." || exit 2
out=${GATE_LOG:-runs/gate.log}
mkdir -p "$(dirname "$out")"
: >"$out"

fail=0
skip=0

run() {
    name=$1
    shift
    printf -- '--- %s ---\n' "$name" >>"$out"
    if "$@" >>"$out" 2>&1; then
        printf -- '--- %s exit 0 ---\n' "$name" | tee -a "$out" >/dev/null
        echo "PASS $name"
    else
        code=$?
        printf -- '--- %s exit %s ---\n' "$name" "$code" >>"$out"
        echo "FAIL $name (exit $code)"
        fail=$((fail + 1))
    fi
}

skipped() {
    echo "SKIP $1 ($2)"
    printf -- '--- %s SKIP: %s ---\n' "$1" "$2" >>"$out"
    skip=$((skip + 1))
}

run encoding python3 scripts/check_encoding.py
run secrets python3 scripts/check_secrets.py
# Round 72 (KJ-R70-009): static frontend asset checks (undefined CSS vars,
# raw colours outside tokens.css, HTML asset links, sw.js SHELL_ASSETS).
run frontend-assets python3 scripts/check_frontend_assets.py
run build env CGO_ENABLED=1 go build ./...
run vet go vet ./...
run test go test -count=1 ./...
run race go test -race -count=1 ./internal/store/ ./internal/runtime/ ./internal/httpapi/ ./internal/hub/
run govulncheck bash -c 'go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...'

if [ "${WITH_NODE:-0}" = "1" ]; then
    run js-syntax python3 scripts/check_js_syntax.py
    run js-imports python3 scripts/check_js_imports.py
    # Round 72 (KJ-R70-009): the node --test suites (lensstate, player,
    # coordinator, workbench, workspace, theme, eventclip). A missing node is
    # a SKIP, never a PASS — the caller decides whether to install node.
    if command -v node >/dev/null 2>&1; then
        run frontend-tests node --test \
            scripts/testing/lensstate_test.mjs \
            scripts/testing/player_test.mjs \
            scripts/testing/coordinator_test.mjs \
            scripts/testing/workbench_test.mjs \
            scripts/testing/workspace_test.mjs \
            scripts/testing/theme_test.mjs \
            scripts/testing/eventclip_test.mjs \
            scripts/testing/eventnav_test.mjs
    else
        skipped frontend-tests "node not found in PATH (frontend unit tests not run)"
    fi
else
    skipped js-syntax "WITH_NODE=0 (node syntax check not requested)"
    skipped js-imports "WITH_NODE=0 (module import check not requested)"
    skipped frontend-tests "WITH_NODE=0 (frontend unit tests not requested)"
fi

if [ "${WITH_FFMPEG:-0}" = "1" ]; then
    run media go test ./internal/runtime/ -run 'TestFrameAt' -count=1 -v
else
    skipped media "WITH_FFMPEG=0 (ffmpeg media tests not requested)"
fi

if [ "${WITH_DOCKER:-0}" = "1" ]; then
    run docker-build docker build --build-arg VERSION="local-$(git rev-parse --short HEAD)" \
        --build-arg COMMIT="$(git rev-parse --short HEAD)" -t kanjia:gate .
    run docker-version docker run --rm kanjia:gate -version
else
    skipped docker "WITH_DOCKER=0 (image build not requested)"
fi

echo
echo "gate: fail=$fail skip=$skip log=$out"
[ "$fail" -eq 0 ] || exit 1
