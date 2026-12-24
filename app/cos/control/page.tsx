import Link from 'next/link';
import ControlPlane from '@/components/ControlPlane';

export const metadata = {
  title: 'ISI · COS control plane',
  description:
    'Native COS control plane: capability tokens, deterministic policy engine, tool broker, signed human approvals, model router gate, hash-chained audit and recovery.',
};

export default function ControlPlanePage() {
  return (
    <main className="shell">
      <p className="eyebrow">COS-Cybersecurity · native control plane · page 06</p>
      <h1 className="hero-title">
        One policy authority. <em>Every action is signed or it does not happen.</em>
      </h1>
      <p className="lede">
        The control plane is the security foundation for ISI: one deterministic policy engine, one capability authority,
        one tool broker, one model router gate and one hash-chained audit trail. Agents propose; COS decides. Approvals
        are Ed25519-signed and bound to the exact payload, capability tokens are ML-DSA-65 signed, and an unknown
        payment or interrupted operation is never blindly retried.
      </p>

      <ControlPlane />

      <section className="panel" style={{ marginTop: 16 }}>
        <div className="panel-head">
          <h2 className="panel-title">what is connected here and what is not</h2>
        </div>
        <ul className="bullets">
          <li>Capability tokens, approvals, the audit chain and the tool broker run in this app on Node with real keys and a real SQLite store.</li>
          <li>A hardware servicing broker and a payment broker are not connected, so dual-control hardware verbs and payment verbs fail closed with a typed denial.</li>
          <li>The router gate authorises local or online inference; it refuses when the local runtime is absent, because a denial is safer than pretending a model answered.</li>
          <li>Supply-chain upload gating, handoff validation, classification, redaction and recovery states are implemented as modules and covered where the matrix reaches them.</li>
          <li>TPM/TEE attestation remains software-bound, and the legacy constitutional runtime in the nine-layer stack is unchanged.</li>
        </ul>
        <div className="detail-actions" style={{ marginTop: 14 }}>
          <Link className="btn" href="/cos">
            Back to the COS platform
          </Link>
          <Link className="btn" href="/">
            Ask Trinity
          </Link>
        </div>
      </section>
    </main>
  );
}
