"""Legion sandbox runtime.

A real event fabric for the four sandboxes behind the ISI tesseract: Trinity,
Inference, COS-QVM and Memory. Every message that crosses between two sandboxes is
published as a typed event carrying its source, target, epoch, timestamp and a hash of
the payload, never the payload itself. Join state is owned by the safety kernel: the
sandboxes can propose, only the kernel decides.
"""

from .event_bus import EpochWindow, EventBus, EventRejected, LegionEvent, payload_digest
from .join_state import LABELS, SANDBOXES, JoinRejected, JoinState, JoinStateStore
from .kernel import CONSTITUTION, DecisionRejected, KernelDecision, SafetyKernel

__all__ = [
    "CONSTITUTION",
    "DecisionRejected",
    "EpochWindow",
    "EventBus",
    "EventRejected",
    "JoinRejected",
    "JoinState",
    "JoinStateStore",
    "KernelDecision",
    "LABELS",
    "LegionEvent",
    "SANDBOXES",
    "SafetyKernel",
    "payload_digest",
]

__version__ = "1.0.0"
