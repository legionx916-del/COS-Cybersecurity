"""The sandbox router: the only path a message takes between two sandboxes.

A crossing is permitted only while the two sandboxes are joined in the kernel's record. The
router publishes the typed event after the target has actually handled the message, so a
pulse on the tesseract means a completed crossing rather than an attempt.
"""

from __future__ import annotations

import logging
from typing import Any

from .event_bus import EventBus, LegionEvent
from .join_state import SANDBOXES, JoinStateStore
from .sandboxes.base import Sandbox, SandboxMessage

log = logging.getLogger("legion.router")


class RouteRejected(Exception):
    """Typed refusal for a crossing that cannot be made."""

    def __init__(self, code: str, message: str, status: int = 409) -> None:
        super().__init__(f"{code}: {message}")
        self.code = code
        self.message = message
        self.status = status

    def as_dict(self) -> dict[str, Any]:
        return {"code": self.code, "message": self.message}


class SandboxRouter:
    def __init__(self, bus: EventBus, join_state: JoinStateStore, sandboxes: dict[str, Sandbox]) -> None:
        self._bus = bus
        self._join_state = join_state
        self._sandboxes = sandboxes

    def describe(self) -> list[dict[str, str]]:
        return [sandbox.describe() for sandbox in self._sandboxes.values()]

    def linked(self, source: str, target: str) -> bool:
        return self._join_state.current().linked(source, target)

    def dispatch(
        self,
        *,
        source: str,
        target: str,
        kind: str,
        payload: dict[str, Any],
        actor: str = "operator",
        channel: str = "human",
    ) -> dict[str, Any]:
        if source not in self._sandboxes:
            raise RouteRejected("UNKNOWN_SANDBOX", f"{source} is not one of {', '.join(SANDBOXES)}", 404)
        if target not in self._sandboxes:
            raise RouteRejected("UNKNOWN_SANDBOX", f"{target} is not one of {', '.join(SANDBOXES)}", 404)
        if source == target:
            raise RouteRejected("SELF_ROUTE", f"{source} cannot send a crossing to itself", 400)
        if not kind:
            raise RouteRejected("EVENT_NO_KIND", "a crossing needs an event type", 400)
        if not self.linked(source, target):
            state = self._join_state.current()
            raise RouteRejected(
                "SANDBOXES_SEPARATE",
                f"{source} and {target} are separate at revision {state.revision}; only the safety kernel can join them",
                409,
            )

        # The message crosses the boundary first, so the event carries the id the target sees.
        event: LegionEvent = self._bus.publish(source=source, target=target, kind=kind, payload=payload, linked=True)

        message = SandboxMessage(event_id=event.event_id, kind=kind, source=source, payload=payload)
        try:
            result = self._sandboxes[target].handle(message)
        except Exception as exc:
            log.exception("sandbox %s failed to handle crossing %s", target, event.event_id)
            raise RouteRejected("SANDBOX_FAILED", f"{target} failed to handle {event.event_id}: {exc}", 502) from exc

        log.info(
            "crossing %s %s -> %s kind=%s epoch=%d by %s",
            event.event_id,
            source,
            target,
            kind,
            event.epoch,
            actor,
        )

        return {
            "event": event.as_dict(),
            "source": source,
            "target": target,
            "result": result,
            "actor": actor,
            "channel": channel,
        }
