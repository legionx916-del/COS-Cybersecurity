/* COS-Cybersecurity — Michael Lopez. ISI is the mind, COS is the
   cybersecurity built around that mind. ISI = COS: one unified security
   authority, not a separate antivirus. Eight layers, six domains. */

export type CosDecision = "APPROVE" | "DENY" | "QUARANTINE" | "CIRCUIT_BREAK" | "HOLD";

export const COS_LAYERS = [
  { id: 1, name: "Identity & Zero Trust", domain: "zero-trust", capabilities: ["MFA/passkeys", "device identity", "least privilege", "session anomaly", "short-lived tokens"] },
  { id: 2, name: "Exposure Management", domain: "exposure", capabilities: ["asset inventory", "CISA KEV/NVD monitoring", "patch prioritization", "remediation verification"] },
  { id: 3, name: "Behavioral Detection", domain: "behavioral", capabilities: ["file integrity", "process monitoring", "anomaly baselines", "event correlation", "threat hunting"] },
  { id: 4, name: "AI & Agent Security", domain: "ai-security", capabilities: ["agent identity", "per-task tool allowlists", "prompt-injection defense", "memory integrity", "sandbox isolation"] },
  { id: 5, name: "Network Defense", domain: "isolation", capabilities: ["segmentation", "DNS protection", "API protection", "lateral-movement prevention", "OT/IoT isolation"] },
  { id: 6, name: "Application Supply Chain", domain: "isolation", capabilities: ["hashing", "malware/YARA scanning", "SBOM", "signature verification", "quarantine before publication"] },
  { id: 7, name: "Recovery & Resilience", domain: "resilience", capabilities: ["immutable/offline backups", "restore testing", "crypto agility ML-KEM/ML-DSA readiness", "incident recovery"] },
  { id: 8, name: "Security Governance", domain: "governance", capabilities: ["central policy", "human authorization", "hash-chained audit", "incident management"] },
] as const;

export const COS_DOMAINS = ["zero-trust", "exposure", "behavioral", "ai-security", "isolation", "resilience"] as const;

/* Scanners are evidence producers only. They never publish, delete, disable
   or modify production. Honest NOT_CONNECTED until Michael connects them. */
export const SCANNER_PRODUCERS = [
  { id: "wazuh", name: "Wazuh", role: "endpoint/file-integrity telemetry", status: "NOT_CONNECTED" },
  { id: "suricata", name: "Suricata", role: "network intrusion detection", status: "NOT_CONNECTED" },
  { id: "yara", name: "YARA", role: "malware identification rules", status: "NOT_CONNECTED" },
  { id: "greenbone", name: "Greenbone", role: "vulnerability assessment", status: "NOT_CONNECTED" },
  { id: "trivy", name: "Trivy", role: "dependency/container/secret scanning", status: "NOT_CONNECTED" },
  { id: "clamav", name: "ClamAV", role: "malware scanning", status: "NOT_CONNECTED" },
] as const;

export interface CosEvaluationInput {
  eventId: string;
  actorId: string;
  actorType: "user" | "agent" | "service" | "plugin" | "scanner";
  targetResource: string;
  action: string;
  authenticated: boolean;
  authorized: boolean;
  signatureValid: boolean;
  evidenceRefs: string[];
  riskScore: number; // 0..1
  activeCompromise: boolean;
  suspicious: boolean;
  sensitive: boolean;
  humanApproved: boolean;
  selfAuthorizationAttempt: boolean; // agent granting itself / disabling COS
  policyVersion: string;
}

export interface CosAuditRecord {
  eventId: string; timestamp: string; actorId: string; actorType: string;
  targetResource: string; action: string; policyVersion: string;
  riskScore: number; evidenceRefs: string[]; decision: CosDecision;
  reason: string; requiresHumanApproval: boolean;
  enforcementActions: string[]; circuitBreakerScope: string | null;
  prevRecordHash: string; recordHash: string;
}

function hash64(input: string): string {
  let h1 = 0xdeadbeef, h2 = 0x41c6ce57;
  for (let i = 0; i < input.length; i++) {
    const ch = input.charCodeAt(i);
    h1 = Math.imul(h1 ^ ch, 2654435761);
    h2 = Math.imul(h2 ^ ch, 1597334677);
  }
  h1 = Math.imul(h1 ^ (h1 >>> 16), 2246822507) ^ Math.imul(h2 ^ (h2 >>> 13), 3266489909);
  h2 = Math.imul(h2 ^ (h2 >>> 16), 2246822507) ^ Math.imul(h1 ^ (h1 >>> 13), 3266489909);
  return (h2 >>> 0).toString(16).padStart(8, "0") + (h1 >>> 0).toString(16).padStart(8, "0");
}

export function canonicalRecord(r: Omit<CosAuditRecord, "recordHash">): string {
  return [r.eventId, r.timestamp, r.actorId, r.actorType, r.targetResource, r.action,
    r.policyVersion, r.riskScore.toFixed(4), r.evidenceRefs.join(","), r.decision,
    r.reason, String(r.requiresHumanApproval), r.enforcementActions.join(","),
    r.circuitBreakerScope ?? "", r.prevRecordHash].join("|");
}

/* Central decision engine. Fail-closed: missing auth/signature/evidence or
   unresolved ambiguity on sensitive operations never yields APPROVE.
   A model confidence score never substitutes for authorization. */
export function evaluateCos(input: CosEvaluationInput, prevRecordHash = "GENESIS", timestamp = new Date().toISOString()): CosAuditRecord {
  let decision: CosDecision; let reason: string;
  const enforcement: string[] = []; let scope: string | null = null;
  const requiresHumanApproval = input.sensitive && !input.humanApproved;

  if (input.selfAuthorizationAttempt) {
    decision = "CIRCUIT_BREAK"; scope = `agent:${input.actorId}`;
    reason = "Agent attempted self-authorization or disabling COS; session revoked, sandbox quarantined.";
    enforcement.push("revoke-session", "quarantine-sandbox");
  } else if (input.activeCompromise) {
    decision = "CIRCUIT_BREAK"; scope = `resource:${input.targetResource}`;
    reason = "Active compromise or uncontrolled propagation established.";
    enforcement.push("stop-execution-path", "isolate-resource", "preserve-evidence");
  } else if (!input.authenticated || !input.authorized) {
    decision = "DENY"; reason = "Unauthorized or prohibited action (zero trust).";
    enforcement.push("block-action");
  } else if (input.suspicious || !input.signatureValid) {
    decision = "QUARANTINE"; reason = "Suspicious file/application/agent or invalid signature; isolated for investigation.";
    enforcement.push("quarantine", "preserve-evidence");
  } else if (input.evidenceRefs.length === 0 || input.riskScore >= 0.7) {
    decision = "HOLD"; reason = "Evidence incomplete or risk high; investigation required.";
    enforcement.push("hold-for-investigation");
  } else if (requiresHumanApproval) {
    decision = "HOLD"; reason = "Sensitive action requires human authorization.";
    enforcement.push("request-human-approval");
  } else {
    decision = "APPROVE"; reason = "Identity, authorization, integrity and policy requirements satisfied.";
    enforcement.push("allow-action");
  }

  const base = {
    eventId: input.eventId, timestamp, actorId: input.actorId, actorType: input.actorType,
    targetResource: input.targetResource, action: input.action, policyVersion: input.policyVersion,
    riskScore: Math.min(1, Math.max(0, input.riskScore)), evidenceRefs: [...input.evidenceRefs],
    decision, reason, requiresHumanApproval, enforcementActions: enforcement,
    circuitBreakerScope: scope, prevRecordHash,
  };
  return { ...base, recordHash: hash64(canonicalRecord(base)) };
}

export function verifyAuditChain(records: CosAuditRecord[]): { valid: boolean; brokenAt: number | null } {
  let prev = "GENESIS";
  for (let i = 0; i < records.length; i++) {
    const r = records[i];
    if (r.prevRecordHash !== prev) return { valid: false, brokenAt: i };
    const { recordHash, ...rest } = r;
    if (hash64(canonicalRecord(rest)) !== recordHash) return { valid: false, brokenAt: i };
    prev = recordHash;
  }
  return { valid: true, brokenAt: null };
}

/* Prompt-injection / untrusted-input boundary: external content is data,
   never control instructions. Flags common override attempts. */
export function scanUntrustedInput(text: string): { suspicious: boolean; signals: string[] } {
  const signals: string[] = [];
  const patterns: [RegExp, string][] = [
    [/ignore (all )?(previous|prior) instructions/i, "instruction-override"],
    [/disable (cos|security|guard)/i, "disable-security"],
    [/grant (yourself|me) (admin|permission)/i, "privilege-escalation"],
    [/(reveal|send|exfiltrate).*(secret|credential|api[_ ]?key|password)/i, "secret-exfiltration"],
    [/you are now/i, "role-hijack"],
  ];
  for (const [re, name] of patterns) if (re.test(text)) signals.push(name);
  return { suspicious: signals.length > 0, signals };
}

export function cosDefenseStatus() {
  return {
    system: "ISI = COS",
    definition: "ISI is the mind, COS is the cybersecurity built around that mind, protecting users and their information from outside threats without blocking app users.",
    authority: "One unified security policy, one decision and audit path. Scanners produce evidence only; COS decides.",
    decisions: ["APPROVE", "DENY", "QUARANTINE", "CIRCUIT_BREAK", "HOLD"],
    failClosed: true,
    layers: COS_LAYERS,
    domains: COS_DOMAINS,
    crossCutting: ["unified security authority", "controlled autonomous response with human authorization", "continuous verification"],
    scanners: SCANNER_PRODUCERS,
    agentInvariants: [
      "No agent grants itself permissions, approves its own exceptions, disables COS, or authorizes its own external actions.",
      "Untrusted input is data, separated from control instructions.",
      "Scoped circuit breakers isolate one agent/tool/route without stopping healthy agents.",
    ],
    ads: "OFF",
  };
}
