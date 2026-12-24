"""ISI: analytics pre-gate, constitutional firewall, parallel debate, synthesis."""

import os

import requests

from firewall import check_message, load_constitution, log_trace, sanitize_business
from providers import call_all_parallel, call_anthropic, call_openai, local_fallback

ANALYTICS_URL = os.environ.get("COS_ANALYTICS_URL", "http://localhost:8082/evaluate")


def analyze_with_go_gateway(text, ip="127.0.0.1", path="/chat", method="POST"):
    """
    Calls the Go analytics service (rate limiting + SQLi/XSS/path-traversal detection)
    before any message reaches an LLM. Fails open (with a warning trace) if the
    Go service isn't running, so chat still works during local dev.
    """
    try:
        r = requests.post(
            ANALYTICS_URL,
            json={"ip": ip, "path": path, "method": method, "payload": text},
            timeout=3,
        )
        if r.ok:
            return r.json()
        log_trace({"stage": "analytics_gateway_error", "status_code": r.status_code})
        return None
    except requests.exceptions.RequestException as e:
        log_trace({"stage": "analytics_gateway_unreachable", "error": str(e)})
        return None


def debate_and_synthesize(user_message, business="default", request_ip="127.0.0.1"):
    safe_business = sanitize_business(business)
    c = load_constitution(safe_business)

    analytics_result = analyze_with_go_gateway(user_message, ip=request_ip)
    if analytics_result:
        tier = analytics_result.get("tier")
        if tier == "block":
            log_trace({"stage": "analytics_block", "business": safe_business, "score": analytics_result.get("score")})
            return f"This message was blocked by security analysis for {c['business_name']}."
        if tier == "throttle":
            log_trace({"stage": "analytics_throttle", "business": safe_business, "score": analytics_result.get("score")})
            return "You're sending messages too quickly. Please wait a moment and try again."

    gate = check_message(user_message, safe_business)
    if gate["violations"]:
        return f"I can't help with that for {c['business_name']}. Reason: policy restriction ({', '.join(gate['violations'])})."

    prompt = (
        f"You are a support assistant for {c['business_name']} ({c['industry']}). "
        f"Tone: {c['tone']}. Customer says: {user_message}"
    )
    round1 = call_all_parallel(prompt)
    if not round1:
        return local_fallback(prompt)

    synth_prompt = "Synthesize the best single answer from these drafts, keeping the required tone:\n" + \
        "\n---\n".join(f"{k}: {v}" for k, v in round1.items())
    final = call_anthropic(synth_prompt) or call_openai(synth_prompt) or list(round1.values())[0]

    out_gate = check_message(final, safe_business)
    log_trace({
        "stage": "isi_complete",
        "business": safe_business,
        "drafts": list(round1.keys()),
        "quorum_flagged": gate["needs_quorum"] or out_gate["needs_quorum"],
        "analytics_tier": analytics_result.get("tier") if analytics_result else "unavailable",
    })
    if gate["needs_quorum"] or out_gate["needs_quorum"]:
        final += "\n\n[This request requires quorum approval before final action — flagged in trace ledger.]"
    return final
