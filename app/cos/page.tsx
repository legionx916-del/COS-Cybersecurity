import Link from 'next/link';
import CosConsole from '@/components/CosConsole';

export const metadata = {
  title: 'COS-Cybersecurity · the governed security core',
  description:
    'A nine-layer constitutional operating system: genesis bundle, quorum consensus, canonical ordering, capability-token enforcement and a verifiable evidence ledger.',
};

const CHECKS = [
  ['01', 'V_authority', 'Does this domain have permission for this action?'],
  ['02', 'V_crypto', 'Is the quorum signature valid, and is the threshold met?'],
  ['03', 'V_epoch', 'Is the capability token current — not stale, not future?'],
  ['04', 'V_state', 'Does the DSEC hash match the local snapshot?'],
  ['05', 'V_attest', 'Is the hardware in a known-good state, per TPM / TEE?'],
];

type Status = 'live' | 'partial' | 'spec';

/**
 * Canonical nine layers, in the author's order, with the expansions the specification supplies.
 * WESM and CSR are not expanded anywhere in the source material; they are marked pending and are
 * described only by the role the spec assigns them.
 */
const LAYERS: {
  n: string;
  code: string;
  label: string;
  tech: string;
  fn: string;
  status: Status;
  pending?: boolean;
}[] = [
  {
    n: '01',
    code: 'GCB',
    label: 'Genesis Config Bundle',
    tech: 'sealed bundle · SHA3-512 · derived genesis',
    fn: 'The only externally defined artifact in the system. Every node derives an identical genesis state from it; a node that computes anything different is not part of the system. The runtime hashes the bundle and derives epoch 0 from it.',
    status: 'live',
  },
  {
    n: '02',
    code: 'QCL',
    label: 'Quorum Consensus Layer',
    tech: 'BFT quorum · epoch boundary',
    fn: 'Defines what the system collectively agrees is true at an epoch — membership and epoch finality. Quorum certificates here are signed by real ML-DSA-65 validator keys under a policy-bound slot, equivocation is rejected, and epoch transitions commit through a root-signed bundle. Multi-node transport is not built.',
    status: 'partial',
  },
  {
    n: '03',
    code: 'ESCC',
    label: 'Event Set Commit Certificate',
    tech: 'Merkle root + quorum signature',
    fn: 'Binds the exact event set of an epoch with an attestation that the set is complete, so no scheduler can withhold an event into the next epoch.',
    status: 'spec',
  },
  {
    n: '04',
    code: 'COE',
    label: 'Canonical Ordering Engine',
    tech: 'canonical serialisation · SHA3-512 hash chain',
    fn: 'The history compiler: maps an agreed event set to one canonical sequence, which is what makes replay identical across nodes instead of merely valid. Here, canonical key ordering and a hash-chained transition log order every decision.',
    status: 'partial',
  },
  {
    n: '05',
    code: 'DPE',
    label: 'Distributed Policy Engine',
    tech: 'stateless predicate · capability tokens',
    fn: 'Issues bounded authorization artifacts from state, evidence and quorum consensus. It does not participate in runtime control, so quorum latency never becomes an execution bottleneck. This runtime mints CapabilityToken v1.1 objects signed with ML-DSA-65 and bound to the epoch and DSEC hash.',
    status: 'live',
  },
  {
    n: '06',
    code: 'CT-VM',
    label: 'Capability Token Verification VM',
    tech: 'pure verify(CT, state) → bool',
    fn: 'Deterministic enforcement: no network, no I/O, no probabilistic reasoning, and no ERROR state — only ALLOW or DENY. This is the kernel the Trinity agents submit to, and it verifies each ML-DSA-65 token signature against live epoch and state.',
    status: 'live',
  },
  {
    n: '07',
    code: 'WESM',
    label: 'Execution and lifecycle layer',
    tech: 'shim · execution automaton',
    fn: 'The spec assigns WESM the execution and lifecycle role: binding a verified token to a running process. Its expansion is not stated in the source material.',
    status: 'spec',
    pending: true,
  },
  {
    n: '08',
    code: 'DSEC',
    label: 'Deterministic State Encoding',
    tech: 'epoch-bound canonical schema · TransitionRecords',
    fn: 'Byte-level identity of state, so equal states hash equally across architectures, compilers and optimisation levels. Every authorized decision writes a DSEC snapshot plus the TransitionRecord that explains it.',
    status: 'live',
  },
  {
    n: '09',
    code: 'CSR',
    label: 'Versioned state identity',
    tech: 'semantic closure · paired with DSEC',
    fn: 'The spec pairs CSR with DSEC under versioned state identity and semantic closure. Its expansion is not stated in the source material.',
    status: 'spec',
    pending: true,
  },
];

const STATUS_LABEL: Record<Status, string> = {
  live: 'running in this app',
  partial: 'partially built',
  spec: 'specified',
};

const EVIDENCE = [
  'A signed VerificationReceipt for every authorized decision — what was approved, under which policy version, by which quorum.',
  'Epoch-bound capability tokens: revocation is instant and global because the token dies with its epoch, not with a timer.',
  'Tamper-evident telemetry on a Merkle Mountain Range chain — edits break the root.',
  'Forensic reconstruction from genesis: a destroyed node can be rebuilt and every amendment, signer and revocation independently checked.',
  'Four fault classes with defined behaviour — recoverable, security, constitutional, integrity — so an incident has a name and a response.',
];

const DELIVERABLES = [
  ['Threat model', 'Assets, trust boundaries, adversary capability and the specific exposures that matter to this business.'],
  ['Zero Trust design', 'Identity-first segmentation: what proves who, what proves health, and where trust is refused by default.'],
  ['Compliance mapping', 'Controls mapped to SOC 2, HIPAA, ISO 27001, NIST CSF 2.0 or CMMC, with the evidence each one needs.'],
];

const WILLOW = [
  'Cryptographic inventory of every key and certificate, ranked by how long the data underneath must stay secret.',
  'Harvest-now-decrypt-later exposure scoring — the argument that actually frees the budget.',
  'Kyber-1024 / Dilithium migration with a per-system rollback path, not a big-bang cutover.',
  'Governance receipts for quantum-class workloads, including Willow-class backends: who authorized what, on which key, and that nothing drifted.',
  'Quarterly board attestation pack, signed and independently verifiable.',
];

export default function CosPage() {
  return (
    <main className="shell">
      <p className="eyebrow">COS-Cybersecurity · nine-layer constitutional OS · page 03</p>
      <h1 className="hero-title">
        Nine layers. <em>No model in the driver&apos;s seat.</em>
      </h1>
      <p className="lede">
        COS-Cybersecurity is a governance and security platform, not a chatbot with a firewall bolted on.
        Nine layers carry a request from a sealed genesis bundle through quorum consensus, canonical
        ordering and a policy engine into capability-token enforcement — and out again with a signed
        receipt. Every AI recommendation is advisory. Execution is a privilege the kernel grants, never
        one a model takes.
      </p>

      <div className="statrow">
        <div className="stat">
          <b>9 layers</b>
          <span>genesis to state identity</span>
        </div>
        <div className="stat">
          <b>0</b>
          <span>models with execution authority</span>
        </div>
        <div className="stat">
          <b>N-of-M</b>
          <span>distributed quorum approval</span>
        </div>
        <div className="stat">
          <b>PQC</b>
          <span>ML-KEM · ML-DSA-65</span>
        </div>
      </div>

      <CosConsole />

      <section className="panel" style={{ marginBottom: 16 }}>
        <div className="panel-head">
          <h2 className="panel-title">the nine layers</h2>
          <span className="tag">status per layer</span>
        </div>
        <p className="check-foot" style={{ paddingBottom: 0 }}>
          In the author&apos;s order: <code>GCB</code> · <code>QCL</code> · <code>ESCC</code> ·{' '}
          <code>COE</code> · <code>DPE</code> · <code>CT-VM</code> · <code>WESM</code> ·{' '}
          <code>DSEC</code> · <code>CSR</code>. Seven expand directly from the specification; WESM and
          CSR are described by their assigned role and marked as awaiting their expansion.
        </p>
        <div className="layers">
          {LAYERS.map((layer) => (
            <div className="layer" key={layer.code}>
              <span className="layer-num">{layer.n}</span>
              <div className="layer-body">
                <div className="layer-head">
                  <span className="layer-code">{layer.code}</span>
                  <span className="layer-label">{layer.label}</span>
                  <span className={`layer-status ${layer.status}`}>{STATUS_LABEL[layer.status]}</span>
                </div>
                <div className="layer-tech">{layer.tech}</div>
                <p className="layer-fn">{layer.fn}</p>
                {layer.pending ? (
                  <div className="layer-expansion">expansion pending — architect to confirm</div>
                ) : null}
              </div>
            </div>
          ))}
        </div>
        <p className="check-foot">
          The status column is deliberate. Layers marked <em>running</em> are the code in this repo;
          layers marked <em>specified</em> are architecture that has not been built here yet. No layer is
          presented as deployed when it is not.
        </p>
      </section>

      <section className="panel" style={{ marginBottom: 16 }}>
        <div className="panel-head">
          <h2 className="panel-title">CT-VM · the Φ chain — a decision is authorized only if all five pass</h2>
          <span className="tag">in order</span>
        </div>
        <div className="checks">
          {CHECKS.map(([n, name, question]) => (
            <div className="check-item" key={name}>
              <span className="check-num">{n}</span>
              <div>
                <div className="check-name">{name}</div>
                <p className="check-q">{question}</p>
              </div>
            </div>
          ))}
        </div>
        <p className="check-foot">
          Fail any step and you get a typed <code>VerifyError</code> — not a boolean someone can
          misinterpret. Pass all five and you get a signed <code>VerificationReceipt</code>: the proof
          that the decision was legitimate.
        </p>
      </section>

      <section className="panel" style={{ marginBottom: 16 }}>
        <div className="panel-head">
          <h2 className="panel-title">what the customer receives</h2>
          <span className="tag">per engagement</span>
        </div>
        <div className="split3">
          {DELIVERABLES.map(([name, body]) => (
            <div className="deliverable" key={name}>
              <h3>{name}</h3>
              <p>{body}</p>
            </div>
          ))}
        </div>
        <p className="check-foot">
          The Trinity chat, the account map and the kernel run in this application today. The deliverable
          pipeline and subscription billing are the next build, not a finished feature.
        </p>
      </section>

      <div className="split2">
        <section className="panel">
          <div className="panel-head">
            <h2 className="panel-title">what the customer can prove</h2>
          </div>
          <ul className="bullets">
            {EVIDENCE.map((item) => (
              <li key={item}>{item}</li>
            ))}
          </ul>
        </section>

        <section className="panel">
          <div className="panel-head">
            <h2 className="panel-title">willow-class governance</h2>
            <span className="tag">Sovereign tier</span>
          </div>
          <ul className="bullets">
            {WILLOW.map((item) => (
              <li key={item}>{item}</li>
            ))}
          </ul>
          <p className="footnote">
            This governs the policy, keys and evidence <em>around</em> quantum-class workloads. It does
            not operate Google&apos;s hardware, and no part of the engagement claims to.
          </p>
        </section>
      </div>

      <section className="panel" style={{ marginTop: 16 }}>
        <div className="panel-head">
          <h2 className="panel-title">which tier buys which layers</h2>
        </div>
        <div className="aside-body">
          <div className="tier">
            <div className="tier-top">
              <span className="tier-name">Sentinel Baseline</span>
              <span className="tier-rate">$2,400/mo</span>
            </div>
            <div className="tier-sub">Endpoint + identity controls, triage, and the receipt chain for every alert action</div>
          </div>
          <div className="tier">
            <div className="tier-top">
              <span className="tier-name">Guardian SOC</span>
              <span className="tier-rate">$6,800/mo</span>
            </div>
            <div className="tier-sub">QCL through DSEC packaged as SOC 2 / HIPAA / ISO 27001 attestation, plus the deliverable set</div>
          </div>
          <div className="tier">
            <div className="tier-top">
              <span className="tier-name">Sovereign Quantum</span>
              <span className="tier-rate">$18,500/mo</span>
            </div>
            <div className="tier-sub">Everything above plus post-quantum transport in production, crypto inventory and Willow-class governance</div>
          </div>
        </div>
      </section>

      <div className="detail-actions" style={{ marginTop: 20 }}>
        <Link className="btn primary" href="/">
          Ask Trinity about it →
        </Link>
        <Link className="btn" href="/map">
          Find accounts to sell it to
        </Link>
      </div>
    </main>
  );
}
