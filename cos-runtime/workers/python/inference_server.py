#!/usr/bin/env python3
"""COS Python companion worker.

Optional Python side of the cognition runtime: local inference proxying,
deterministic embeddings and ML-heavy preprocessing.

The Node runtime never calls this directly with raw repository or customer
text; the model sandbox posts curated, redacted slices only.

Run:
    COS_WORKER_PORT=4020 python3 inference_server.py
"""

import hashlib
import json
import os
from functools import lru_cache

import requests
from flask import Flask, jsonify, request

app = Flask(__name__)

WORKER_PORT = int(os.environ.get("COS_WORKER_PORT", "4020"))
LOCAL_MODEL_URL = os.environ.get(
    "COS_LOCAL_MODEL_URL", "http://localhost:8081/completion"
)
EMBED_DIMENSIONS = int(os.environ.get("COS_EMBED_DIMENSIONS", "64"))
MAX_PROMPT_CHARS = int(os.environ.get("COS_MAX_PROMPT_CHARS", "16000"))


@lru_cache(maxsize=512)
def embed(text: str) -> list:
    """Deterministic hashed embedding — no model, no network, reproducible."""
    vector = [0.0] * EMBED_DIMENSIONS
    for token in text.lower().split():
        digest = hashlib.sha256(token.encode("utf-8")).digest()
        for index in range(EMBED_DIMENSIONS):
            vector[index] += (digest[index % len(digest)] / 255.0) - 0.5
    norm = sum(value * value for value in vector) ** 0.5 or 1.0
    return [round(value / norm, 6) for value in vector]


@app.get("/health")
def health():
    return jsonify({"status": "ONLINE", "service": "cos-python-worker"})


@app.post("/completion")
def completion():
    data = request.get_json(silent=True) or {}
    prompt = str(data.get("prompt", ""))[:MAX_PROMPT_CHARS]

    if not prompt:
        return jsonify({"error": "prompt is required"}), 400

    try:
        upstream = requests.post(
            LOCAL_MODEL_URL,
            json={
                "prompt": prompt,
                "n_predict": int(data.get("n_predict", 300)),
            },
            timeout=float(data.get("timeout", 30)),
        )
    except requests.exceptions.RequestException as exc:
        return (
            jsonify(
                {
                    "content": None,
                    "available": False,
                    "reason": f"local model unreachable: {exc}",
                }
            ),
            503,
        )

    if not upstream.ok:
        return (
            jsonify(
                {
                    "content": None,
                    "available": False,
                    "reason": f"local model returned {upstream.status_code}",
                }
            ),
            502,
        )

    payload = upstream.json()
    return jsonify(
        {
            "content": payload.get("content") or payload.get("response"),
            "available": True,
            "engine": "python-worker",
        }
    )


@app.post("/embed")
def embed_endpoint():
    data = request.get_json(silent=True) or {}
    text = str(data.get("text", ""))[:MAX_PROMPT_CHARS]
    if not text:
        return jsonify({"error": "text is required"}), 400
    return jsonify({"dimensions": EMBED_DIMENSIONS, "vector": embed(text)})


@app.post("/redact")
def redact_endpoint():
    """Local, offline redaction pass before cloud exposure."""
    data = request.get_json(silent=True) or {}
    text = str(data.get("text", ""))[:MAX_PROMPT_CHARS]
    lowered = text
    for marker in ("sk-", "ghp_", "AKIA", "BEGIN PRIVATE KEY"):
        if marker in lowered:
            lowered = lowered.replace(marker, "[REDACTED]")
    return jsonify({"text": lowered, "changed": lowered != text})


if __name__ == "__main__":
    print(json.dumps({"service": "cos-python-worker", "port": WORKER_PORT}))
    app.run(host="0.0.0.0", port=WORKER_PORT)
