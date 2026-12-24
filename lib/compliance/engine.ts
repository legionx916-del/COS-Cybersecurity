import { CONTROL_LIBRARY } from './controls';
import {
  Assessment,
  DEFAULT_INTAKE,
  FRAMEWORK_META,
  FRAMEWORK_ORDER,
  Framework,
  Industry,
  Intake,
  PracticeKey,
  RiskItem,
  RoadmapPhase,
  ScopeFinding,
  ScopedControl,
} from './types';

const SEVERITY_BASE: Record<number, number> = { 1: 6, 2: 4, 3: 2 };

const DOMAIN_CONSEQUENCE: Record<string, string> = {
  governance:
    'Controls decay without an accountable owner, and an assessor cannot obtain evidence when it is requested.',
  access:
    'Unauthorized or excessive access to regulated data goes undetected and fails access-control testing.',
  data: 'Regulated data is exposed at rest or in transit, triggering breach-notification obligations.',
  detection:
    'Intrusions and insider misuse stay invisible, expanding the scope and duration of any incident.',
  response:
    'A contained event becomes a reportable breach because response and notification clocks are missed.',
  vendors:
    'A processor incident becomes your incident without contractual notice, audit rights, or deletion guarantees.',
  privacy:
    'Processing lacks a demonstrable basis, data-subject requests go unanswered, and supervisory exposure grows.',
  engineering:
    'Unreviewed changes introduce vulnerabilities and undermine the integrity of regulated records.',
  facilities:
    'Physical access or media reuse leaks regulated data outside the logical controls you rely on.',
};

const PRIORITY_LABEL: Record<number, string> = {
  1: 'Blocking — an assessor will test this first',
  2: 'Core — expected for a credible program',
  3: 'Maturity — closes residual exposure',
};

export function suggestFrameworks(intake: Intake): Framework[] {
  const suggested = new Set<Framework>();
  const phiSignal =
    intake.industry === 'healthcare' ||
    intake.dataTypes.includes('phi') ||
    intake.hipaaRole !== 'none';
  if (phiSignal) suggested.add('HIPAA');
  if (intake.euDataSubjects) suggested.add('GDPR');
  if (
    ['saas', 'fintech', 'ecommerce', 'other'].includes(intake.industry) ||
    (!phiSignal && intake.industry !== 'government')
  ) {
    suggested.add('SOC2');
  }
  if (suggested.size === 0) suggested.add('SOC2');
  return FRAMEWORK_ORDER.filter((f) => suggested.has(f));
}

export const INDUSTRY_LABEL: Record<Industry, string> = {
  healthcare: 'Healthcare / life sciences',
  fintech: 'Fintech / financial services',
  saas: 'SaaS / technology',
  ecommerce: 'E-commerce / retail',
  government: 'Government / public sector',
  other: 'Other',
};

export const SIZE_LABEL: Record<string, string> = {
  solo: '1–10 people',
  small: '11–50 people',
  mid: '51–250 people',
  large: '250+ people',
};

function hipaaFinding(intake: Intake): ScopeFinding {
  const hasPhi = intake.dataTypes.includes('phi') || intake.industry === 'healthcare';
  if (!intake.frameworks.includes('HIPAA')) {
    return {
      framework: 'HIPAA',
      status: 'not-selected',
      headline: hasPhi ? 'PHI detected — HIPAA is not in this assessment' : 'Not included',
      details: hasPhi
        ? [
            'Your profile shows health data but HIPAA was not selected, so PHI safeguards, BAAs, and breach notification are not in the plan.',
            'Add HIPAA before handling PHI; the Security Rule follows the data, not the contract label.',
          ]
        : [
            'HIPAA becomes relevant the moment you create, receive, maintain, or transmit PHI for a covered entity.',
            'If you serve healthcare clients, expect a BAA request and add HIPAA to the assessment.',
          ],
    };
  }
  if (intake.hipaaRole === 'covered-entity') {
    return {
      framework: 'HIPAA',
      status: 'applies',
      headline: 'Covered entity — Security, Privacy and Breach Notification Rules apply',
      details: [
        'You must comply with the Security Rule (45 CFR Part 164 Subpart C), the Privacy Rule, and the Breach Notification Rule.',
        'Every business associate needs a signed BAA before PHI is shared; downstream subcontractors need one too.',
        'Breach notice to individuals without unreasonable delay and no later than 60 days; HHS notification; media notice for 500+ residents of a state.',
        'Security documentation must be retained for six years (45 CFR §164.316(b)(2)).',
      ],
    };
  }
  if (intake.hipaaRole === 'business-associate') {
    return {
      framework: 'HIPAA',
      status: 'applies',
      headline: 'Business associate — Security Rule applies through each BAA',
      details: [
        'The Security Rule binds you contractually through every BAA you sign with a covered entity.',
        'You must flow equivalent obligations to subcontractors that touch PHI, and notify the covered entity of any breach without unreasonable delay (max 60 days).',
        'Covered entities will request evidence of risk analysis, access control, audit logging, and contingency planning during vendor review.',
      ],
    };
  }
  if (hasPhi) {
    return {
      framework: 'HIPAA',
      status: 'conditional',
      headline: 'PHI present, role unresolved — confirm before collecting evidence',
      details: [
        'Your answers show health data but the HIPAA role is unresolved. If you provide services to a covered entity involving PHI, you are most likely a business associate.',
        'Resolve the role first: it determines who signs BAAs, who notifies whom, and whose notice obligations apply.',
        'Treat the Security Rule controls below as applicable until the role is documented.',
      ],
    };
  }
  return {
    framework: 'HIPAA',
    status: 'conditional',
    headline: 'No PHI identified — HIPAA not currently triggered',
    details: [
      'HIPAA is not triggered by your current profile. The Security Rule applies to covered entities and their business associates, not to all US businesses.',
      'If you begin handling PHI for a healthcare client, a BAA is required before any access is granted.',
      'Controls retained here are useful baseline safeguards even outside HIPAA scope.',
    ],
  };
}

function soc2Finding(intake: Intake): ScopeFinding {
  if (!intake.frameworks.includes('SOC2')) {
    return {
      framework: 'SOC2',
      status: 'not-selected',
      headline: 'Not included',
      details: [
        'SOC 2 is a voluntary attestation, usually triggered by enterprise buyers or a security questionnaire.',
        'It becomes relevant when a customer requires an independent report over security, availability, or confidentiality.',
      ],
    };
  }
  const optional: string[] = [];
  if (intake.dataTypes.includes('pii')) optional.push('Privacy (P series) because you process personal data');
  if (intake.dataTypes.includes('secrets') || intake.dataTypes.includes('pii'))
    optional.push('Confidentiality (C1) for protected customer and business data');
  optional.push('Availability (A1) because you operate services customers depend on');
  if (intake.dataTypes.includes('payment'))
    optional.push('Processing integrity (PI1) for transaction accuracy');
  return {
    framework: 'SOC2',
    status: 'applies',
    headline: 'Voluntary attestation — common criteria plus scoped optional criteria',
    details: [
      'The common criteria CC1–CC9 always apply. Optional criteria are added based on what you commit to customers: ' +
        optional.join('; ') +
        '.',
      'Type I reports design at a point in time. Type II reports operating effectiveness across a 3–12 month observation window.',
      'Your auditor samples evidence across the whole period, so controls must run continuously rather than be reconstructed before the audit.',
      'Management asserts to the description of the system; scope the boundary (systems, people, locations, vendors) before fieldwork starts.',
    ],
  };
}

function gdprFinding(intake: Intake): ScopeFinding {
  if (!intake.frameworks.includes('GDPR')) {
    if (intake.euDataSubjects) {
      return {
        framework: 'GDPR',
        status: 'conditional',
        headline: 'EU/EEA data subjects detected — GDPR is not in this assessment',
        details: [
          'Your answers indicate EU/EEA personal data but GDPR is not selected, so Art. 30 records, Art. 28 contracts, 72-hour breach reporting, and transfer safeguards are missing.',
          'GDPR applies under Art. 3 even without an EU establishment if you offer goods or services to people in the EU or monitor their behavior.',
          'Add GDPR to cover the obligations your customers and supervisory authorities will test.',
        ],
      };
    }
    return {
      framework: 'GDPR',
      status: 'not-selected',
      headline: 'Not included',
      details: [
        'GDPR applies to processing of EU/EEA personal data, not to US processing by itself.',
        'US state privacy laws (for example CCPA/CPRA) may still apply; GDPR controls are a useful baseline but are not a substitute.',
      ],
    };
  }
  if (intake.euDataSubjects) {
    return {
      framework: 'GDPR',
      status: 'applies',
      headline: 'GDPR applies — EU/EEA personal data is in scope',
      details: [
        'GDPR applies under Art. 3, including Art. 3(2) where a non-EU organization offers goods or services to, or monitors, people in the EU.',
        'Document the controller/processor role per processing activity; processors require Art. 28 contracts and subprocessor flow-down.',
        'Notify the supervisory authority within 72 hours of becoming aware of a breach (Art. 33); notify individuals without undue delay where there is high risk (Art. 34).',
        'An Art. 27 EU representative is required if you have no EU establishment but fall within Art. 3(2).',
      ],
    };
  }
  return {
    framework: 'GDPR',
    status: 'conditional',
    headline: 'No EU/EEA data subjects identified — selected voluntarily',
    details: [
      'Your profile does not show EU/EEA data subjects. You selected GDPR, so the plan keeps the core privacy controls.',
      'GDPR still applies if you offer goods or services to people in the EU or monitor their behavior, even with no EU entity or EU customers today.',
      'Keep these controls if enterprise customers contractually require GDPR alignment or you plan EU expansion.',
    ],
  };
}

function scopedControls(intake: Intake): ScopedControl[] {
  return CONTROL_LIBRARY.filter((control) =>
    intake.frameworks.some((framework) => (control.refs[framework]?.length ?? 0) > 0),
  ).map((control) => ({
    ...control,
    frameworks: intake.frameworks.filter((framework) => (control.refs[framework]?.length ?? 0) > 0),
    status: intake.practices[control.practice] ? 'in-place' : 'gap',
  }));
}

function weightFor(control: ScopedControl): number {
  return control.priority === 1 ? 3 : control.priority === 2 ? 2 : 1;
}

function buildRisks(intake: Intake, controls: ScopedControl[]): RiskItem[] {
  const sensitivityCount = ['phi', 'payment', 'biometric', 'children'].filter((d) =>
    intake.dataTypes.includes(d as never),
  ).length;
  const scaleBonus = intake.size === 'large' ? 1 : 0;

  return controls
    .filter((control) => control.status === 'gap')
    .map((control) => {
      const raw = SEVERITY_BASE[control.priority] + Math.min(2, sensitivityCount) + scaleBonus;
      const score = Math.min(9, raw);
      const severity: RiskItem['severity'] = score >= 8 ? 'critical' : score >= 5 ? 'high' : 'medium';
      return {
        id: `risk-${control.key}`,
        controlKey: control.key,
        title: control.title,
        frameworks: control.frameworks,
        severity,
        score,
        consequence: DOMAIN_CONSEQUENCE[control.domain] ?? 'Regulated-data protection is weaker than the selected framework expects.',
        mitigation: control.implementation[0],
      };
    })
    .sort((a, b) => b.score - a.score || a.title.localeCompare(b.title));
}

function buildRoadmap(intake: Intake, controls: ScopedControl[]): RoadmapPhase[] {
  const gaps = controls.filter((control) => control.status === 'gap');
  const phases: RoadmapPhase[] = [
    {
      window: 'Days 0–30',
      goal: 'Stop immediate exposure and establish the evidence base',
      items: gaps
        .filter((c) => c.priority === 1)
        .map((c) => ({ controlKey: c.key, title: c.title, refs: refsFor(c) })),
    },
    {
      window: 'Days 31–60',
      goal: 'Complete the control set an assessor will sample',
      items: gaps
        .filter((c) => c.priority === 2)
        .map((c) => ({ controlKey: c.key, title: c.title, refs: refsFor(c) })),
    },
    {
      window: 'Days 61–90',
      goal: 'Close residual gaps and run an internal readiness review',
      items: gaps
        .filter((c) => c.priority === 3)
        .map((c) => ({ controlKey: c.key, title: c.title, refs: refsFor(c) })),
    },
  ];
  return phases;
}

export function refsFor(control: ScopedControl): string {
  return control.frameworks
    .map((framework) => `${FRAMEWORK_META[framework].short} ${(control.refs[framework] ?? []).join(', ')}`)
    .join(' · ');
}

export function generateAssessment(intake: Intake): Assessment {
  const frameworks = FRAMEWORK_ORDER.filter((f) => intake.frameworks.includes(f));
  const controls = scopedControls({ ...intake, frameworks });
  const risks = buildRisks(intake, controls);

  let weightMet = 0;
  let weightTotal = 0;
  controls.forEach((control) => {
    const weight = weightFor(control);
    weightTotal += weight;
    if (control.status === 'in-place') weightMet += weight;
  });

  const frameworkScores = frameworks.map((framework) => {
    const scoped = controls.filter((control) => control.frameworks.includes(framework));
    let met = 0;
    let total = 0;
    scoped.forEach((control) => {
      const weight = weightFor(control);
      total += weight;
      if (control.status === 'in-place') met += weight;
    });
    return {
      framework,
      score: total === 0 ? 0 : Math.round((met / total) * 100),
      controls: scoped.length,
      gaps: scoped.filter((control) => control.status === 'gap').length,
    };
  });

  return {
    generatedAt: new Date().toISOString(),
    frameworks,
    controls,
    scope: [hipaaFinding({ ...intake, frameworks }), soc2Finding({ ...intake, frameworks }), gdprFinding({ ...intake, frameworks })],
    risks,
    roadmap: buildRoadmap(intake, controls),
    score: weightTotal === 0 ? 0 : Math.round((weightMet / weightTotal) * 100),
    weightMet,
    weightTotal,
    inPlace: controls.filter((control) => control.status === 'in-place').length,
    gaps: controls.filter((control) => control.status === 'gap').length,
    evidenceCount: controls.reduce((sum, control) => sum + control.evidence.length, 0),
    frameworkScores,
  };
}

export function toMarkdown(intake: Intake, assessment: Assessment): string {
  const name = intake.orgName.trim() || 'Your organization';
  const lines: string[] = [];
  const frameworks = assessment.frameworks.map((f) => FRAMEWORK_META[f].name).join(', ') || 'None';

  lines.push(`# Compliance Architecture — ${name}`);
  lines.push('');
  lines.push(`Generated ${new Date(assessment.generatedAt).toLocaleString()} by ARIA / Legion COS.`);
  lines.push('');
  lines.push(
    '> Readiness aid only. This is not a certification, audit opinion, or legal advice. HIPAA, SOC 2, and GDPR outcomes depend on an independent assessor, auditor, or supervisory authority.',
  );
  lines.push('');
  lines.push(`**Frameworks:** ${frameworks}`);
  lines.push(
    `**Readiness:** ${assessment.score}% (${assessment.inPlace} evidenced / ${assessment.controls.length} applicable controls)`,
  );
  lines.push(
    `**Profile:** ${INDUSTRY_LABEL[intake.industry]} · ${SIZE_LABEL[intake.size]} · ${intake.deployment} hosting · data: ${
      intake.dataTypes.length ? intake.dataTypes.join(', ') : 'none declared'
    }`,
  );
  if (intake.scope.trim()) {
    lines.push('');
    lines.push(`**Stated scope:** ${intake.scope.trim()}`);
  }
  lines.push('');

  lines.push('## Scope determination');
  lines.push('');
  assessment.scope.forEach((finding) => {
    lines.push(`### ${FRAMEWORK_META[finding.framework].short} — ${finding.headline}`);
    lines.push('');
    finding.details.forEach((detail) => lines.push(`- ${detail}`));
    lines.push('');
  });

  if (assessment.risks.length) {
    lines.push('## Prioritized gaps');
    lines.push('');
    lines.push('| Severity | Score | Control | Framework references |');
    lines.push('| --- | --- | --- | --- |');
    assessment.risks.forEach((risk) => {
      lines.push(`| ${risk.severity} | ${risk.score}/9 | ${risk.title} | ${risk.frameworks.map((f) => FRAMEWORK_META[f].short).join(', ')} |`);
    });
    lines.push('');
  }

  lines.push('## Control plan');
  lines.push('');
  assessment.frameworks.forEach((framework) => {
    const scoped = assessment.controls.filter((control) => control.frameworks.includes(framework));
    if (!scoped.length) return;
    lines.push(`### ${FRAMEWORK_META[framework].name}`);
    lines.push('');
    scoped.forEach((control) => {
      lines.push(`#### ${control.title} — ${control.status === 'in-place' ? 'IN PLACE' : 'GAP'}`);
      lines.push('');
      lines.push(`*${PRIORITY_LABEL[control.priority]}*`);
      lines.push('');
      lines.push(`- **Objective:** ${control.objective}`);
      lines.push(`- **References:** ${(control.refs[framework] ?? []).join(', ')}`);
      control.implementation.forEach((step, index) => lines.push(`- **Step ${index + 1}:** ${step}`));
      lines.push(`- **Evidence:** ${control.evidence.join('; ')}`);
      lines.push('');
    });
  });

  lines.push('## 90-day roadmap');
  lines.push('');
  assessment.roadmap.forEach((phase) => {
    lines.push(`### ${phase.window} — ${phase.goal}`);
    lines.push('');
    if (!phase.items.length) {
      lines.push('- No open items in this phase.');
    } else {
      phase.items.forEach((item) => lines.push(`- [ ] ${item.title} (${item.refs})`));
    }
    lines.push('');
  });

  lines.push('## Evidence checklist');
  lines.push('');
  assessment.controls.forEach((control) => {
    if (control.status === 'in-place') return;
    lines.push(`- [ ] **${control.title}** — ${control.evidence.join('; ')}`);
  });
  lines.push('');
  lines.push('---');
  lines.push('');
  lines.push('Generated by ARIA · Legion COS Cybersecurity System Generator.');
  return lines.join('\n');
}

export function normalizeIntake(value: unknown): Intake {
  if (!value || typeof value !== 'object') return { ...DEFAULT_INTAKE, practices: { ...DEFAULT_INTAKE.practices } };
  const candidate = value as Partial<Intake>;
  const practices = { ...DEFAULT_INTAKE.practices };
  if (candidate.practices && typeof candidate.practices === 'object') {
    (Object.keys(practices) as PracticeKey[]).forEach((key) => {
      practices[key] = Boolean((candidate.practices as Record<string, unknown>)[key]);
    });
  }
  const frameworks = Array.isArray(candidate.frameworks)
    ? FRAMEWORK_ORDER.filter((f) => candidate.frameworks?.includes(f))
    : DEFAULT_INTAKE.frameworks;
  return {
    orgName: typeof candidate.orgName === 'string' ? candidate.orgName : '',
    scope: typeof candidate.scope === 'string' ? candidate.scope : '',
    industry: (candidate.industry as Intake['industry']) ?? DEFAULT_INTAKE.industry,
    size: (candidate.size as Intake['size']) ?? DEFAULT_INTAKE.size,
    deployment: (candidate.deployment as Intake['deployment']) ?? DEFAULT_INTAKE.deployment,
    dataTypes: Array.isArray(candidate.dataTypes)
      ? (candidate.dataTypes.filter((d) =>
          ['phi', 'pii', 'payment', 'biometric', 'children', 'secrets'].includes(d),
        ) as Intake['dataTypes'])
      : [...DEFAULT_INTAKE.dataTypes],
    euDataSubjects: Boolean(candidate.euDataSubjects),
    hipaaRole: (candidate.hipaaRole as Intake['hipaaRole']) ?? DEFAULT_INTAKE.hipaaRole,
    frameworks: frameworks.length ? frameworks : DEFAULT_INTAKE.frameworks,
    practices,
  };
}
