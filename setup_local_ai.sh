#!/usr/bin/env bash
# Optional offline inference. Builds llama.cpp and explains the GGUF step.
set -euo pipefail

COS_HOME="${COS_HOME:-$HOME/COS-Cybersecurity}"
[ -d "$COS_HOME" ] || COS_HOME="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$COS_HOME"

echo "=== Setting up offline/local AI (llama.cpp) ==="
command -v pkg >/dev/null 2>&1 && pkg install -y git cmake clang >/dev/null 2>&1 || true

if [ ! -d "llama.cpp" ]; then
    git clone https://github.com/ggerganov/llama.cpp
fi
cd llama.cpp && cmake -B build && cmake --build build --config Release -j4

echo ""
echo "Build done. You still need a GGUF model file (a few GB)."
echo "Recommended small model: Phi-3-mini-4k-instruct-q4.gguf"
echo "Download it yourself (large file) with, e.g.:"
echo "  curl -L -o $COS_HOME/models/model.gguf <HUGGINGFACE_GGUF_URL>"
echo ""
echo "Then start the local server with:"
echo "  $COS_HOME/llama.cpp/build/bin/llama-server -m $COS_HOME/models/model.gguf --port 8081"
