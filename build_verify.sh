#!/usr/bin/env bash
#
# COS-QVM + COS-Cybersecurity + operator console: build, test and verify.
#
# Run from the repository root. Exits non-zero if any required stage fails.
set -uo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORKSPACE_DIR="$REPO_ROOT/quantum"

RUST_BUILD_OK=0
RUST_TEST_OK=0
RUST_DEMO_OK=0
GO_VET_OK=0
GO_TEST_OK=0
GO_BUILD_OK=0
WEB_TYPECHECK_OK=0
WEB_BUILD_OK=0

# --- 1. Rust: cos-qvm ---
if [ -f "$WORKSPACE_DIR/Cargo.toml" ]; then
    if ! command -v cargo >/dev/null 2>&1; then
        echo "[INFO] cargo not found, installing via rustup..."
        curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal
        # shellcheck disable=SC1090
        source "$HOME/.cargo/env"
    fi

    if command -v cargo >/dev/null 2>&1; then
        cd "$WORKSPACE_DIR" || exit 1

        echo "--- cargo build --release --workspace ---"
        if cargo build --release --workspace 2>&1 | tee /tmp/cos_qvm_build.log; then
            RUST_BUILD_OK=1
        fi

        echo "--- cargo test --workspace --features test-utils ---"
        if cargo test --workspace --features test-utils 2>&1 | tee /tmp/cos_qvm_test.log; then
            RUST_TEST_OK=1
        fi

        BIN="$WORKSPACE_DIR/target/release/cos-qvm"
        if [ -x "$BIN" ]; then
            echo "--- smoke test: cos-qvm quantum bell ---"
            if "$BIN" quantum bell --qubits 2 --shots 1000 --seed 1337; then
                RUST_DEMO_OK=1
            fi
        fi
    else
        echo "[FAIL] cargo still unavailable after install attempts"
    fi
else
    echo "[SKIP] quantum/ workspace not found"
fi

# --- 2. Go: single root module ---
cd "$REPO_ROOT" || exit 1
if [ -f "$REPO_ROOT/go.mod" ]; then
    if ! command -v go >/dev/null 2>&1; then
        echo "[FAIL] go toolchain not found on PATH"
    else
        echo "--- go vet ./... ---"
        if go vet ./... 2>&1 | tee /tmp/cos_cyber_vet.log; then
            GO_VET_OK=1
        fi

        echo "--- go test ./... ---"
        if go test ./... 2>&1 | tee /tmp/cos_cyber_test.log; then
            GO_TEST_OK=1
        fi

        echo "--- go build ./... ---"
        if go build ./... 2>&1 | tee /tmp/cos_cyber_build.log; then
            GO_BUILD_OK=1
        fi
    fi
else
    echo "[SKIP] go.mod not found"
fi

# --- 3. Web console ---
if [ -f "$REPO_ROOT/package.json" ]; then
    if command -v npm >/dev/null 2>&1; then
        echo "--- npm ci && typecheck && build ---"
        if npm ci 2>&1 | tail -5; then
            if npx tsc --noEmit 2>&1 | tee /tmp/cos_web_typecheck.log; then
                WEB_TYPECHECK_OK=1
            fi
            if npm run build 2>&1 | tee /tmp/cos_web_build.log; then
                WEB_BUILD_OK=1
            fi
        else
            echo "[FAIL] npm ci failed"
        fi
    else
        echo "[SKIP] npm not found"
    fi
else
    echo "[SKIP] package.json not found"
fi

# --- 4. Report ---
echo ""
echo "=================================================="
echo "FINAL REPORT"
echo "=================================================="
report() { [ "$1" -eq 1 ] && echo "[PASS] $2" || echo "[FAIL] $2"; }

report "$RUST_BUILD_OK"  "cos-qvm cargo build --release"
report "$RUST_TEST_OK"   "cos-qvm cargo test"
report "$RUST_DEMO_OK"   "cos-qvm quantum bell demo ran"
report "$GO_VET_OK"      "go vet ./..."
report "$GO_TEST_OK"     "go test ./..."
report "$GO_BUILD_OK"    "go build ./..."
report "$WEB_TYPECHECK_OK" "web console typecheck"
report "$WEB_BUILD_OK"   "web console production build"
echo "=================================================="

if [ "$RUST_BUILD_OK$RUST_TEST_OK$RUST_DEMO_OK$GO_VET_OK$GO_TEST_OK$GO_BUILD_OK$WEB_TYPECHECK_OK$WEB_BUILD_OK" != "11111111" ]; then
    exit 1
fi
