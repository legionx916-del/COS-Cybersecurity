"""Inference sandbox: feature extraction over the real local engine.

It computes features from the payload, probes the loopback Ollama API for a running local
engine, and only names a model when the probe actually found one. When no local engine is
running the result says so; it never reports a model it did not see.
"""

from __future__ import annotations

import hashlib
import json
import math
import time
import urllib.error
import urllib.request
from collections import Counter

from .base import Sandbox, SandboxMessage

LOCAL_ENDPOINT = "http://127.0.0.1:11434/api/tags"
PROBE_TIMEOUT_SECONDS = 0.35
PROBE_CACHE_SECONDS = 5.0


def shannon_entropy(text: str) -> float:
    """Entropy in bits per character over the real byte distribution of the text."""
    if not text:
        return 0.0
    counts = Counter(text)
    total = len(text)
    return round(-sum((count / total) * math.log2(count / total) for count in counts.values()), 4)


class InferenceSandbox(Sandbox):
    name = "inference"
    label = "Inference"
    role = "Local model probing and feature extraction for a crossing"

    def __init__(self, endpoint: str = LOCAL_ENDPOINT) -> None:
        self._endpoint = endpoint
        self._cached: dict[str, object] | None = None
        self._cached_at = 0.0

    def _probe_local_engine(self) -> dict[str, object]:
        now = time.monotonic()
        if self._cached is not None and now - self._cached_at < PROBE_CACHE_SECONDS:
            return self._cached

        result: dict[str, object] = {"available": False, "endpoint": self._endpoint, "models": [], "error": None}
        try:
            with urllib.request.urlopen(self._endpoint, timeout=PROBE_TIMEOUT_SECONDS) as response:
                body = json.loads(response.read().decode("utf-8"))
            models = [str(entry.get("name", "")) for entry in body.get("models", []) if entry.get("name")]
            result = {"available": bool(models), "endpoint": self._endpoint, "models": models, "error": None}
        except (urllib.error.URLError, TimeoutError, json.JSONDecodeError, OSError) as exc:
            result = {"available": False, "endpoint": self._endpoint, "models": [], "error": str(exc)}

        self._cached = result
        self._cached_at = now
        return result

    def handle(self, message: SandboxMessage) -> dict[str, object]:
        text = str(message.payload.get("text", ""))
        words = text.split()
        engine = self._probe_local_engine()

        selection = None
        models = engine.get("models") or []
        if engine.get("available") and isinstance(models, list) and models:
            digest = hashlib.sha256(text.encode("utf-8")).digest()
            selection = str(models[digest[0] % len(models)])

        return {
            "features": {
                "characters": len(text),
                "words": len(words),
                "unique_words": len({word.lower() for word in words}),
                "entropy_bits_per_character": shannon_entropy(text),
                "payload_keys": sorted(message.payload.keys()),
            },
            "local_engine": engine,
            "model": selection,
            "from": message.source,
        }
