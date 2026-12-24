export type Framework = 'HIPAA' | 'SOC2' | 'GDPR';

export type PracticeKey =
  | 'governance'
  | 'policies'
  | 'riskAssessment'
  | 'assetInventory'
  | 'training'
  | 'backgroundChecks'
  | 'mfa'
  | 'leastPrivilege'
  | 'offboarding'
  | 'sessionControls'
  | 'encryptionAtRest'
  | 'encryptionInTransit'
  | 'keyManagement'
  | 'logging'
  | 'monitoring'
  | 'vulnerabilityMgmt'
  | 'changeMgmt'
  | 'backup'
  | 'incidentResponse'
  | 'breachNotification'
  | 'vendorRisk'
  | 'contracts'
  | 'privacyNotice'
  | 'consent'
  | 'ropa'
  | 'dsar'
  | 'dpo'
  | 'dpia'
  | 'transfers'
  | 'retention'
  | 'physicalSecurity';

export type Industry = 'healthcare' | 'fintech' | 'saas' | 'ecommerce' | 'government' | 'other';
export type Size = 'solo' | 'small' | 'mid' | 'large';
export type Deployment = 'cloud' | 'onprem' | 'hybrid';
export type HipaaRole = 'covered-entity' | 'business-associate' | 'none' | 'unsure';
export type DataType = 'phi' | 'pii' | 'payment' | 'biometric' | 'children' | 'secrets';

export interface Intake {
  orgName: string;
  scope: string;
  industry: Industry;
  size: Size;
  deployment: Deployment;
  dataTypes: DataType[];
  euDataSubjects: boolean;
  hipaaRole: HipaaRole;
  frameworks: Framework[];
  practices: Record<PracticeKey, boolean>;
}

export interface ControlDefinition {
  key: string;
  title: string;
  domain: string;
  practice: PracticeKey;
  objective: string;
  implementation: string[];
  evidence: string[];
  refs: Partial<Record<Framework, string[]>>;
  priority: 1 | 2 | 3;
}

export interface ScopedControl extends ControlDefinition {
  frameworks: Framework[];
  status: 'in-place' | 'gap';
}

export interface ScopeFinding {
  framework: Framework;
  status: 'applies' | 'conditional' | 'not-selected';
  headline: string;
  details: string[];
}

export interface RiskItem {
  id: string;
  controlKey: string;
  title: string;
  frameworks: Framework[];
  severity: 'critical' | 'high' | 'medium';
  score: number;
  consequence: string;
  mitigation: string;
}

export interface RoadmapPhase {
  window: string;
  goal: string;
  items: { controlKey: string; title: string; refs: string }[];
}

export interface Assessment {
  generatedAt: string;
  frameworks: Framework[];
  controls: ScopedControl[];
  scope: ScopeFinding[];
  risks: RiskItem[];
  roadmap: RoadmapPhase[];
  score: number;
  weightMet: number;
  weightTotal: number;
  inPlace: number;
  gaps: number;
  evidenceCount: number;
  frameworkScores: { framework: Framework; score: number; controls: number; gaps: number }[];
}

export interface PracticeMeta {
  key: PracticeKey;
  label: string;
  hint: string;
  group: string;
}

export const FRAMEWORK_META: Record<
  Framework,
  { name: string; short: string; tagline: string; accent: string }
> = {
  HIPAA: {
    name: 'HIPAA Security Rule',
    short: 'HIPAA',
    tagline: 'PHI safeguards, BAAs, breach notification (45 CFR Parts 160 & 164)',
    accent: 'hipaa',
  },
  SOC2: {
    name: 'SOC 2 Trust Services Criteria',
    short: 'SOC 2',
    tagline: 'AICPA TSC 2017 (2022 revision): CC1–CC9 plus optional criteria',
    accent: 'soc2',
  },
  GDPR: {
    name: 'EU General Data Protection Regulation',
    short: 'GDPR',
    tagline: 'Regulation (EU) 2016/679: lawful processing, rights, transfers',
    accent: 'gdpr',
  },
};

export const FRAMEWORK_ORDER: Framework[] = ['HIPAA', 'SOC2', 'GDPR'];

export const DEFAULT_INTAKE: Intake = {
  orgName: '',
  scope: '',
  industry: 'saas',
  size: 'small',
  deployment: 'cloud',
  dataTypes: ['pii'],
  euDataSubjects: false,
  hipaaRole: 'none',
  frameworks: ['SOC2'],
  practices: {
    governance: false,
    policies: false,
    riskAssessment: false,
    assetInventory: false,
    training: false,
    backgroundChecks: false,
    mfa: false,
    leastPrivilege: false,
    offboarding: false,
    sessionControls: false,
    encryptionAtRest: false,
    encryptionInTransit: false,
    keyManagement: false,
    logging: false,
    monitoring: false,
    vulnerabilityMgmt: false,
    changeMgmt: false,
    backup: false,
    incidentResponse: false,
    breachNotification: false,
    vendorRisk: false,
    contracts: false,
    privacyNotice: false,
    consent: false,
    ropa: false,
    dsar: false,
    dpo: false,
    dpia: false,
    transfers: false,
    retention: false,
    physicalSecurity: false,
  },
};
