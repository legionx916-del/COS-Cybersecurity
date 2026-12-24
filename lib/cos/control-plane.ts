import { AuditLog, type AuditReceipt, type AuditVerification } from './audit';
import { ApprovalAuthority, type SignedApproval } from './approvals';
import { executeTool, CircuitBreakers, RateLimiter, type BrokerDeps, type BrokerResult, type ToolRequest } from './broker';
import { CapabilityAuthority, type SignedCapability } from './capabilities';
import { FinancialLedger } from './financial';
import { ProviderHealth, authorizeRoute, routerStatus, type RouteRequest, type RouteResult } from './inference-router';
import { resolveStateDir } from './keys';
import { POLICY_VERSION, ROLE_ALLOWLIST, ROLES, policyHash, type Role } from './policy';
import { RecoveryController } from './recovery';
import { StateStore } from './state-store';
import { UploadGate } from './threat';
import { listTools } from './tools';

/**
 * The assembled native COS control plane.
 *
 * One object owns the identity authority, approval authority, audit chain, tool broker, model
 * router gate, financial ledger, recovery controller and upload gate over one state directory.
 * It can be instantiated against a temporary directory (the security matrix does this) or used
 * as the process singleton.
 */

export interface ControlPlaneStatus {
  policy: { version: string; hash: string; roles: Role[]; role_allowlist: Record<Role, string[]>; decisions: string[] };
  tools: ReturnType<typeof listTools>;
  audit: AuditVerification & {
    count: number;
    public_key_kid: string;
    public_key_pem: string;
    checkpoints: number;
    recent: AuditReceipt[];
  };
  approvals: { operators: ReturnType<ApprovalAuthority['operators']>; recent: Record<string, unknown>[] };
  recovery: ReturnType<RecoveryController['state']>;
  capabilities: { issuer_kid: string; revocations: { id: string; kind: string; revoked_at: number }[] };
  finance: { provider: string | null; payments: ReturnType<FinancialLedger['list']> };
  uploads: ReturnType<UploadGate['list']>;
  router: ReturnType<typeof routerStatus>;
  breakers: ReturnType<CircuitBreakers['list']>;
  hardware_broker: boolean;
}

export class ControlPlane implements BrokerDeps {
  readonly stateDir: string;
  readonly store: StateStore;
  readonly audit: AuditLog;
  readonly approvals: ApprovalAuthority;
  readonly capabilities: CapabilityAuthority;
  readonly breakers: CircuitBreakers;
  readonly rateLimiter: RateLimiter;
  readonly health: ProviderHealth;
  readonly financial: FinancialLedger;
  readonly recovery: RecoveryController;
  readonly uploads: UploadGate;
  private hardwareBroker = false;

  constructor(stateDir?: string, options: { memoryOnlyAudit?: boolean } = {}) {
    this.stateDir = resolveStateDir(stateDir);
    this.store = new StateStore(this.stateDir);
    this.audit = new AuditLog(this.stateDir, { memoryOnly: options.memoryOnlyAudit === true });
    this.approvals = new ApprovalAuthority(this.stateDir, this.store);
    this.capabilities = new CapabilityAuthority(this.stateDir, this.store);
    this.breakers = new CircuitBreakers();
    this.rateLimiter = new RateLimiter();
    this.health = new ProviderHealth();
    this.financial = new FinancialLedger(this.store);
    this.recovery = new RecoveryController(this.store, this.audit);
    this.uploads = new UploadGate(this.store);
  }

  hardwareBrokerAvailable(): boolean {
    return this.hardwareBroker;
  }

  /** Declares whether a real hardware servicing broker is connected. Default is no. */
  setHardwareBroker(available: boolean): void {
    this.hardwareBroker = available;
  }

  issueCapability(input: {
    agent_id: string;
    role: Role;
    audience: string;
    framework?: string;
    operations?: string[];
    session_id?: string;
    ttl_seconds?: number;
    now?: number;
  }): SignedCapability {
    return this.capabilities.issue(input);
  }

  executeTool(request: ToolRequest): BrokerResult {
    return executeTool(this, request);
  }

  authorizeRoute(request: RouteRequest): RouteResult {
    return authorizeRoute({ audit: this.audit, capabilities: this.capabilities, health: this.health }, request);
  }

  issueApproval(
    operatorId: string,
    input: { tool_name: string; payload_digest: string; ttl_ms?: number; quorum?: number; now?: number },
  ): SignedApproval {
    return this.approvals.issueApproval(operatorId, input);
  }

  status(): ControlPlaneStatus {
    const verification = this.audit.verify();
    return {
      policy: {
        version: POLICY_VERSION,
        hash: policyHash(),
        roles: ROLES,
        role_allowlist: ROLE_ALLOWLIST,
        decisions: ['APPROVE', 'DENY', 'QUARANTINE', 'CIRCUIT_BREAK'],
      },
      tools: listTools(),
      audit: {
        ...verification,
        count: this.audit.count,
        public_key_kid: this.audit.kid(),
        public_key_pem: this.audit.publicPem(),
        checkpoints: this.audit.checkpoints().length,
        recent: this.audit.tail(8),
      },
      approvals: {
        operators: this.approvals.operators(),
        recent: this.approvals.pending(10),
      },
      recovery: this.recovery.state(),
      capabilities: {
        issuer_kid: this.capabilities.kid,
        revocations: this.capabilities.revocations(10),
      },
      finance: {
        provider: this.financial.providerId(),
        payments: this.financial.list(5),
      },
      uploads: this.uploads.list(5),
      router: routerStatus(this.health),
      breakers: this.breakers.list(),
      hardware_broker: this.hardwareBroker,
    };
  }

  close(): void {
    this.store.close();
  }
}

export function controlPlane(): ControlPlane {
  const holder = globalThis as unknown as { __isiCosControlPlane?: ControlPlane };
  if (!holder.__isiCosControlPlane) {
    const plane = new ControlPlane();
    plane.approvals.ensureDefaultOperators();
    holder.__isiCosControlPlane = plane;
  }
  return holder.__isiCosControlPlane;
}
