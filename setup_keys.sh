#!/usr/bin/env bash
# Interactive provider key setup. Keys go straight into the encrypted keyvault.
set -euo pipefail

COS_HOME="${COS_HOME:-$HOME/COS-Cybersecurity}"
[ -d "$COS_HOME" ] || COS_HOME="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$COS_HOME"

echo "=== COS-Cybersecurity / ISI Key Setup ==="
echo "You only need ONE provider to run. Add more anytime by re-running this script."
echo ""
echo "OpenAI  — get a key at: https://platform.openai.com/api-keys"
read -r -p "Paste OpenAI key (or press Enter to skip): " OPENAI_KEY
echo ""
echo "Anthropic — get a key at: https://console.anthropic.com/settings/keys"
read -r -p "Paste Anthropic key (or press Enter to skip): " ANTHROPIC_KEY
echo ""
echo "Gemini — get a key at: https://ai.google.dev/gemini-api/docs/api-key"
read -r -p "Paste Gemini key (or press Enter to skip): " GEMINI_KEY

COS_HOME="$COS_HOME" OPENAI_KEY="$OPENAI_KEY" ANTHROPIC_KEY="$ANTHROPIC_KEY" GEMINI_KEY="$GEMINI_KEY" \
python3 - <<'PYEOF'
import os
import sys

home = os.environ["COS_HOME"]
sys.path.insert(0, os.path.join(home, "app"))
from keyvault import save_key  # noqa: E402

keys = {
    "openai": os.environ.get("OPENAI_KEY", ""),
    "anthropic": os.environ.get("ANTHROPIC_KEY", ""),
    "gemini": os.environ.get("GEMINI_KEY", ""),
}
for k, v in keys.items():
    if v.strip():
        save_key(k, v.strip())
        print(f"Saved {k} key.")
PYEOF

echo "Done. Run the server with: cd $COS_HOME/app && python3 server.py"
