"""The safety kernel.

Sandboxes and models may propose a join or a split. Only this kernel decides one. Every
decision is evaluated against the constitution before it is applied, is bound to the bus
epoch it was made in, and is signed with HMAC-SHA256 over its canonical bytes so it can be
verified afterwards. The signing key is generated on first run inside the state directory
and never leaves it.

The laws mirror ``lib/cos/constitution.ts`` so the two authorities cannot drift apart in
wording: law 2 is scope, law 4 is attribution and audit, law 5 is human approval for a
critical action. A request from a model, an agent or a sandbox channel is refused unless a
human approval is on record, and no decision can amend the constitution at runtime.
"""

from __future__ import annotations

import hashlib
import hmac
import json
import logging
import os
import secrets
import threading
import time
import uuid
from dataclasses import dataclass, replace
from typing import Any

from .join_state import JoinRejected, JoinState, JoinStateStore, SANDBOXES

log = logging.getLogger("legion.kernel")

CONSTITUTION: dict[str, Any] = {
    "version": "1.0.0",
    "laws": {
        1: "Protect human life and safety.",
        2: "Never gain authority beyond assigned scope.",
        3: "Never alter constitutional rules.",
        4: "Always preserve audit logs.",
        5: "Request human approval for critical actions.",
    },
    "critical_actions": ["join_sandbox", "split_sandbox"],
}

JOIN_ACTIONS = frozenset({"join_sandbox", "split_sandbox"})
NO_AUTHORITY_CHANNELS = frozenset({"model", "agent", "sandbox"})
KEY_FILENAME = "kernel.key"


class DecisionRejected(Exception):
    """Raised when a decision cannot be signed or committed."""

    def __init__(self, code: str, message: str) -> None:
        super().__init__(f"{code}: {message}")
        self.code = code
        self.message = message


@dataclass(frozen=True)
class KernelDecision:
    """A signed kernel ruling on one sandbox join or split."""

    decision_id: str
    action: str
    sandbox: str
    allow: bool
    code: str
    reason: str
    epoch: int
    decided_at: float
    actor: str
    channel: str
    rationale: str
    signature: str

    def canonical(self) -> bytes:
        body = {
            "decision_id": self.decision_id,
            "action": self.action,
            "sandbox": self.sandbox,
            "allow": self.allow,
            "code": self.code,
            "reason": self.reason,
            "epoch": self.epoch,
            "decided_at": self.decided_at,
            "actor": self.actor,
            "channel": self.channel,
            "rationale": self.rationale,
        }
        return json.dumps(body, sort_keys=True, separators=(",", ":")).encode("utf-8")

    def as_dict(self) -> dict[str, Any]:
        return {
            "decision_id": self.decision_id,
            "action": self.action,
            "sandbox": self.sandbox,
            "allow": self.allow,
            "code": self.code,
            "reason": self.reason,
            "epoch": self.epoch,
            "decided_at": self.decided_at,
            "actor": self.actor,
            "channel": self.channel,
            "rationale": self.rationale,
            "signature": self.signature,
        }


class SafetyKernel:
    """Owns the join record. Takes no instruction from a sandbox."""

    def __init__(self, state_dir: str, bus: Any) -> None:
        self._bus = bus
        self._lock = threading.RLock()
        self._decisions: list[KernelDecision] = []
        self.state_dir = state_dir
        os.makedirs(state_dir, mode=0o700, exist_ok=True)
        self._key = self._load_or_create_key(os.path.join(state_dir, KEY_FILENAME))
        self._store: JoinStateStore | None = None

    @property
    def key_fingerprint(self) -> str:
        """First 16 hex characters of the SHA-256 of the key. Never the key itself."""
        return hashlib.sha256(self._key).hexdigest()[:16]

    def _load_or_create_key(self, path: str) -> bytes:
        if os.path.exists(path):
            with open(path, "rb") as handle:
                key = handle.read()
            if len(key) != 32:
                raise DecisionRejected("KERNEL_KEY_CORRUPT", f"{path} does not hold a 32-byte key")
            return key
        key = secrets.token_bytes(32)
        descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, "wb") as handle:
            handle.write(key)
        log.info("generated a new kernel signing key at %s", path)
        return key

    def bind(self, store: JoinStateStore) -> None:
        """Binds the join record to this kernel and no other."""
        self._store = store
        store.bind_verifier(self.verify)

    def sign(self, decision: KernelDecision) -> str:
        return hmac.new(self._key, decision.canonical(), hashlib.sha256).hexdigest()

    def verify(self, decision: KernelDecision) -> bool:
        if not decision.signature:
            return False
        return hmac.compare_digest(decision.signature, self.sign(decision))

    def _evaluate(
        self,
        *,
        action: str,
        sandbox: str,
        actor: str,
        channel: str,
        rationale: str,
        human_approved: bool,
        state: JoinState,
    ) -> tuple[bool, str, str]:
        if action not in JOIN_ACTIONS:
            return False, "ACTION_UNAUTHORIZED", f"Law 2: {action} is outside the kernel's join/split scope."
        if sandbox not in SANDBOXES:
            return False, "UNKNOWN_SANDBOX", f"{sandbox} is not one of {', '.join(SANDBOXES)}."
        if not actor or not channel:
            return False, "IDENTITY_UNVERIFIED", "Law 4: an unattributed decision cannot be audited, so it is refused."
        if not rationale.strip():
            return False, "RATIONALE_REQUIRED", "Law 4: a join or split needs a recorded rationale for the audit trail."
        if channel in NO_AUTHORITY_CHANNELS and not human_approved:
            return (
                False,
                "HUMAN_APPROVAL_REQUIRED",
                f"Law 5: a {channel} channel may propose a {action} but cannot authorize one without human approval.",
            )
        if action == "join_sandbox" and sandbox in state.joined:
            return True, "NO_CHANGE", f"{sandbox} is already joined at revision {state.revision}."
        if action == "split_sandbox" and sandbox not in state.joined:
            return True, "NO_CHANGE", f"{sandbox} is already separate at revision {state.revision}."
        return True, "AUTHORIZED", f"Laws 2, 4 and 5 satisfied for {action} of {sandbox}."

    def decide(
        self,
        *,
        action: str,
        sandbox: str,
        actor: str,
        channel: str,
        rationale: str,
        human_approved: bool = False,
    ) -> KernelDecision:
        """Evaluates and signs one ruling. Returns the decision whether it allows or refuses."""
        store = self._store
        if store is None:
            raise DecisionRejected("KERNEL_UNBOUND", "the kernel has no join record bound")
        state = store.current()
        allow, code, reason = self._evaluate(
            action=action,
            sandbox=sandbox,
            actor=actor,
            channel=channel,
            rationale=rationale,
            human_approved=human_approved,
            state=state,
        )
        draft = KernelDecision(
            decision_id=f"kd_{uuid.uuid4().hex[:16]}",
            action=action,
            sandbox=sandbox,
            allow=allow,
            code=code,
            reason=reason,
            epoch=self._bus.epoch,
            decided_at=time.time(),
            actor=actor,
            channel=channel,
            rationale=rationale,
            signature="",
        )
        decision = replace(draft, signature=self.sign(draft))
        with self._lock:
            self._decisions.append(decision)
        log.info(
            "kernel %s %s for %s: %s (%s) at epoch %d",
            "allowed" if allow else "refused",
            action,
            sandbox,
            code,
            decision.decision_id,
            decision.epoch,
        )
        return decision

    def commit(self, decision: KernelDecision) -> JoinState:
        """Applies an allowed decision. Refuses anything the join record will not verify."""
        if not decision.allow:
            raise JoinRejected(decision.code, decision.reason)
        if not self.verify(decision):
            raise JoinRejected("DECISION_SIGNATURE_INVALID", "a decision that does not verify cannot move the record")
        store = self._store
        if store is None:
            raise DecisionRejected("KERNEL_UNBOUND", "the kernel has no join record bound")
        return store.apply(decision)

    def ledger(self, limit: int = 50) -> list[dict[str, Any]]:
        with self._lock:
            items = self._decisions[-limit:]
        return [decision.as_dict() for decision in items]
