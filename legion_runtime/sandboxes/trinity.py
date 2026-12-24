"""Trinity sandbox: intent analysis and route selection.

The classification mirrors ``src/trinity/trinity.go`` so the Go orchestrator and this
sandbox cannot disagree about what a request is, and it flags high-impact intent that must
hold for three-key authorization before any tool runs.
"""

from __future__ import annotations

from .base import Sandbox, SandboxMessage

OPTIMIZATION_HINTS = ("deploy", "config")
KEY_HOLD_HINTS = ("deploy", "rotate", "purge", "destroy", "escalate", "disable", "isolate", "revoke")


class TrinitySandbox(Sandbox):
    name = "trinity"
    label = "Trinity"
    role = "Intent analysis, agent routing and three-key hold detection"

    def handle(self, message: SandboxMessage) -> dict[str, object]:
        text = str(message.payload.get("text", ""))
        lowered = text.lower()

        intent = "SYSTEM_OPTIMIZATION_TASK" if any(hint in lowered for hint in OPTIMIZATION_HINTS) else "STANDARD_TEXT_STREAM"
        requires_keys = any(hint in lowered for hint in KEY_HOLD_HINTS)

        if requires_keys:
            route = "three_key_hold"
        elif intent == "SYSTEM_OPTIMIZATION_TASK":
            route = "crew"
        else:
            route = "swarm"

        return {
            "intent": intent,
            "route": route,
            "requires_keys": requires_keys,
            "characters": len(text),
            "words": len(text.split()),
            "message_kind": message.kind,
            "from": message.source,
        }
