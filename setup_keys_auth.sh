#!/usr/bin/env bash
# Generates the admin token required by POST /setkey. Never commit this file's output.
set -euo pipefail

COS_HOME="${COS_HOME:-$HOME/COS-Cybersecurity}"
[ -d "$COS_HOME" ] || COS_HOME="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

mkdir -p "$COS_HOME/keyvault"
TOKEN_PATH="$COS_HOME/keyvault/.admin_token"
if [ ! -f "$TOKEN_PATH" ]; then
    python3 -c "import secrets; print(secrets.token_hex(24))" > "$TOKEN_PATH"
    chmod 600 "$TOKEN_PATH"
fi
echo "Admin token (save this — required for /setkey):"
cat "$TOKEN_PATH"
