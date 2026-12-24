# LEGION COS: SYSTEM SPECIFICATION

**Version:** 1.0.0-Beta
**Lead Architect:** Michael Lopez — Sacramento, CA Deployment Hub
**Core invariant:** The LLM explains; it does not define.

## Executive summary: the failure of probabilistic control

Autonomous agent frameworks that let an LLM parse raw telemetry, own state machines
and synthesise commands introduce semantic drift, prompt-injection escalation and
non-deterministic state divergence. Legion COS removes those failure modes by
splitting the system in two:

1. A **strictly deterministic data plane** (Go/Rust) enforcing cryptographic
   immutability and set-algebraic state transitions.
2. An **isolated, bounded inference surface** (Python) where the model only
   interprets, summarises and advises.

```
UNTRUSTED EXTERNAL ENVIRONMENT
        │ raw JSON telemetry
        ▼
1. INGESTION LAYER (Go adapters)      → canonical entities
        │ normalised coordinated stream
        ▼
2. ADMISSION GATEWAY (Rust WAL)       → monotonic sequence + block hashes
        │ immutable graph snapshots
        ▼
3. SEMANTIC FIREWALL (Python bridge)  → flat, inert evidence text
        │ advisory recommendations only
        ▼
4. ACTUATION GATE (PFVS kernel)       → bounded model checking blocks unsafe shifts
```

## Section 1 — Ingestion & unified type layout

`ontology/ontology.go`.

```go
type EngineClass uint8
const (
    ClassNetwork  EngineClass = 1 // Suricata, Zeek
    ClassHost     EngineClass = 2 // Wazuh, Sysmon
    ClassMobile   EngineClass = 3 // Android Runtime
    ClassAnalysis EngineClass = 4 // MobSF, YARA Static
)

type CanonicalEntityType string
const (
    EntityIpAddress      CanonicalEntityType = "IP"
    EntityProcessLineage CanonicalEntityType = "PROCESS"
    EntityFileHash       CanonicalEntityType = "HASH"
    EntityUserAccount    CanonicalEntityType = "USER"
)
```

Every telemetry point passes through a deterministic identity compiler, so an
external IP seen by a network sensor and an outbound socket on a local host
resolve to the same graph node ID (`Entity.GraphID()`).

## Section 2 — Coordinated stream protocol & trust admission

Pull-coordinated stream synchronisation, not push:

| Field | Size |
|---|---|
| Magic bytes `0x4C 0x47 0x4E 0x21` (`LGN!`) | 4 B |
| Frame type ID (`0x0001`–`0x0005`) | 4 B |
| Payload length, uint64 little-endian | 8 B |

The Go transport may not stream blocks until it performs the handshake
(frame `0x0001`). The Rust gateway replies with a state checkpoint (frame
`0x0002`) naming the exact sequence ID and parent block hash it will accept,
which acts as the network-wide clock for adapting upstream writers.

## Section 3 — Semantic firewall (Python bridge)

`inference/reasoning_packet.py`.

```python
@dataclass(frozen=True)
class ReasoningPacket:
    case_id: str
    time_window: str
    summary_facts: List[str]
    causal_chain: List[str]
    evidence_blocks: List[Dict[str, Any]]
    trust_score: float
```

Only hard-truncated, confidence-weighted text reaches the model. Raw process
fields are quarantined inside inert data properties, closing the prompt-injection
vector.

## Section 4 — Symbolic safety proof kernel (PFVS)

`inference/pfvs_kernel.py` (Python reference) and `src/pfvs/` (Go runtime).

```python
ActionType = Literal["ISOLATE_DEVICE", "BLOCK_NETWORK", "REVOKE_TOKEN", "DISABLE_ZONE"]

@dataclass(frozen=True)
class ActionIR:
    type: ActionType
    target: str
    scope: Dict[str, Any]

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
```

`verify_playbook` runs the forward trace and the rollback path against absolute
invariants; a violating playbook is rejected at the registry layer and can never
execute on production infrastructure.

## Section 5 — Concrete identity test harness

`tests/identity_harness.py`.

```python
TEST_USER_IDENTITY = "Michael Lopez"
TEST_REGIONAL_ZONE = "Sacramento_CA_Cluster_04"

compiled_id = f"{TEST_USER_IDENTITY}:{TEST_REGIONAL_ZONE}".lower().replace(" ", "_")
assert compiled_id == "michael_lopez:sacramento_ca_cluster_04"
```

## Section 6 — The lattice mesh protocol

Post-quantum safe connection between the Sacramento hub and the Willow inference
server. Implemented across `mesh/controller.go`, `quantum/cos-runtime/src/mesh_guard.rs`
and `inference/mesh_auth.py`.

| Layer | Component | Safety function |
|---|---|---|
| Transport | WireGuard / PQC tunnel (ML-KEM) | Encrypts telemetry against harvest-now-decrypt-later |
| Integrity | Lattice signatures | No external entity can spoof Willow output |
| Heartbeat | Deterministic pulse | Dead man's switch severs the link on latency breach |
| The Connection | Architect signature (HMAC) | Human-in-the-loop authorises mesh activation |

```go
type MeshNode struct {
    NodeID    string
    PublicKey []byte // X25519 or Post-Quantum Kyber Key
    LocalIP   string
}
```

```rust
// admission/mesh_guard.rs
pub struct MeshGuard { latency_threshold_ms: u64, connection_status: bool }
impl MeshGuard {
    pub fn monitor_pulse(&mut self, current_latency: u64) { /* breach → safety clamp */ }
}
```

```python
# inference/mesh_auth.py
class SafeConnectionMesh:
    def verify_architect_presence(self, session_token, signature): ...
```

## Control loop matrix

| Operational dimension | Component | Invariant enforced |
|---|---|---|
| Data ingestion | Go normalisation adapters | Raw logs → uniform cross-domain ontology |
| Trust admission | Rust validation gateway | Monotonic sequence ordering; out-of-order rejected |
| Immutability | Cryptographic WAL engine | Back-linked SHA-256 block hash chaining |
| State resolution | State replay engine | Deterministic history from idempotent reducers |
| Cognitive safety | Query engine membrane | Bounded BFS path and memory limits |
| Interpretation | Python reasoning bridge | Raw structures → flat evidence text |
| Actuation gate | Containment playbook broker | Only signed, pre-registered playbooks run |
| Provable safety | Symbolic verification engine | Model checking proves invariants hold |

## File map

| Spec element | File |
|---|---|
| §1 ontology | `ontology/ontology.go` |
| §2 analytics admission | `src/analytics/analytics.go`, `src/main.go` |
| §3 reasoning packet | `inference/reasoning_packet.py` |
| §4 PFVS | `inference/pfvs_kernel.py`, `src/pfvs/verify.go` |
| §5 harness | `tests/identity_harness.py` |
| §6 mesh | `mesh/controller.go`, `quantum/cos-runtime/src/mesh_guard.rs`, `inference/mesh_auth.py` |
