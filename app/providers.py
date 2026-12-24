"""LLM provider adapters. Keys come only from the encrypted keyvault."""

import concurrent.futures
import os

import requests

from firewall import log_trace
from keyvault import load_keys

OPENAI_MODEL = os.environ.get("COS_OPENAI_MODEL", "gpt-4o-mini")
ANTHROPIC_MODEL = os.environ.get("COS_ANTHROPIC_MODEL", "claude-sonnet-5")
GEMINI_MODEL = os.environ.get("COS_GEMINI_MODEL", "gemini-2.0-flash")
LOCAL_ENDPOINT = os.environ.get("COS_LOCAL_ENDPOINT", "http://localhost:8081/completion")


def call_openai(prompt):
    keys = load_keys()
    if "openai" not in keys:
        return None
    r = requests.post(
        "https://api.openai.com/v1/chat/completions",
        headers={"Authorization": f"Bearer {keys['openai']}"},
        json={"model": OPENAI_MODEL, "messages": [{"role": "user", "content": prompt}]},
        timeout=20,
    )
    return r.json()["choices"][0]["message"]["content"] if r.ok else f"[openai error {r.status_code}]"


def call_anthropic(prompt):
    keys = load_keys()
    if "anthropic" not in keys:
        return None
    r = requests.post(
        "https://api.anthropic.com/v1/messages",
        headers={
            "x-api-key": keys["anthropic"],
            "anthropic-version": "2023-06-01",
            "content-type": "application/json",
        },
        json={"model": ANTHROPIC_MODEL, "max_tokens": 500, "messages": [{"role": "user", "content": prompt}]},
        timeout=20,
    )
    return r.json()["content"][0]["text"] if r.ok else f"[anthropic error {r.status_code}]"


def call_gemini(prompt):
    keys = load_keys()
    if "gemini" not in keys:
        return None
    url = (
        "https://generativelanguage.googleapis.com/v1beta/models/"
        f"{GEMINI_MODEL}:generateContent?key={keys['gemini']}"
    )
    r = requests.post(url, json={"contents": [{"parts": [{"text": prompt}]}]}, timeout=20)
    return r.json()["candidates"][0]["content"]["parts"][0]["text"] if r.ok else f"[gemini error {r.status_code}]"


def call_local(prompt):
    try:
        r = requests.post(LOCAL_ENDPOINT, json={"prompt": prompt, "n_predict": 300}, timeout=30)
        return r.json().get("content") if r.ok else None
    except requests.exceptions.ConnectionError:
        return None


def local_fallback(prompt):
    result = call_local(prompt)
    return result if result else (
        "[No providers available — configure a cloud key or start the local model. "
        "Run: ./setup_keys.sh]"
    )


def _is_error_marker(text):
    """Adapters return '[provider error NNN]' strings; those are not drafts."""
    if not isinstance(text, str):
        return True
    head = text.strip().lower()
    return head.startswith("[") and ("error" in head or "failed" in head)


def call_all_parallel(prompt):
    """Draft with every configured provider. Failures are traced, never drafted."""
    calls = {"openai": call_openai, "anthropic": call_anthropic, "gemini": call_gemini, "local": call_local}
    results = {}
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as ex:
        futures = {ex.submit(fn, prompt): name for name, fn in calls.items()}
        for fut in concurrent.futures.as_completed(futures, timeout=25):
            name = futures[fut]
            try:
                r = fut.result()
            except Exception as e:
                log_trace({"stage": "provider_failure", "provider": name, "error": str(e)[:200]})
                continue
            if r and not _is_error_marker(r):
                results[name] = r
            elif r:
                log_trace({"stage": "provider_failure", "provider": name, "error": str(r)[:200]})
    return results
