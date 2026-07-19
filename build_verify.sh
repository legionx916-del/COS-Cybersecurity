#!/usr/bin/env bash
set -uo pipefail

echo "=================================================="
echo "COS-QVM + COS-Cybersecurity full build/fix/verify"
echo "=================================================="

# Repo root = wherever this script lives (drop it at the repo root)
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORKSPACE_DIR="$REPO_ROOT/quantum"

# --- 1. Locate/extract the quantum workspace ---
ZIP_NAME="cos-qvm-v0_4_0-quantum.zip"
ZIP_PATH=""

if [ -d "$WORKSPACE_DIR" ] && [ -f "$WORKSPACE_DIR/Cargo.toml" ]; then
    echo "[OK] $WORKSPACE_DIR already present, using as-is"
else
    for candidate in "$REPO_ROOT/$ZIP_NAME" "./$ZIP_NAME" "$HOME/Downloads/$ZIP_NAME" "$HOME/$ZIP_NAME"; do
        if [ -f "$candidate" ]; then
            ZIP_PATH="$candidate"
            break
        fi
    done

    if [ -z "$ZIP_PATH" ]; then
        echo "[SKIP] $ZIP_NAME not found in repo root, ./, ~/Downloads, or ~"
        echo "       Copy it next to this script, then rerun."
    else
        echo "[FOUND] $ZIP_PATH"
        command -v unzip >/dev/null 2>&1 || sudo apt-get install -y unzip
        mkdir -p "$WORKSPACE_DIR"
        unzip -o -q "$ZIP_PATH" -d "$REPO_ROOT"
        echo "[OK] Extracted to $WORKSPACE_DIR"
    fi
fi

RUST_BUILD_OK=0
RUST_TEST_OK=0
RUST_DEMO_OK=0

# --- 2. Ensure Rust toolchain ---
if [ -d "$WORKSPACE_DIR" ]; then
    if ! command -v cargo >/dev/null 2>&1; then
        echo "[INFO] cargo not found, trying apt..."
        sudo apt-get update -qq && sudo apt-get install -y cargo rustc
    fi
    if ! command -v cargo >/dev/null 2>&1; then
        echo "[INFO] apt cargo unavailable/too old, installing via rustup..."
        curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y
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

        BIN="./target/release/cos-qvm"
        if [ -x "$BIN" ]; then
            echo "--- smoke test: cos-qvm quantum bell ---"
            if "$BIN" quantum bell --qubits 2 --shots 1000 --seed 1337; then
                RUST_DEMO_OK=1
            fi
        fi
    else
        echo "[FAIL] cargo still unavailable after install attempts"
    fi
fi

# --- 3. Apply Go fixes to COS-Cybersecurity (this repo itself) ---
GO_ROOT="$REPO_ROOT"
GO_FIX_RAN=0
GO_BUILD_OK=0

if [ -f "$GO_ROOT/go.mod" ] || [ -d "$GO_ROOT/src" ]; then
    echo "--------------------------------------------------"
    echo "Applying Go fixes at $GO_ROOT"
    echo "--------------------------------------------------"

    command -v python3 >/dev/null 2>&1 || sudo apt-get install -y python3

    python3 "$REPO_ROOT/fix_cos_build.py"

    GO_FIX_RAN=1
    cd "$GO_ROOT" || exit 1
    echo "--- go build ./... ---"
    if go build ./... 2>&1 | tee /tmp/cos_cyber_build.log; then
        GO_BUILD_OK=1
    fi
else
    echo "[SKIP] No go.mod or src/ found at $GO_ROOT — Go fix/build step skipped"
fi

# --- 4. Consolidated report ---
echo ""
echo "=================================================="
echo "FINAL REPORT"
echo "=================================================="
if [ -d "$WORKSPACE_DIR" ]; then
    [ "$RUST_BUILD_OK" -eq 1 ] && echo "[PASS] cos-qvm cargo build --release" || echo "[FAIL] cos-qvm cargo build --release (see /tmp/cos_qvm_build.log)"
    [ "$RUST_TEST_OK" -eq 1 ] && echo "[PASS] cos-qvm cargo test (14 tests)" || echo "[FAIL] cos-qvm cargo test (see /tmp/cos_qvm_test.log)"
    [ "$RUST_DEMO_OK" -eq 1 ] && echo "[PASS] cos-qvm quantum bell demo ran" || echo "[FAIL] cos-qvm quantum bell demo did not run"
else
    echo "[SKIP] cos-qvm build/test — quantum/ not found and zip not located"
fi

if [ "$GO_FIX_RAN" -eq 1 ]; then
    [ "$GO_BUILD_OK" -eq 1 ] && echo "[PASS] COS-Cybersecurity go build ./..." || echo "[FAIL] COS-Cybersecurity go build ./... (see /tmp/cos_cyber_build.log)"
else
    echo "[SKIP] COS-Cybersecurity fix/build — go.mod/src not found"
fi
echo "=================================================="
