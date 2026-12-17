/* COS-Cybersecurity Command Center — Michael Lopez. ISI=COS. */
import { cosDefenseStatus } from "../../lib/cos-defense";
export const dynamic = "force-dynamic";
export default function CosPage() {
  const s = cosDefenseStatus();
  return (
    <main style={{ padding: 24, fontFamily: "system-ui" }}>
      <h1>{s.system} — Cybersecurity Command Core</h1>
      <p>{s.definition}</p>
      <p>{s.authority} Decisions: {s.decisions.join(" / ")}. Fail-closed.</p>
      <h2>Eight defensive layers</h2>
      <ul>{s.layers.map((l) => <li key={l.id}><strong>Layer {l.id}: {l.name}</strong> — {l.capabilities.join(", ")}</li>)}</ul>
      <h2>Scanner evidence producers</h2>
      <ul>{s.scanners.map((x) => <li key={x.id}>{x.name}: {x.role} — {x.status}</li>)}</ul>
      <h2>Agent invariants</h2>
      <ul>{s.agentInvariants.map((x) => <li key={x}>{x}</li>)}</ul>
    </main>
  );
}
