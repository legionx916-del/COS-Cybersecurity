"""Section 3 — Semantic Firewall reasoning packet.

The language model never receives raw graph topology or unfiltered event logs.
A bounded snapshot is flattened into inert, hard-truncated text facts, so a
malicious string hidden in a process field cannot reach the model's execution
context as an instruction.
"""

from dataclasses import dataclass, field
from typing import Any, Dict, Iterable, List

MAX_FACT_CHARS = 240
MAX_FACTS = 64
_CONTROL_CHARS = ("\x00", "\x1b", "\r")


@dataclass(frozen=True)
class ReasoningPacket:
    case_id: str
    time_window: str
    summary_facts: List[str]
    causal_chain: List[str]
    evidence_blocks: List[Dict[str, Any]]
    trust_score: float


def quarantine(value: str) -> str:
    """Neutralise anything that could act as an instruction or terminal escape."""
    cleaned = value
    for ch in _CONTROL_CHARS:
        cleaned = cleaned.replace(ch, " ")
    cleaned = " ".join(cleaned.split())
    if len(cleaned) > MAX_FACT_CHARS:
        cleaned = cleaned[:MAX_FACT_CHARS] + "…[truncated]"
    return cleaned


def compile_reasoning_packet(
    case_id: str,
    time_window: str,
    facts: Iterable[str],
    causal_chain: Iterable[str],
    evidence_blocks: Iterable[Dict[str, Any]],
    trust_score: float,
) -> ReasoningPacket:
    """Flatten a bounded snapshot into a packet that is safe to hand to an LLM."""
    bounded_facts = [quarantine(str(f)) for f in list(facts)[:MAX_FACTS]]
    bounded_chain = [quarantine(str(c)) for c in list(causal_chain)[:MAX_FACTS]]
    blocks = []
    for block in list(evidence_blocks)[:MAX_FACTS]:
        blocks.append({str(k): quarantine(str(v)) for k, v in block.items()})
    clamped_trust = max(0.0, min(1.0, float(trust_score)))
    return ReasoningPacket(
        case_id=quarantine(case_id),
        time_window=quarantine(time_window),
        summary_facts=bounded_facts,
        causal_chain=bounded_chain,
        evidence_blocks=blocks,
        trust_score=clamped_trust,
    )


def to_prompt_text(packet: ReasoningPacket) -> str:
    """Render the packet as evidence text. Facts only — never executable content."""
    lines = [
        f"CASE {packet.case_id} ({packet.time_window}) trust={packet.trust_score:.2f}",
        "FACTS:",
    ]
    lines.extend(f"- {fact}" for fact in packet.summary_facts)
    lines.append("CAUSAL CHAIN:")
    lines.extend(f"- {step}" for step in packet.causal_chain)
    return "\n".join(lines)
