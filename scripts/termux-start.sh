#!/data/data/com.termux/files/usr/bin/bash
#
# ISI in Termux — no API keys, no cloud.
#
#   ./scripts/termux-start.sh          production build (lower RAM at runtime)
#   ./scripts/termux-start.sh --dev    dev server with hot reload
#
# Optional environment:
#   ISI_LOCAL_URL    force one engine, e.g. http://127.0.0.1:11434
#   ISI_LOCAL_MODEL  force one model, e.g. qwen2.5:3b
#   PORT             default 3000
#
set -u

cd "$(dirname "$0")/.." || exit 1

PORT="${PORT:-3000}"
MODE="start"
if [ "${1:-}" = "--dev" ]; then
  MODE="dev"
fi

say() { printf '\033[0;32m[isi]\033[0m %s\n' "$1"; }
warn() { printf '\033[0;33m[isi]\033[0m %s\n' "$1"; }

if ! command -v node >/dev/null 2>&1; then
  warn "node not found. Installing the Termux Node LTS package."
  pkg update -y >/dev/null 2>&1 || true
  pkg install -y nodejs-lts || {
    warn "Could not install nodejs-lts. Run: pkg install nodejs-lts, then re-run this script."
    exit 1
  }
fi

say "node $(node --version)"

if [ ! -d node_modules ]; then
  say "Installing dependencies (first run, this takes a while on a phone)."
  npm install --legacy-peer-deps || exit 1
fi

# Point ISI at a local engine when one is already listening. No key is used anywhere.
if [ -z "${ISI_LOCAL_URL:-}" ]; then
  for candidate in http://127.0.0.1:11434 http://127.0.0.1:1234 http://127.0.0.1:8080 http://127.0.0.1:8000; do
    if command -v curl >/dev/null 2>&1 && curl -s -m 1 "${candidate}/v1/models" >/dev/null 2>&1; then
      export ISI_LOCAL_URL="$candidate"
      say "Local engine detected at ${candidate}"
      break
    fi
  done
fi

if [ -z "${ISI_LOCAL_URL:-}" ]; then
  warn "No local engine answered. ISI will use its deterministic brain and say so in the chat header."
  warn "Start one with: ollama serve   (or)   llama-server -m model.gguf -p 8080"
fi

if [ "$MODE" = "start" ] && [ ! -d .next ]; then
  say "Building once. This is the heavy step on Android; keep the screen awake."
  npm run build || exit 1
fi

# Report the LAN address so a laptop or another phone can open the same ISI.
LAN=""
if command -v ifconfig >/dev/null 2>&1; then
  LAN="$(ifconfig 2>/dev/null | awk '/inet /{print $2}' | grep -v '^127\.' | head -1)"
fi

say "ISI on http://127.0.0.1:${PORT}"
[ -n "$LAN" ] && say "Same network: http://${LAN}:${PORT}"
say "Launcher: http://127.0.0.1:${PORT}/launcher"

exec npx next "$MODE" -H 0.0.0.0 -p "$PORT"
