#!/data/data/com.termux/files/usr/bin/bash
# COS-QVM v0.4.0 verification pipeline.
# Run from inside the ubuntu proot at /COS/quantum, or anywhere the
# quantum/ workspace lives, once Rust is installed:
#   pkg install rust   (Termux)  /  apt install cargo  (Ubuntu proot)

set -e

echo "== 1. Lock dependency graph =="
cargo generate-lockfile

echo "== 2. Format check =="
cargo fmt --all --check || cargo fmt --all

echo "== 3. Clippy (zero warnings, all features) =="
cargo clippy --workspace --all-targets --all-features -- -D warnings

echo "== 4. Standard test suite =="
cargo test --workspace --locked

echo "== 5. Feature-gated numerical/regression suite =="
cargo test -p cos-statevector --features test-utils --locked

echo "== 6. Release build =="
cargo build --release --locked

echo "== 7. Identity check =="
./target/release/cos-qvm --version

echo "== Done. Try: =="
echo "./target/release/cos-qvm quantum bell --qubits 2 --shots 1000 --seed 1337"
echo "./target/release/cos-qvm hardware profile"
