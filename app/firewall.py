"""Semantic firewall: constitutional gate + append-only trace ledger.

Every message is checked against a business constitution before and after model
drafting. Business identifiers are sanitised and profile paths are confined to
the profiles directory, so the profile name can never escape the vault.
"""

import datetime
import json
import os
import re

from keyvault import _resolve_home

LEDGER = os.path.join(_resolve_home(), "ledger", "trace.log")
PROFILES_DIR = os.path.join(_resolve_home(), "business_profiles")

_VALID_BUSINESS_ID = re.compile(r"^[A-Za-z0-9_-]{1,64}$")


def sanitize_business(business):
    if not business or not isinstance(business, str):
        return "default"
    if not _VALID_BUSINESS_ID.match(business):
        log_trace({"stage": "firewall_reject", "reason": "invalid_business_id", "raw_value": business[:120]})
        return "default"
    return business


def list_business_profiles():
    """Profile names available on disk, sorted, always including 'default'."""
    try:
        names = sorted(
            os.path.splitext(f)[0]
            for f in os.listdir(PROFILES_DIR)
            if f.endswith(".json")
        )
    except OSError:
        names = []
    return names or ["default"]


def load_constitution(business="default"):
    safe_business = sanitize_business(business)
    path = os.path.join(PROFILES_DIR, f"{safe_business}.json")
    real_profiles_dir = os.path.realpath(PROFILES_DIR)
    real_path = os.path.realpath(path)
    if not real_path.startswith(real_profiles_dir + os.sep) and real_path != real_profiles_dir:
        log_trace({"stage": "firewall_reject", "reason": "path_escape_blocked", "attempted": path})
        path = os.path.join(PROFILES_DIR, "default.json")
    if not os.path.exists(path):
        path = os.path.join(PROFILES_DIR, "default.json")
    with open(path) as f:
        return json.load(f)


def log_trace(event):
    os.makedirs(os.path.dirname(LEDGER), exist_ok=True)
    with open(LEDGER, "a") as f:
        f.write(json.dumps({"ts": datetime.datetime.now(datetime.timezone.utc).isoformat(), **event}) + "\n")


def check_message(text, business="default"):
    safe_business = sanitize_business(business)
    c = load_constitution(safe_business)
    violations = []
    lowered = text.lower()
    for forbidden in c["forbidden_actions"]:
        key_terms = [w for w in forbidden.lower().split() if len(w) > 4]
        if any(t in lowered for t in key_terms):
            violations.append(forbidden)
    needs_quorum = any(q.lower() in lowered for q in c.get("quorum_required_for", []))
    result = {"business": safe_business, "violations": violations, "needs_quorum": needs_quorum, "text_preview": text[:80]}
    log_trace({"stage": "firewall_check", **result})
    return result
