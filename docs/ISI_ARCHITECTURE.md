# ISI Architecture — distributed cognitive verification

ISI is the **cognitive policy engine** of Legion COS, not a router between APIs.
It encodes how models may think, what counts as progress, what is forbidden, and
how memory is shaped. All agents are subroutines of ISI, not independent
personalities.

## What ISI is not

Not "a bunch of agents chatting", and not "multi-model load balancing". The
innovation is **consensus-validated security reasoning**: weighted trust scoring,
Byzantine suppression, confidence decay, corroborated event validation and
memory-linked threat reconstruction.

## Defensive trinity v1

```
Suricata (network)  ─┐
Wazuh (endpoint)     ├─► normalisation ─► ISI CORE ─► Legion dashboard
Elastic (pipeline)  ─┘
```

Each engine outputs structured JSON; ISI normalises them onto shared entities
(`ontology/`), then applies consensus and trust decay.

### Consensus and Byzantine suppression

- **Engine A** flags an attack, **engines B and C** show a normal baseline →
  suppress or decay the score instead of paging an analyst.
- A compromised sensor feeding false data is indistinguishable from a faulty one;
  both are handled by the same corroboration rules.
- Weighted, not majority, voting:
  `score = reasoning*0.35 + factual*0.30 + consistency*0.20 + alignment*0.15`.

### Trust calibration (the real engineering problem)

When to suppress, when to escalate, how fast confidence decays, how to reconcile
conflicting engines, and how to keep explainability deterministic. Guard rails:

- loop caps and diminishing-return thresholds (`improvement < 0.03 → stop`)
- similarity/entropy checks to stop refinement spirals
- every decision appended to `ledger/trace.log`

## Cognition modes

```json
{
  "cognition_mode": "threat_analysis_v3",
  "constraints": { "speculation_allowed": false, "evidence_required": true, "max_uncertainty": 0.08 },
  "routing": { "primary": "claude", "fallback": "openai", "critic": "groq" }
}
```

Modes define thinking rules first, model choice second.

## Phases

| Phase | Subroutine | Responsibility |
|---|---|---|
| Plan | Planner | Decompose task into cognitive phases |
| Screen | Security | Filter inputs, tools and outputs for risk |
| Gather | Research | Tools and external data |
| Check | Logic / Critique | Internal consistency, no speculation |
| Remember | Memory | What is worth remembering, and how |
| Answer | Synthesizer | Final narrative |

## Implementation map

| Concept | File |
|---|---|
| Debate + synthesis loop | `app/isi.py` |
| Pre-model analytics gate | `src/analytics/analytics.go`, `app/isi.py` |
| Constitutional policy | `app/firewall.py`, `business_profiles/*.json` |
| Provider specialists | `app/providers.py` (OpenAI, Anthropic, Gemini, local) |
| Consensus receipts | `runtime/consensus/coordinator.go`, `runtime/isi/engine.go` |
| Weighted routing | `runtime/providers/*`, `src/trinity/router.ts` |
| Memory | `runtime/memory.go`, `src/memoryplane/memoryplane.go` |
| Swarm | `runtime/swarm.go`, `runtime/providers/swarm_local.go` |
| Trace ledger | `ledger/trace.log` (written by `app/firewall.py`) |

## Safety boundary

ISI may ingest telemetry, summarise alerts, correlate events, classify findings,
recommend mitigations, automate defensive workflows and assist analysts. It does
not autonomously attack, exploit, harvest credentials or deploy payloads. Actions
remain advisory until a PFVS-verified playbook authorises them.
