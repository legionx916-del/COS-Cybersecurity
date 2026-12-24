export type Sector =
  | 'Healthcare'
  | 'Financial Services'
  | 'Manufacturing'
  | 'Legal'
  | 'Logistics'
  | 'SaaS'
  | 'Retail'
  | 'Construction'
  | 'Education'
  | 'Energy';

export type Tier = 'Sentinel Baseline' | 'Guardian SOC' | 'Sovereign Quantum';

export interface Lead {
  id: string;
  company: string;
  sector: Sector;
  city: string;
  state: string;
  lat: number;
  lng: number;
  employees: number;
  /** 0-100 likelihood this account buys in the next two quarters. */
  score: number;
  signals: string[];
  gap: string;
  estimatedAcv: number;
  recommendedTier: Tier;
  contact: { name: string; role: string };
  angle: string;
}

export const SECTORS: Sector[] = [
  'Healthcare',
  'Financial Services',
  'Manufacturing',
  'Legal',
  'Logistics',
  'SaaS',
  'Retail',
  'Construction',
  'Education',
  'Energy',
];

export const LEADS: Lead[] = [
  {
    id: 'northgate-medical',
    company: 'Northgate Medical Group',
    sector: 'Healthcare',
    city: 'Austin',
    state: 'TX',
    lat: 30.2672,
    lng: -97.7431,
    employees: 340,
    score: 94,
    signals: [
      'HIPAA breach self-report filed 41 days ago',
      '12 clinics still on unsupported EHR endpoints',
      'Hiring a Director of Compliance this quarter',
    ],
    gap: 'No managed detection on the clinic VLANs; backups are unencrypted tape.',
    estimatedAcv: 81600,
    recommendedTier: 'Guardian SOC',
    contact: { name: 'Dana Whitfield', role: 'COO' },
    angle:
      'Lead with breach containment cost, not features. They have already paid the fine for one incident.',
  },
  {
    id: 'cobalt-ridge-capital',
    company: 'Cobalt Ridge Capital',
    sector: 'Financial Services',
    city: 'Denver',
    state: 'CO',
    lat: 39.7392,
    lng: -104.9903,
    employees: 180,
    score: 91,
    signals: [
      'SEC exam scheduled in 90 days',
      'Two advisors using personal Gmail for client files',
      'No written incident response plan',
    ],
    gap: 'Identity sprawl across 4 cloud tenants, no MFA on the advisory desk.',
    estimatedAcv: 124800,
    recommendedTier: 'Guardian SOC',
    contact: { name: 'Marcus Adeyemi', role: 'CISO (interim)' },
    angle: 'Frame the engagement as exam evidence: policy, logs and attestation in one package.',
  },
  {
    id: 'harborline-freight',
    company: 'Harborline Freight',
    sector: 'Logistics',
    city: 'Seattle',
    state: 'WA',
    lat: 47.6062,
    lng: -122.3321,
    employees: 620,
    score: 88,
    signals: [
      'Fleet telematics vendor suffered a supply-chain breach',
      'Weekend ransomware attempt on the dispatch server',
      'Insurance renewal requires MFA proof',
    ],
    gap: 'Flat network between dispatch and payroll; no segmentation at all.',
    estimatedAcv: 187200,
    recommendedTier: 'Sovereign Quantum',
    contact: { name: 'Priya Raghunathan', role: 'VP Operations' },
    angle: 'Their insurer is already forcing the spend. Sell the segmentation roadmap first.',
  },
  {
    id: 'meridian-fabrication',
    company: 'Meridian Fabrication',
    sector: 'Manufacturing',
    city: 'Chicago',
    state: 'IL',
    lat: 41.8781,
    lng: -87.6298,
    employees: 410,
    score: 86,
    signals: [
      'Plant floor running Windows 7 HMIs',
      'New DoD subcontract requires CMMC readiness',
      'OT network reachable from guest Wi-Fi',
    ],
    gap: 'IT and OT share a single domain; CMMC evidence is nonexistent.',
    estimatedAcv: 148800,
    recommendedTier: 'Guardian SOC',
    contact: { name: 'Ellen Kowalski', role: 'Director of IT' },
    angle: 'CMMC is the budget unlock. Quote the readiness gap assessment as phase zero.',
  },
  {
    id: 'vance-okafor-llp',
    company: 'Vance & Okafor LLP',
    sector: 'Legal',
    city: 'Boston',
    state: 'MA',
    lat: 42.3601,
    lng: -71.0589,
    employees: 145,
    score: 83,
    signals: [
      'Client confidentiality review after a paralegal phishing loss',
      '$2.1M wire fraud attempt against a client trust account',
      'No email authentication on the firm domain',
    ],
    gap: 'No DMARC, no privileged-access logging, no matter-level data map.',
    estimatedAcv: 69600,
    recommendedTier: 'Guardian SOC',
    contact: { name: 'Ruth Okafor', role: 'Managing Partner' },
    angle: 'Trust-account wire fraud is the pain they feel. Demo business email compromise defense.',
  },
  {
    id: 'tessellate-labs',
    company: 'Tessellate Labs',
    sector: 'SaaS',
    city: 'San Jose',
    state: 'CA',
    lat: 37.3382,
    lng: -121.8863,
    employees: 260,
    score: 81,
    signals: [
      'Enterprise prospect demanded SOC 2 Type II',
      'Post-quantum cryptography question on an RFP',
      'Secrets found in a public repo last quarter',
    ],
    gap: 'No SOC 2 evidence pipeline; crypto inventory does not exist.',
    estimatedAcv: 204000,
    recommendedTier: 'Sovereign Quantum',
    contact: { name: 'Ivan Duarte', role: 'VP Engineering' },
    angle: 'Their RFP already asks for PQC. Lead with crypto-agility and the audit evidence trail.',
  },
  {
    id: 'bluebonnet-retail',
    company: 'Bluebonnet Retail Group',
    sector: 'Retail',
    city: 'Atlanta',
    state: 'GA',
    lat: 33.749,
    lng: -84.388,
    employees: 890,
    score: 78,
    signals: [
      'POS vendor terminated support in January',
      'Card brand fine risk on 140 stores',
      'No 24/7 monitoring of payment network',
    ],
    gap: 'Store networks are unmonitored; card data flows through an unsupported POS.',
    estimatedAcv: 156000,
    recommendedTier: 'Guardian SOC',
    contact: { name: 'Terrance Boyle', role: 'CIO' },
    angle: 'Speak in card-brand fines and per-store downtime, not in CVEs.',
  },
  {
    id: 'ironbark-construction',
    company: 'Ironbark Construction',
    sector: 'Construction',
    city: 'Phoenix',
    state: 'AZ',
    lat: 33.4484,
    lng: -112.074,
    employees: 230,
    score: 74,
    signals: [
      'Subcontractor invoice fraud lost $180k',
      'Company phone plan has no device management',
      'Bid documents shared over personal Dropbox',
    ],
    gap: 'No vendor payment verification and no endpoint control on field laptops.',
    estimatedAcv: 52800,
    recommendedTier: 'Sentinel Baseline',
    contact: { name: 'Rosa Delgado', role: 'CFO' },
    angle: 'Start with payment-fraud controls and device hygiene. Fast, visible win.',
  },
  {
    id: 'crestline-charter',
    company: 'Crestline Charter Schools',
    sector: 'Education',
    city: 'Nashville',
    state: 'TN',
    lat: 36.1627,
    lng: -86.7816,
    employees: 480,
    score: 71,
    signals: [
      'Student records access audit opened by the state',
      'Staff accounts shared across 9 campuses',
      'Free grant funding for cyber readiness',
    ],
    gap: 'Shared credentials and no records-access logging across campuses.',
    estimatedAcv: 61200,
    recommendedTier: 'Sentinel Baseline',
    contact: { name: 'Kevin Marsh', role: 'Director of Technology' },
    angle: 'State audit findings are the urgency. Grant money covers most of year one.',
  },
  {
    id: 'silver-fork-energy',
    company: 'Silver Fork Energy',
    sector: 'Energy',
    city: 'Salt Lake City',
    state: 'UT',
    lat: 40.7608,
    lng: -111.891,
    employees: 520,
    score: 69,
    signals: [
      'SCADA vendor access via shared VPN account',
      'NERC CIP self-assessment due in two quarters',
      'No quantum-readiness plan for long-lived telemetry keys',
    ],
    gap: 'Shared vendor VPN with no session recording; keys have no rotation policy.',
    estimatedAcv: 222000,
    recommendedTier: 'Sovereign Quantum',
    contact: { name: 'Aisha Bennett', role: 'Head of Grid Security' },
    angle: 'Long-lived telemetry keys are exactly the harvest-now-decrypt-later conversation.',
  },
  {
    id: 'pinecrest-dental',
    company: 'Pinecrest Dental Partners',
    sector: 'Healthcare',
    city: 'Portland',
    state: 'OR',
    lat: 45.5152,
    lng: -122.6784,
    employees: 120,
    score: 66,
    signals: [
      'Practice management SaaS outage exposed no fallback',
      'Backups tested once in three years',
      'No breach response retainer',
    ],
    gap: 'Backup restore has never been proven; no incident retainer in place.',
    estimatedAcv: 40800,
    recommendedTier: 'Sentinel Baseline',
    contact: { name: 'Dr. Alan Reese', role: 'Managing Dentist' },
    angle: 'Offer a restore drill as the first deliverable. It proves value in week one.',
  },
  {
    id: 'kestrel-analytics',
    company: 'Kestrel Analytics',
    sector: 'SaaS',
    city: 'Raleigh',
    state: 'NC',
    lat: 35.7796,
    lng: -78.6382,
    employees: 95,
    score: 63,
    signals: [
      'Crypto-agility item added to the board risk register',
      'Single cloud region, no failover',
      'Customer security questionnaires doubling year over year',
    ],
    gap: 'No control mapping, so every questionnaire is rebuilt from scratch.',
    estimatedAcv: 45600,
    recommendedTier: 'Guardian SOC',
    contact: { name: 'Nadia Petrova', role: 'CTO' },
    angle: 'Sell the reusable control library. It saves their team weeks per deal.',
  },
  {
    id: 'redwater-utilities',
    company: 'Redwater Utilities',
    sector: 'Energy',
    city: 'Minneapolis',
    state: 'MN',
    lat: 44.9778,
    lng: -93.265,
    employees: 610,
    score: 61,
    signals: [
      'Legacy meter network with vendor-only admin access',
      'Regulator requested a supply-chain risk summary',
      'No third-party risk register',
    ],
    gap: 'Vendor-only admin access and no inventory of supplier dependencies.',
    estimatedAcv: 198000,
    recommendedTier: 'Sovereign Quantum',
    contact: { name: 'Grace Lindqvist', role: 'Chief Risk Officer' },
    angle: 'Regulator request is the entry point. Deliver the supply-chain register, then expand.',
  },
  {
    id: 'foundry-nine',
    company: 'Foundry Nine Studio',
    sector: 'Manufacturing',
    city: 'Miami',
    state: 'FL',
    lat: 25.7617,
    lng: -80.1918,
    employees: 70,
    score: 57,
    signals: [
      'Design IP leaked through a freelancer laptop',
      'No endpoint encryption on contractor devices',
      'Client NDA now requires security attestation',
    ],
    gap: 'Contractor devices are entirely unmanaged.',
    estimatedAcv: 33600,
    recommendedTier: 'Sentinel Baseline',
    contact: { name: 'Omar Haddad', role: 'Studio Director' },
    angle: 'Small deal, fast close. IP leak story writes the proposal for you.',
  },
];

export function getLead(id: string | null | undefined): Lead | undefined {
  if (!id) return undefined;
  return LEADS.find((lead) => lead.id === id);
}

export function formatCurrency(value: number): string {
  return value.toLocaleString('en-US', {
    style: 'currency',
    currency: 'USD',
    maximumFractionDigits: 0,
  });
}
