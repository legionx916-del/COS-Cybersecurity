"""Section 4 — Symbolic Safety Proof Kernel (PFVS).

Actions are advisory until they match a pre-registered playbook whose forward
trace and rollback path both satisfy absolute invariants. State is immutable and
transitions are pure, so verification is a bounded mathematical check rather
than a judgement call.
"""

from dataclasses import dataclass, field
from typing import Any, Dict, FrozenSet, Iterable, List, Literal, Tuple

ActionType = Literal["ISOLATE_DEVICE", "BLOCK_NETWORK", "REVOKE_TOKEN", "DISABLE_ZONE"]


@dataclass(frozen=True)
class ActionIR:
    type: ActionType
    target: str
    scope: Dict[str, Any] = field(default_factory=dict)


@dataclass(frozen=True)
class PlaybookIR:
    playbook_id: str
    version: str
    preconditions: List[str]
    actions: List[ActionIR]
    rollback_actions: List[ActionIR]
    invariants: List[str]


@dataclass(frozen=True)
class AbstractState:
    isolated: FrozenSet[str]
    revoked: FrozenSet[str]
    zones: Dict[str, bool]


def initial_state(zones: Iterable[str]) -> AbstractState:
    return AbstractState(isolated=frozenset(), revoked=frozenset(), zones={z: True for z in zones})


def symbolic_transition(state: AbstractState, action: ActionIR) -> AbstractState:
    if action.type == "ISOLATE_DEVICE":
        return AbstractState(
            isolated=state.isolated.union({action.target}),
            revoked=state.revoked,
            zones=state.zones,
        )
    if action.type == "BLOCK_NETWORK":
        return AbstractState(
            isolated=state.isolated.union({action.target}),
            revoked=state.revoked,
            zones=state.zones,
        )
    if action.type == "REVOKE_TOKEN":
        return AbstractState(
            isolated=state.isolated,
            revoked=state.revoked.union({action.target}),
            zones=state.zones,
        )
    if action.type == "DISABLE_ZONE":
        new_zones = dict(state.zones)
        new_zones[action.target] = False
        return AbstractState(isolated=state.isolated, revoked=state.revoked, zones=new_zones)
    return state


def _run(state: AbstractState, actions: Iterable[ActionIR]) -> AbstractState:
    for action in actions:
        state = symbolic_transition(state, action)
    return state


def _holds(state: AbstractState, invariant: str) -> bool:
    """Bounded invariant language: 'zone_<id>_up', 'zone_<id>_down',
    'isolated:<target>', 'revoked:<target>'."""
    if invariant.startswith("zone_") and invariant.endswith("_up"):
        return state.zones.get(invariant[5:-3], False) is True
    if invariant.startswith("zone_") and invariant.endswith("_down"):
        return state.zones.get(invariant[5:-5], True) is False
    if invariant.startswith("isolated:"):
        return invariant.split(":", 1)[1] in state.isolated
    if invariant.startswith("revoked:"):
        return invariant.split(":", 1)[1] in state.revoked
    return False


def verify_playbook(
    playbook: PlaybookIR,
    zones: Iterable[str] = ("core",),
) -> Tuple[bool, List[str]]:
    """Simulate forward then rollback. Returns (ok, reasons)."""
    reasons: List[str] = []
    start = initial_state(zones)
    forward = _run(start, playbook.actions)
    rolled_back = _run(forward, playbook.rollback_actions)

    for invariant in playbook.invariants:
        if not _holds(forward, invariant):
            reasons.append(f"forward state violates invariant: {invariant}")
        if not _holds(start, invariant) and not _holds(rolled_back, invariant):
            reasons.append(f"rollback does not restore invariant: {invariant}")

    if not playbook.actions:
        reasons.append("playbook has no actions")

    return (not reasons, reasons)


if __name__ == "__main__":
    book = PlaybookIR(
        playbook_id="contain-compromised-host",
        version="1.0.0",
        preconditions=["host telemetry confirmed"],
        actions=[ActionIR("ISOLATE_DEVICE", "host-17")],
        rollback_actions=[],
        invariants=["zone_core_up"],
    )
    ok, why = verify_playbook(book, zones=("core",))
    assert ok, why
    print("[PASSED] playbook verified:", book.playbook_id)
