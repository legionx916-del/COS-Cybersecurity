"""Join state for the four sandboxes.

The record says which sandboxes are joined into the shared fabric and which are separate.
It is not writable by a sandbox, a model or a router: :meth:`JoinStateStore.apply` refuses
anything that is not an allowed decision carrying a signature the safety kernel can verify.
"""

from __future__ import annotations

import threading
from dataclasses import dataclass
from typing import TYPE_CHECKING, Callable

if TYPE_CHECKING:  # avoids a circular import: the kernel imports this module
    from .kernel import KernelDecision

SANDBOXES: tuple[str, ...] = ("trinity", "inference", "cos_qvm", "memory")

LABELS: dict[str, str] = {
    "trinity": "Trinity",
    "inference": "Inference",
    "cos_qvm": "COS-QVM",
    "memory": "Memory",
}


class JoinRejected(Exception):
    """Typed refusal when something other than a valid kernel decision tries to move state."""

    def __init__(self, code: str, message: str) -> None:
        super().__init__(f"{code}: {message}")
        self.code = code
        self.message = message


@dataclass(frozen=True)
class JoinState:
    """Immutable snapshot of the join record."""

    joined: tuple[str, ...]
    separate: tuple[str, ...]
    epoch: int
    revision: int
    decision_id: str
    decided_by: str
    decided_at: float

    @property
    def fused(self) -> bool:
        return len(self.joined) == len(SANDBOXES)

    @property
    def split(self) -> bool:
        return len(self.joined) == 0

    def phase(self) -> str:
        if self.fused:
            return "fused"
        if self.split:
            return "split"
        return "partial"

    def links(self) -> frozenset[frozenset[str]]:
        joined = list(self.joined)
        return frozenset(
            frozenset((joined[i], joined[j]))
            for i in range(len(joined))
            for j in range(i + 1, len(joined))
        )

    def linked(self, a: str, b: str) -> bool:
        return frozenset((a, b)) in self.links()

    def as_dict(self) -> dict[str, object]:
        return {
            "joined": list(self.joined),
            "separate": list(self.separate),
            "epoch": self.epoch,
            "revision": self.revision,
            "decision_id": self.decision_id,
            "decided_by": self.decided_by,
            "decided_at": self.decided_at,
            "phase": self.phase(),
            "fused": self.fused,
            "split": self.split,
            "links": [sorted(link) for link in sorted(self.links(), key=lambda pair: sorted(pair))],
        }


class JoinStateStore:
    """Holds the current join record behind a lock and a kernel signature check."""

    def __init__(self) -> None:
        self._lock = threading.RLock()
        self._verifier: Callable[["KernelDecision"], bool] | None = None
        self._state = JoinState(
            joined=(),
            separate=SANDBOXES,
            epoch=0,
            revision=0,
            decision_id="genesis",
            decided_by="safety-kernel",
            decided_at=0.0,
        )

    def bind_verifier(self, verifier: Callable[["KernelDecision"], bool]) -> None:
        """Called once by the safety kernel. Until then the record cannot move."""
        self._verifier = verifier

    def current(self) -> JoinState:
        with self._lock:
            return self._state

    def apply(self, decision: "KernelDecision") -> JoinState:
        """Applies a kernel decision, or raises JoinRejected with a typed code."""
        verifier = self._verifier
        if verifier is None:
            raise JoinRejected("KERNEL_UNBOUND", "the join record has no kernel verifier bound")
        if not decision.allow:
            raise JoinRejected(decision.code, decision.reason)
        if decision.sandbox not in SANDBOXES:
            raise JoinRejected("UNKNOWN_SANDBOX", f"{decision.sandbox} is not one of {', '.join(SANDBOXES)}")
        if not verifier(decision):
            raise JoinRejected("DECISION_SIGNATURE_INVALID", "the decision signature does not verify against the kernel key")

        with self._lock:
            if decision.epoch < self._state.epoch:
                raise JoinRejected(
                    "DECISION_STALE",
                    f"decision epoch {decision.epoch} is older than record epoch {self._state.epoch}",
                )

            joined = set(self._state.joined)
            if decision.action == "join_sandbox":
                joined.add(decision.sandbox)
            elif decision.action == "split_sandbox":
                joined.discard(decision.sandbox)
            else:
                raise JoinRejected("DECISION_UNKNOWN_ACTION", f"{decision.action} is not a join or split")

            self._state = JoinState(
                joined=tuple(name for name in SANDBOXES if name in joined),
                separate=tuple(name for name in SANDBOXES if name not in joined),
                epoch=max(decision.epoch, self._state.epoch),
                revision=self._state.revision + 1,
                decision_id=decision.decision_id,
                decided_by=decision.actor,
                decided_at=decision.decided_at,
            )
            return self._state
