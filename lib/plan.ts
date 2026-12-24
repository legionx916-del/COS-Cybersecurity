// The orchestration engine: brief -> workstreams -> best builder per task ->
// handoff packets -> launch checklist. Deterministic on purpose: no API keys,
// no vendor integrations, same plan every time for the same brief.

import { BUILDERS, Builder, CapKey, CAP_META } from './builders';

export type AppType = 'web' | 'mobile' | 'saas' | 'internal' | 'marketplace' | 'content';
export type Stage = 'prototype' | 'mvp' | 'production';
export type Skill = 'nontechnical' | 'semi' | 'engineering';
export type Budget = 'lean' | 'standard' | 'generous';
export type Timeline = 'asap' | 'weeks' | 'flexible';
export type Feature = 'auth' | 'payments' | 'ai' | 'mobile' | 'realtime' | 'admin' | 'uploads' | 'integrations';

export type Phase = 'Plan' | 'Design' | 'Build' | 'Harden' | 'Launch';

export const PHASES: Phase[] = ['Plan', 'Design', 'Build', 'Harden', 'Launch'];

export const FEATURE_META: { id: Feature; label: string; hint: string }[] = [
  { id: 'auth', label: 'Accounts & roles', hint: 'Sign-up, sessions, permissions' },
  { id: 'payments', label: 'Payments', hint: 'Plans, checkout, entitlements' },
  { id: 'ai', label: 'AI features', hint: 'Prompts, model calls, guardrails' },
  { id: 'mobile', label: 'Mobile app', hint: 'iOS / Android build' },
  { id: 'realtime', label: 'Realtime', hint: 'Live updates, presence, chat' },
  { id: 'admin', label: 'Admin / ops', hint: 'Back office and support tooling' },
  { id: 'uploads', label: 'Files & uploads', hint: 'Storage, previews, limits' },
  { id: 'integrations', label: 'Third-party APIs', hint: 'Calendar, SMS, CRM, webhooks' },
];

export interface Brief {
  name: string;
  oneLiner: string;
  description: string;
  appType: AppType;
  stage: Stage;
  skill: Skill;
  budget: Budget;
  timeline: Timeline;
  ownCode: boolean;
  features: Feature[];
  integrations: string;
}

export const EXAMPLE_BRIEF: Brief = {
  name: 'ShiftPilot',
  oneLiner: 'Scheduling and invoicing for small service teams',
  description:
    'A SaaS for cleaning and landscaping crews: schedule jobs, assign staff, invoice clients, take card payments, and generate AI shift summaries. Web app for the office, mobile app for field staff.',
  appType: 'saas',
  stage: 'mvp',
  skill: 'semi',
  budget: 'standard',
  timeline: 'weeks',
  ownCode: true,
  features: ['auth', 'payments', 'ai', 'mobile', 'admin', 'integrations'],
  integrations: 'Stripe, Google Calendar, Twilio SMS',
};

export const EMPTY_BRIEF: Brief = {
  name: '',
  oneLiner: '',
  description: '',
  appType: 'web',
  stage: 'mvp',
  skill: 'semi',
  budget: 'standard',
  timeline: 'weeks',
  ownCode: true,
  features: ['auth'],
  integrations: '',
};

interface WorkstreamDef {
  id: string;
  phase: Phase;
  role: string;
  title: string;
  purpose: string;
  deliverable: string;
  weights: Partial<Record<CapKey, number>>;
  dod: string[];
  applies: (b: Brief) => boolean;
}

const has = (b: Brief, f: Feature) => b.features.includes(f);

export const WORKSTREAMS: WorkstreamDef[] = [
  {
    id: 'discovery',
    phase: 'Plan',
    role: 'Architect',
    title: 'Lock the spec, scope and success metrics',
    purpose:
      'Turn the idea into a build-ready spec: user stories, page list, data model sketch, non-goals, and what "done" means for v1. Every later builder reads this file first.',
    deliverable: 'SPEC.md — scope, user stories, screen list, data model, non-goals, launch metrics.',
    weights: { spec: 5, fullstack: 1 },
    dod: [
      'Every v1 screen has a user story and acceptance criteria.',
      'Core entities and relationships are named and agreed.',
      'Non-goals and cut lines are written down.',
      'Launch metric and target date are explicit.',
    ],
    applies: () => true,
  },
  {
    id: 'design',
    phase: 'Design',
    role: 'Designer',
    title: 'Set the design system and the four screens that matter',
    purpose:
      'Fix type, colour, spacing and component rules before parallel work starts, then produce the screens every builder will copy: onboarding, the core action, billing, and the empty/error states.',
    deliverable: 'Design tokens + hi-fi screens for onboarding, core action, billing and edge states.',
    weights: { design: 5, speed: 2, ownership: 1 },
    dod: [
      'Tokens exist as CSS variables or a theme file in the repo.',
      'Core flow has empty, loading and error states designed.',
      'Contrast and focus states checked for accessibility.',
    ],
    applies: () => true,
  },
  {
    id: 'scaffold',
    phase: 'Build',
    role: 'Builder',
    title: 'Build the app shell and one real end-to-end journey',
    purpose:
      'Stand up the project, navigation, auth boundary and one complete user journey against real data. This is the skeleton every later workstream hangs off, so it gets the fastest tool that still produces a repo.',
    deliverable: 'A deployed preview where a new user can sign up and complete the core action.',
    weights: { fullstack: 5, speed: 3, design: 1 },
    dod: [
      'The core journey works against a real database, not mocks.',
      'Preview URL is shareable and seeded with demo data.',
      'README has run instructions and the branch name.',
    ],
    applies: () => true,
  },
  {
    id: 'data',
    phase: 'Build',
    role: 'Backend',
    title: 'Model data, auth and permissions properly',
    purpose:
      'Schema, roles, row-level rules and session handling — the part that is expensive to retrofit. Do it once, document it, and freeze it before parallel builders touch the app.',
    deliverable: 'Versioned schema + auth flows + a role matrix, written into CONTRACTS.md.',
    weights: { backend: 5, hardening: 2, fullstack: 1 },
    dod: [
      'Role matrix is documented and enforced server-side.',
      'Migrations are versioned and reversible.',
      'Sign-up, sign-in, reset and sign-out all tested.',
      'Storage and file ownership rules defined if files are used.',
    ],
    applies: () => true,
  },
  {
    id: 'payments',
    phase: 'Build',
    role: 'Billing',
    title: 'Wire billing, plans and entitlements',
    purpose:
      'Checkout, webhooks, plan state and entitlement gates. Money code gets a second pair of eyes from a coding agent that specialises in review, not the builder that wrote it.',
    deliverable: 'Test-mode checkout that upgrades an account, plus a documented entitlement map.',
    weights: { backend: 4, integrations: 4, hardening: 1 },
    dod: [
      'A test-mode purchase upgrades the account automatically.',
      'Entitlements are checked server-side, never in the UI.',
      'Failed payments, refunds and cancellation are handled.',
      'Webhook signatures are verified and idempotent.',
    ],
    applies: (b) => has(b, 'payments'),
  },
  {
    id: 'ai',
    phase: 'Build',
    role: 'AI engineer',
    title: 'Add AI features with cost and safety guardrails',
    purpose:
      'Keep prompts and model choice server-side, cap spend per user, and make failure boring. Most AI feature incidents are cost or timeout incidents, not model-quality ones.',
    deliverable: 'Server-side AI endpoints + rate limits + spend cap + eval notes.',
    weights: { ai: 5, backend: 2, integrations: 2 },
    dod: [
      'Prompts and model choices live server-side.',
      'Per-user rate limit and monthly spend cap exist.',
      'Timeouts and provider errors return a usable fallback.',
      'Outputs are validated before they touch the database.',
    ],
    applies: (b) => has(b, 'ai'),
  },
  {
    id: 'realtime',
    phase: 'Build',
    role: 'Platform',
    title: 'Add the realtime layer',
    purpose:
      'Presence, subscriptions and conflict handling. Real-time is where handoffs break: define who owns the socket, what is authoritative, and how a reconnect reconciles missed updates.',
    deliverable: 'Documented realtime channel + server-authoritative writes + reconnect handling.',
    weights: { backend: 4, integrations: 2, hardening: 2 },
    dod: [
      'Server state is authoritative; clients send intents, not truth.',
      'Reconnect reloads a snapshot and reconciles revisions.',
      'Throttling replaces heartbeat-style chatter.',
    ],
    applies: (b) => has(b, 'realtime'),
  },
  {
    id: 'mobile',
    phase: 'Build',
    role: 'Mobile',
    title: 'Ship the mobile build',
    purpose:
      'Get an installable build onto real devices early. Pick the tool by whether you need native output or a wrapper, not by which builder you already like.',
    deliverable: 'TestFlight and Play internal-track builds from the same project.',
    weights: { mobile: 5, design: 2, deploy: 1 },
    dod: [
      'Build installs on a physical iOS and Android device.',
      'Push notifications and deep links handled.',
      'Store listing, privacy labels and screenshots drafted.',
    ],
    applies: (b) => has(b, 'mobile') || b.appType === 'mobile',
  },
  {
    id: 'integrations',
    phase: 'Build',
    role: 'Integrations',
    title: 'Connect the outside systems',
    purpose:
      'Each integration gets an owner, scopes, a failure path and a fake for tests. Webhooks are verified; retries are idempotent. Secrets never enter a prompt or the repo.',
    deliverable: 'Working integrations with a failure matrix and sandbox fixtures.',
    weights: { integrations: 5, backend: 3, hardening: 1 },
    dod: [
      'Every integration has documented scopes and an owner.',
      'Webhooks are verified, retried and idempotent.',
      'Secrets live in env/vault, never in code or prompts.',
      'A provider outage degrades gracefully.',
    ],
    applies: (b) => has(b, 'integrations') || b.integrations.trim().length > 0,
  },
  {
    id: 'admin',
    phase: 'Build',
    role: 'Back office',
    title: 'Build the ops back office',
    purpose:
      'Give support a way to look up a user, fix the top three tickets and see what happened — without a developer. Admin actions are logged and reversible.',
    deliverable: 'Admin screens + audit log + the top three support actions self-served.',
    weights: { fullstack: 4, backend: 3, speed: 2 },
    dod: [
      'Support can resolve the top three tickets without engineering.',
      'Every admin action is audit-logged.',
      'Destructive actions require confirmation and can be undone.',
    ],
    applies: (b) => has(b, 'admin'),
  },
  {
    id: 'harden',
    phase: 'Harden',
    role: 'Reviewer',
    title: 'Harden: tests, security and performance',
    purpose:
      'Fresh eyes from a different vendor than the one that wrote the code. Review the diff, test auth and money paths, fix the security basics, and measure the slow routes.',
    deliverable: 'Tests for critical paths + security checklist + a short risk register.',
    weights: { hardening: 5, backend: 2, ownership: 2 },
    dod: [
      'Auth, payments and data boundaries have automated tests.',
      'Secrets, CORS, rate limits and input validation reviewed.',
      'Slow routes measured; the worst one has a fix or a ticket.',
      'No unexplained TODOs: every risk has an owner.',
    ],
    applies: () => true,
  },
  {
    id: 'deploy',
    phase: 'Launch',
    role: 'Release engineer',
    title: 'Deploy, monitor and launch',
    purpose:
      'Production hosting, domain, env vars, backups, alerts and a rollback path — then the launch itself. A launch checklist is cheaper than an incident channel.',
    deliverable: 'Live production URL with monitoring, backups and a one-page runbook.',
    weights: { deploy: 5, hardening: 2, ownership: 1 },
    dod: [
      'Custom domain and HTTPS are live.',
      'Error tracking, uptime alert and cost alert configured.',
      'A backup restore has been tested once.',
      'Rollback takes under five minutes.',
    ],
    applies: () => true,
  },
  {
    id: 'growth',
    phase: 'Launch',
    role: 'Growth',
    title: 'Landing page and launch assets',
    purpose:
      'A page that states the problem, the proof and one call to action, plus the demo and launch post. Reuse the design tokens so it does not drift from the product.',
    deliverable: 'Landing page + demo recording + launch post + support inbox.',
    weights: { design: 3, speed: 3, deploy: 1, fullstack: 1 },
    dod: [
      'Page states problem, proof and one CTA above the fold.',
      'Sign-up conversion and traffic are tracked.',
      'Demo and launch post are ready, support inbox is monitored.',
    ],
    applies: (b) => b.stage !== 'prototype',
  },
];

export interface Pick {
  builder: Builder;
  pct: number;
}

export interface WorkstreamPlan {
  id: string;
  phase: Phase;
  role: string;
  title: string;
  purpose: string;
  deliverable: string;
  dod: string[];
  dependsOn: string[];
  wave: number;
  primary: Pick;
  backup: Pick;
  alternatives: Pick[];
  why: string;
}

export interface CrewMember {
  builder: Builder;
  role: string;
  count: number;
}

export interface Plan {
  workstreams: WorkstreamPlan[];
  crew: CrewMember[];
  monthlyFrom: number;
  warnings: string[];
  averageFit: number;
}

const clamp = (n: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, n));

function capModifier(cap: CapKey, b: Brief): number {
  let m = 0;
  if (b.skill === 'nontechnical') {
    if (cap === 'fullstack' || cap === 'speed' || cap === 'deploy') m += 1;
    if (cap === 'ownership') m -= 0.5;
  }
  if (b.skill === 'engineering' && (cap === 'hardening' || cap === 'ownership' || cap === 'backend')) m += 0.8;
  if (b.budget === 'lean' && cap === 'value') m += 1.5;
  if (b.budget === 'generous' && cap === 'hardening') m += 0.5;
  if (b.timeline === 'asap' && (cap === 'speed' || cap === 'deploy')) m += 1;
  if (b.stage === 'prototype' && cap === 'speed') m += 1;
  if (b.stage === 'production' && (cap === 'hardening' || cap === 'ownership')) m += 1.5;
  if (b.ownCode && cap === 'ownership') m += 2;
  return m;
}

function rankBuilders(def: WorkstreamDef, brief: Brief, usage: Record<string, number>): Pick[] {
  const entries = Object.entries(def.weights) as [CapKey, number][];
  return BUILDERS.map((builder) => {
    let gained = 0;
    let total = 0;
    for (const [cap, weight] of entries) {
      const value = clamp(builder.caps[cap] + capModifier(cap, brief), 1, 5);
      gained += value * weight;
      total += 5 * weight;
    }
    let pct = total > 0 ? gained / total : 0;
    pct -= Math.min(0.09, (usage[builder.id] || 0) * 0.035);
    return { builder, pct: Math.round(clamp(pct, 0, 1) * 100) };
  }).sort((a, b) => b.pct - a.pct);
}

// Dependency edges decide which tasks can run at the same time.
const DEPS: Record<string, string[]> = {
  discovery: [],
  design: ['discovery'],
  data: ['discovery'],
  scaffold: ['design', 'data'],
  payments: ['scaffold', 'data'],
  ai: ['scaffold'],
  realtime: ['scaffold'],
  mobile: ['scaffold', 'design'],
  integrations: ['scaffold'],
  admin: ['scaffold', 'data'],
  harden: ['scaffold', 'data'],
  deploy: ['harden'],
  growth: ['design'],
};

export function buildPlan(brief: Brief): Plan {
  const active = WORKSTREAMS.filter((w) => w.applies(brief));
  const usage: Record<string, number> = {};
  const workstreams: WorkstreamPlan[] = active.map((def) => {
    const ranked = rankBuilders(def, brief, usage);
    const primary = ranked[0];
    const backup = ranked[1];
    usage[primary.builder.id] = (usage[primary.builder.id] || 0) + 1;

    const topCaps = (Object.entries(def.weights) as [CapKey, number][])
      .sort((a, b) => b[1] - a[1])
      .slice(0, 2)
      .map(([cap]) => CAP_META[cap].label);

    let why = `Best fit for ${topCaps.join(' + ')} on this brief (${primary.pct}% match).`;
    if (primary.builder.watchouts[0]) why += ` Watch: ${primary.builder.watchouts[0]}.`;
    if (brief.ownCode) why += ` Exit path: ${primary.builder.handoff}.`;

    return {
      ...def,
      dependsOn: DEPS[def.id] ?? [],
      wave: 1,
      primary,
      backup,
      alternatives: ranked.slice(0, 4),
      why,
    };
  });

  const waveCache: Record<string, number> = {};
  const waveOf = (id: string): number => {
    if (waveCache[id]) return waveCache[id];
    const ws = workstreams.find((w) => w.id === id);
    if (!ws) return 0;
    const deps = ws.dependsOn.filter((d) => workstreams.some((w) => w.id === d));
    const wave = deps.length ? 1 + Math.max(...deps.map(waveOf)) : 1;
    waveCache[id] = wave;
    return wave;
  };
  workstreams.forEach((ws) => {
    ws.wave = waveOf(ws.id);
  });

  const crewMap: Record<string, CrewMember> = {};
  for (const ws of workstreams) {
    const id = ws.primary.builder.id;
    if (!crewMap[id]) crewMap[id] = { builder: ws.primary.builder, role: ws.role, count: 0 };
    crewMap[id].count += 1;
  }
  const crew = Object.values(crewMap).sort((a, b) => b.count - a.count);
  const monthlyFrom = crew.reduce((sum, m) => sum + m.builder.entryMonthly, 0);
  const averageFit = workstreams.length
    ? Math.round(workstreams.reduce((sum, w) => sum + w.primary.pct, 0) / workstreams.length)
    : 0;

  const warnings: string[] = [];
  const noExit = crew.filter((m) => m.builder.caps.ownership <= 2);
  if (brief.ownCode && noExit.length) {
    warnings.push(
      `${noExit.map((m) => m.builder.name).join(', ')} cannot hand you a runnable codebase. Any work led there will need rebuilding if you migrate.`,
    );
  }
  if (crew.length > 5) {
    warnings.push(
      `This plan spans ${crew.length} paid tools (~$${monthlyFrom}/mo at entry before credits). Four or fewer is usually cheaper and loses less context.`,
    );
  } else if (brief.budget === 'lean' && monthlyFrom > 100) {
    warnings.push(`Entry plans add up to ~$${monthlyFrom}/mo before usage credits — tight for a lean budget.`);
  }
  if (has(brief, 'mobile')) {
    const mobileWs = workstreams.find((w) => w.id === 'mobile');
    if (mobileWs && mobileWs.primary.builder.caps.mobile < 4) {
      warnings.push(
        `${mobileWs.primary.builder.name} is web-first; the mobile workstream will produce a wrapper rather than a native app.`,
      );
    }
  }
  if (brief.skill === 'nontechnical' && crew.some((m) => m.builder.kind === 'Agent workspace')) {
    warnings.push(
      'This plan includes a terminal/IDE agent. Budget for a developer (or pair closely) for that workstream.',
    );
  }

  return { workstreams, crew, monthlyFrom, warnings, averageFit };
}

/* ------------------------------ handoffs ------------------------------ */

export const OPERATING_PROTOCOL = [
  'One source of truth: a Git repo with SPEC.md, CONTRACTS.md and DECISIONS.md. If it is not committed, it did not happen.',
  'One builder per workstream. Never let two agents edit the same files at the same time.',
  'Freeze interfaces before parallel work: schema, API shapes and design tokens are contracts.',
  'Every session starts with a handoff packet and ends with a changelog entry. No context lives only in a chat.',
  'Merge gates: build passes, tests pass, lint passes, and a different vendor reviews the diff.',
  'Secrets never enter a prompt, a screenshot or the repo. Use env vars and rotate after any exposure.',
  'Cap credits per tool. Builders bill differently (tokens, credits, actions) and surprise you mid-sprint.',
  'Measure what each builder produced: merged PRs, rework hours, credits spent. Keep the ones that earn their seat.',
];

export function handoffMarkdown(brief: Brief, ws: WorkstreamPlan): string {
  const features = brief.features.length ? brief.features.join(', ') : 'none listed';
  return `# Handoff — ${brief.name || 'Untitled project'} / ${ws.title}

**Prepared:** ${new Date().toISOString().slice(0, 10)}
**Workstream:** \`${ws.id}\` (${ws.phase})
**Role:** ${ws.role}

## Who should do this

- **Primary:** ${ws.primary.builder.name} — ${ws.primary.pct}% fit. ${ws.primary.builder.entry}
- **Backup:** ${ws.backup.builder.name} — ${ws.backup.pct}% fit
- **Why this pick:** ${ws.why}

## Project context (read before building)

- **Product:** ${brief.name || 'Untitled'} — ${brief.oneLiner || 'no one-liner yet'}
- **What it is:** ${brief.description || '—'}
- **Type:** ${brief.appType} · **Stage:** ${brief.stage} · **Target:** ${brief.timeline}
- **Builder profile:** ${brief.skill} · **Budget:** ${brief.budget} · **Must own code:** ${brief.ownCode ? 'yes' : 'no'}
- **Features in scope:** ${features}
- **Integrations:** ${brief.integrations || 'none listed'}

## Your job

${ws.purpose}

**Deliverable:** ${ws.deliverable}

**Definition of done**
${ws.dod.map((d) => `- [ ] ${d}`).join('\n')}

## Guardrails

- The repo is the source of truth. Work on branch \`builder/${ws.id}\` and open a PR; do not push to main.
- Read \`SPEC.md\`, \`CONTRACTS.md\` and \`DECISIONS.md\` first. Do not change a contract without updating \`DECISIONS.md\`.
- Stay inside this workstream's diff. If you find adjacent problems, log them in \`BACKLOG.md\`.
- No secrets in chat, code, screenshots or commits. Use \`.env.example\` for names only.
- No new dependency without a one-line justification in the PR.
- Keep the build green. A broken main is worse than an unfinished feature.

## Hand back (required)

1. Push the branch (or export the project) and link the commit or zip.
2. Fill in \`CHANGELOG.md\`: what changed, what you ran, what still fails.
3. List changed files and the exact command to run the app.
4. Flag every open question and every assumption the next builder must not break.
5. Mark each definition-of-done item done or blocked — no silent partials.
`;
}

export function planMarkdown(
  brief: Brief,
  plan: Plan,
  checks: { id: string; title: string; checked: boolean; owner: string }[],
): string {
  const crew = plan.crew
    .map((m) => `- **${m.builder.name}** — ${m.role}${m.count > 1 ? ` + ${m.count - 1} more workstream(s)` : ''} · ${m.builder.entry}`)
    .join('\n');

  const streams = plan.workstreams
    .map(
      (ws) => `### ${ws.phase} · ${ws.title}
- **Wave:** ${ws.wave} — same-wave tasks can run in parallel
- **Lead:** ${ws.primary.builder.name} (${ws.primary.pct}% fit) · **Backup:** ${ws.backup.builder.name}
- **Deliverable:** ${ws.deliverable}
- **Why:** ${ws.why}
${ws.dod.map((d) => `- [ ] ${d}`).join('\n')}`,
    )
    .join('\n\n');

  const launch = checks.map((c) => `- [${c.checked ? 'x' : ' '}] ${c.title} — ${c.owner}`).join('\n');

  return `# ${brief.name || 'Untitled project'} — build & launch plan

${brief.oneLiner}

${brief.description}

**Type:** ${brief.appType} · **Stage:** ${brief.stage} · **Timeline:** ${brief.timeline}
**Builder profile:** ${brief.skill} · **Budget:** ${brief.budget} · **Must own code:** ${brief.ownCode ? 'yes' : 'no'}
**Features:** ${brief.features.join(', ') || 'none'}
**Integrations:** ${brief.integrations || 'none'}
**Entry subscriptions:** from ~$${plan.monthlyFrom}/mo across ${plan.crew.length} tools (excludes usage credits).

## Crew

${crew}

${plan.warnings.length ? `## Risks\n\n${plan.warnings.map((w) => `- ${w}`).join('\n')}\n` : ''}
## Workstreams

${streams}

## Operating protocol

${OPERATING_PROTOCOL.map((p, i) => `${i + 1}. ${p}`).join('\n')}

## Launch checklist

${launch}
`;
}

/* ------------------------------ launch ------------------------------ */

export interface ChecklistItem {
  id: string;
  phase: Phase;
  title: string;
  detail: string;
  owner: string;
}

export function launchChecklist(brief: Brief, plan: Plan): ChecklistItem[] {
  const owner = (id: string, fallback = 'You') => {
    const ws = plan.workstreams.find((w) => w.id === id);
    return ws ? ws.primary.builder.name : fallback;
  };
  const items: ChecklistItem[] = [
    { id: 'spec', phase: 'Plan', title: 'Spec and non-goals signed off', detail: 'SPEC.md exists and every v1 screen has acceptance criteria.', owner: owner('discovery') },
    { id: 'metrics', phase: 'Plan', title: 'Launch metric and date set', detail: 'One number that defines success for the first 30 days.', owner: 'You' },
    { id: 'budget', phase: 'Plan', title: 'Tool budget and credit caps agreed', detail: `Entry plans ≈ $${plan.monthlyFrom}/mo. Set per-tool caps before building.`, owner: 'You' },
    { id: 'tokens', phase: 'Design', title: 'Design tokens committed', detail: 'Colour, type and spacing live in the repo, not a screenshot.', owner: owner('design') },
    { id: 'states', phase: 'Design', title: 'Empty, loading and error states designed', detail: 'The unglamorous screens are where generated apps look unfinished.', owner: owner('design') },
    { id: 'a11y', phase: 'Design', title: 'Contrast and keyboard pass', detail: 'Focus states, labels and contrast on the core flow.', owner: owner('design') },
    { id: 'auth', phase: 'Build', title: 'Auth flows tested end to end', detail: 'Sign-up, sign-in, reset, sign-out, and a second account sees nothing of the first.', owner: owner('data') },
    { id: 'schema', phase: 'Build', title: 'Schema and permissions frozen', detail: 'Role matrix enforced server-side and documented in CONTRACTS.md.', owner: owner('data') },
    ...(has(brief, 'payments')
      ? [{ id: 'billing', phase: 'Build' as Phase, title: 'Billing live-mode verified', detail: 'One real transaction, one refund, one failed payment, entitlements correct.', owner: owner('payments') }]
      : []),
    ...(has(brief, 'ai')
      ? [{ id: 'ai-caps', phase: 'Build' as Phase, title: 'AI spend cap and fallback in place', detail: 'Per-user limit, timeout handling, and a graceful failure message.', owner: owner('ai') }]
      : []),
    ...(has(brief, 'mobile')
      ? [{ id: 'device', phase: 'Build' as Phase, title: 'Installed on a real iOS and Android device', detail: 'Not a simulator: notifications, deep links and offline tested.', owner: owner('mobile') }]
      : []),
    ...(brief.integrations.trim() || has(brief, 'integrations')
      ? [{ id: 'webhooks', phase: 'Build' as Phase, title: 'Webhooks verified and idempotent', detail: 'Bad signatures rejected; retries do not double-write.', owner: owner('integrations') }]
      : []),
    { id: 'tests', phase: 'Harden', title: 'Tests cover auth, money and data boundaries', detail: 'A different vendor reviews the diff than the one that wrote it.', owner: owner('harden') },
    { id: 'secrets', phase: 'Harden', title: 'Secret and dependency scan clean', detail: 'No keys in git history, no unexplained packages, env example up to date.', owner: owner('harden') },
    { id: 'limits', phase: 'Harden', title: 'Rate limits and input validation', detail: 'Public endpoints capped; uploads typed and size-limited.', owner: owner('harden') },
    { id: 'perf', phase: 'Harden', title: 'Slowest route measured', detail: 'Fix it or file it with a number attached.', owner: owner('harden') },
    { id: 'restore', phase: 'Harden', title: 'Backup restore tested once', detail: 'A backup you have never restored is a hope, not a backup.', owner: owner('deploy') },
    { id: 'domain', phase: 'Launch', title: 'Custom domain and HTTPS live', detail: 'Apex and www both resolve; no certificate warnings.', owner: owner('deploy') },
    { id: 'monitoring', phase: 'Launch', title: 'Errors, uptime and cost alerts on', detail: 'Someone gets paged before a customer tweets.', owner: owner('deploy') },
    { id: 'rollback', phase: 'Launch', title: 'Rollback rehearsed', detail: 'A one-page runbook and a deploy you can revert in under five minutes.', owner: owner('deploy') },
    { id: 'analytics', phase: 'Launch', title: 'Analytics and conversion tracked', detail: 'Sign-up, activation and the launch metric are instrumented.', owner: owner('growth') },
    { id: 'legal', phase: 'Launch', title: 'Privacy, terms and data handling published', detail: 'What you collect, where it lives, how a user deletes it.', owner: 'You' },
    { id: 'support', phase: 'Launch', title: 'Support inbox and status page ready', detail: 'A real address, an owner, and a first-response promise.', owner: 'You' },
    { id: 'assets', phase: 'Launch', title: 'Landing page, demo and launch post ready', detail: 'Problem, proof, one CTA — and a 60-second demo.', owner: owner('growth') },
  ];
  return items;
}

export function slugify(s: string): string {
  return (s || 'project').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
}
