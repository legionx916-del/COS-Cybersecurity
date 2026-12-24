"""Epoch-ordered event bus for the Legion sandbox fabric.

Every message that crosses between sandboxes is published here as a :class:`LegionEvent`
carrying the source sandbox, the target sandbox, the event type, the epoch, the timestamp
and a SHA-256 of the canonical payload. The payload itself is never placed on the bus, so
a subscriber can prove what happened without holding the data that caused it.

Epochs are assigned by the bus under a lock, so they are strictly increasing within a
process. Subscribers enforce the ordering rule with :class:`EpochWindow`: an event whose
epoch is not greater than the last one that subscriber saw is dropped and logged, never
silently reordered.
"""

from __future__ import annotations

import hashlib
import json
import logging
import threading
import time
import uuid
from collections import deque
from dataclasses import dataclass
from typing import Any, Callable

log = logging.getLogger("legion.event_bus")

HISTORY_LIMIT = 512


class EventRejected(Exception):
    """Typed refusal for a bus operation."""

    def __init__(self, code: str, message: str, epoch: int = -1) -> None:
        super().__init__(f"{code}: {message}")
        self.code = code
        self.message = message
        self.epoch = epoch


def payload_digest(payload: Any) -> str:
    """Returns the SHA-256 of a canonical JSON encoding of the payload."""
    canonical = json.dumps(payload, sort_keys=True, separators=(",", ":"), ensure_ascii=False, default=str)
    return hashlib.sha256(canonical.encode("utf-8")).hexdigest()


@dataclass(frozen=True)
class LegionEvent:
    """One typed message crossing the shared bus between two sandboxes."""

    event_id: str
    epoch: int
    source: str
    target: str
    kind: str
    timestamp: float
    payload_sha256: str
    linked: bool

    def as_dict(self) -> dict[str, Any]:
        return {
            "event_id": self.event_id,
            "epoch": self.epoch,
            "source": self.source,
            "target": self.target,
            "kind": self.kind,
            "timestamp": self.timestamp,
            "payload_sha256": self.payload_sha256,
            "linked": self.linked,
        }

    @classmethod
    def from_dict(cls, raw: dict[str, Any]) -> "LegionEvent":
        try:
            return cls(
                event_id=str(raw["event_id"]),
                epoch=int(raw["epoch"]),
                source=str(raw["source"]),
                target=str(raw["target"]),
                kind=str(raw["kind"]),
                timestamp=float(raw["timestamp"]),
                payload_sha256=str(raw["payload_sha256"]),
                linked=bool(raw.get("linked", True)),
            )
        except (KeyError, TypeError, ValueError) as exc:
            raise EventRejected("EVENT_MALFORMED", f"event is missing required fields: {exc}") from exc


class EpochWindow:
    """Ordering guard for a single subscriber.

    The first event a subscriber receives is accepted. After that only a strictly greater
    epoch is delivered; anything older is dropped and logged with the subscriber label, the
    epoch that arrived and the epoch that was already seen.
    """

    def __init__(self, label: str) -> None:
        self.label = label
        self.last_epoch = -1
        self.dropped = 0
        self._lock = threading.Lock()

    def seed(self, epoch: int) -> None:
        with self._lock:
            self.last_epoch = epoch

    def accept(self, event: LegionEvent) -> bool:
        with self._lock:
            if event.epoch <= self.last_epoch:
                self.dropped += 1
                log.warning(
                    "dropped out-of-order event %s epoch=%d after epoch=%d for %s",
                    event.event_id,
                    event.epoch,
                    self.last_epoch,
                    self.label,
                )
                return False
            self.last_epoch = event.epoch
            return True


class EventBus:
    """Thread-safe publish/subscribe bus that stamps every event with a new epoch."""

    def __init__(self, history_limit: int = HISTORY_LIMIT) -> None:
        self._lock = threading.RLock()
        self._epoch = 0
        self._history: deque[LegionEvent] = deque(maxlen=history_limit)
        self._listeners: list[Callable[[LegionEvent], None]] = []
        self.published = 0
        self.rejected = 0

    @property
    def epoch(self) -> int:
        with self._lock:
            return self._epoch

    def subscribe(self, listener: Callable[[LegionEvent], None]) -> Callable[[], None]:
        """Registers a listener and returns a function that removes it again."""
        with self._lock:
            self._listeners.append(listener)

        def unsubscribe() -> None:
            with self._lock:
                if listener in self._listeners:
                    self._listeners.remove(listener)

        return unsubscribe

    def publish(self, *, source: str, target: str, kind: str, payload: Any, linked: bool = True) -> LegionEvent:
        """Publishes one crossing event and returns it.

        The event is appended to the history and handed to every listener after the lock is
        released, so a slow subscriber cannot hold the epoch counter.
        """
        if not source:
            raise EventRejected("EVENT_NO_SOURCE", "an event needs a source sandbox")
        if not target:
            raise EventRejected("EVENT_NO_TARGET", "an event needs a target sandbox")
        if source == target:
            raise EventRejected("EVENT_SELF_ROUTE", f"{source} cannot publish a crossing to itself")
        if not kind:
            raise EventRejected("EVENT_NO_KIND", "an event needs a type")

        digest = payload_digest(payload)

        with self._lock:
            self._epoch += 1
            event = LegionEvent(
                event_id=f"evt_{self._epoch:08d}_{uuid.uuid4().hex[:8]}",
                epoch=self._epoch,
                source=source,
                target=target,
                kind=kind,
                timestamp=time.time(),
                payload_sha256=digest,
                linked=linked,
            )
            self._history.append(event)
            self.published += 1
            listeners = tuple(self._listeners)

        for listener in listeners:
            try:
                listener(event)
            except Exception:  # a broken listener must not lose the event for the others
                log.exception("listener failed while delivering %s", event.event_id)
                self.rejected += 1

        return event

    def recent(self, limit: int = 40) -> list[LegionEvent]:
        with self._lock:
            items = list(self._history)
        return items[-limit:]

    def snapshot(self, limit: int = 40) -> dict[str, Any]:
        with self._lock:
            epoch = self._epoch
            published = self.published
            rejected = self.rejected
            items = list(self._history)[-limit:]
        return {
            "epoch": epoch,
            "published": published,
            "rejected": rejected,
            "events": [event.as_dict() for event in items],
        }
