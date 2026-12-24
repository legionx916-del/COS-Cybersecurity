// Builder registry: the roster the orchestrator reasons over.
// Pricing/positioning checked November 2026; plans and credits change often,
// so treat prices as "entry plan at time of writing" and confirm before buying.

export type CapKey =
  | 'spec'
  | 'design'
  | 'fullstack'
  | 'backend'
  | 'mobile'
  | 'integrations'
  | 'ai'
  | 'hardening'
  | 'deploy'
  | 'speed'
  | 'value'
  | 'ownership';

export const CAP_META: Record<CapKey, { label: string; short: string }> = {
  spec: { label: 'spec & architecture', short: 'SPEC' },
  design: { label: 'UI / UX design', short: 'UI' },
  fullstack: { label: 'end-to-end app build', short: 'BUILD' },
  backend: { label: 'data, auth & billing', short: 'DATA' },
  mobile: { label: 'mobile apps', short: 'MOBILE' },
  integrations: { label: 'integrations & automation', short: 'INTEGRATE' },
  ai: { label: 'AI features', short: 'AI' },
  hardening: { label: 'testing & security', short: 'HARDEN' },
  deploy: { label: 'deploy & ops', short: 'SHIP' },
  speed: { label: 'time to first version', short: 'SPEED' },
  value: { label: 'cost per useful build', short: 'VALUE' },
  ownership: { label: 'code ownership & exit', short: 'OWN' },
};

export type BuilderKind =
  | 'Managed app builder'
  | 'Code-gen builder'
  | 'Agent workspace'
  | 'Visual no-code'
  | 'Design-to-code';

export interface Builder {
  id: string;
  name: string;
  vendor: string;
  kind: BuilderKind;
  tagline: string;
  bestFor: string[];
  strengths: string[];
  watchouts: string[];
  free: string;
  entry: string;
  entryMonthly: number;
  billing: string;
  codeExport: string;
  mobile: string;
  backend: string;
  handoff: string;
  url: string;
  caps: Record<CapKey, number>;
}

export const BUILDERS: Builder[] = [
  {
    id: 'floot',
    name: 'Floot',
    vendor: 'Floot (Y Combinator)',
    kind: 'Managed app builder',
    tagline: 'Drive a full app platform from Claude, ChatGPT or Cursor over MCP.',
    bestFor: [
      'Full-stack web apps built from the AI chat you already pay for',
      'Projects that need Postgres, auth, storage, email and jobs',
      'Shipping one project to web, iOS and Android',
    ],
    strengths: [
      'Model tokens come from your Claude / ChatGPT / Cursor plan, not Floot credits',
      'Managed Postgres, sign-in, file storage, email and scheduled jobs',
      'Builds can be uploaded to TestFlight and Play internal track',
    ],
    watchouts: [
      'Daily build-action limits meter every tool call',
      'Newer platform, smaller ecosystem than Lovable or Bolt',
    ],
    free: '100 build actions/day, 5 projects',
    entry: 'Pro $25/mo',
    entryMonthly: 25,
    billing: 'Build actions + hosting usage',
    codeExport: 'Zip export with self-hosting guide (paid)',
    mobile: 'iOS + Android builds from the same project',
    backend: 'Managed Postgres, auth, storage, email, Stripe',
    handoff: 'MCP connection to your repo, or a zip export',
    url: 'https://floot.com',
    caps: {
      spec: 3, design: 3, fullstack: 4, backend: 4, mobile: 4, integrations: 4,
      ai: 3, hardening: 3, deploy: 4, speed: 4, value: 4, ownership: 4,
    },
  },
  {
    id: 'base44',
    name: 'Base44',
    vendor: 'Wix',
    kind: 'Managed app builder',
    tagline: 'All-in-one business apps with auth, data and hosting on one bill.',
    bestFor: [
      'Internal tools, client portals and ops dashboards',
      'Apps that need built-in users, roles and payments on day one',
      'Non-technical teams that want hosting included',
    ],
    strengths: [
      'Auth, user management, storage and analytics are built in',
      'Visual editor plus a code tab for point fixes',
      'Superagents automate workflows and integrations',
    ],
    watchouts: [
      'Exported code still relies on Base44 to run (no self-hosting)',
      'Message credits reset monthly instead of rolling over',
    ],
    free: '25 message credits/mo, up to 5 apps',
    entry: 'Starter $16–20/mo',
    entryMonthly: 20,
    billing: 'Message credits + integration credits',
    codeExport: 'GitHub sync / zip on Builder ($50/mo); runtime stays Base44',
    mobile: 'Web app; store files via a native wrapper',
    backend: 'Built-in data, auth, storage, payments',
    handoff: 'GitHub sync on Builder, otherwise a zip copy',
    url: 'https://base44.com',
    caps: {
      spec: 3, design: 3, fullstack: 5, backend: 4, mobile: 2, integrations: 4,
      ai: 3, hardening: 2, deploy: 5, speed: 5, value: 4, ownership: 2,
    },
  },
  {
    id: 'emergent',
    name: 'Emergent',
    vendor: 'Emergent',
    kind: 'Code-gen builder',
    tagline: 'Agent-led full-stack builds, including real React Native apps.',
    bestFor: [
      'Full-stack web and mobile products in one codebase',
      'Teams that want to walk away with their own repo',
      'Larger builds that need a big context window',
    ],
    strengths: [
      'React Native / Expo output, not a web wrapper',
      'GitHub integration and full code ownership',
      '1M-token context and custom agents on Pro',
    ],
    watchouts: [
      'Pro tier jumps to roughly $167–200/mo',
      'Agent can overreach if you hand it a vague prompt',
    ],
    free: '10 credits/mo',
    entry: 'Standard $17–20/mo',
    entryMonthly: 20,
    billing: 'Build credits',
    codeExport: 'Full code download + GitHub sync',
    mobile: 'React Native / Expo',
    backend: 'Built-in auth, database, payments',
    handoff: 'GitHub sync from Standard up',
    url: 'https://emergent.sh',
    caps: {
      spec: 4, design: 4, fullstack: 5, backend: 4, mobile: 5, integrations: 4,
      ai: 4, hardening: 4, deploy: 4, speed: 3, value: 4, ownership: 5,
    },
  },
  {
    id: 'bolt',
    name: 'Bolt.new',
    vendor: 'StackBlitz',
    kind: 'Code-gen builder',
    tagline: 'Browser full-stack builder with Bolt Cloud and a full project ZIP.',
    bestFor: [
      'Fast prototypes you can show the same afternoon',
      'Technical founders who want the actual files',
      'Expo-based mobile experiments',
    ],
    strengths: [
      'Fastest prompt-to-UI loop in the browser',
      'Downloadable project files, no platform runtime required',
      'Bolt Cloud for database, auth and hosting',
    ],
    watchouts: [
      'Token billing grows as your project grows',
      'Complex backend logic often needs cleanup by an agent',
    ],
    free: '1M tokens/mo (300K/day)',
    entry: 'Lite $9 / Pro $25/mo',
    entryMonthly: 9,
    billing: 'Tokens',
    codeExport: 'ZIP of the full project',
    mobile: 'Web + Expo',
    backend: 'Bolt Cloud or bring your own',
    handoff: 'Download the zip, push it to your repo',
    url: 'https://bolt.new',
    caps: {
      spec: 3, design: 4, fullstack: 4, backend: 3, mobile: 3, integrations: 3,
      ai: 3, hardening: 3, deploy: 4, speed: 5, value: 3, ownership: 4,
    },
  },
  {
    id: 'lovable',
    name: 'Lovable',
    vendor: 'Lovable',
    kind: 'Managed app builder',
    tagline: 'Polished React apps with a managed backend and Git sync.',
    bestFor: [
      'Consumer-facing React apps from a chat',
      'MVPs that need DB, auth and hosting immediately',
      'Design-sensitive products with a non-technical founder',
    ],
    strengths: [
      'Consistently strong-looking React output',
      'Lovable Cloud: database, auth, storage, functions',
      'Two-way GitHub sync and a security scan on publish',
    ],
    watchouts: [
      'Credits are pooled per workspace and burn fast',
      'React web only — no native mobile project',
    ],
    free: '5 credits/day (max 30/mo)',
    entry: 'Pro $21–25/mo',
    entryMonthly: 25,
    billing: 'Workspace credits',
    codeExport: 'GitHub sync on every plan',
    mobile: 'Responsive web only',
    backend: 'Lovable Cloud (Supabase-based)',
    handoff: 'Two-way GitHub sync',
    url: 'https://lovable.dev',
    caps: {
      spec: 3, design: 5, fullstack: 4, backend: 4, mobile: 2, integrations: 4,
      ai: 3, hardening: 3, deploy: 4, speed: 4, value: 3, ownership: 4,
    },
  },
  {
    id: 'replit',
    name: 'Replit',
    vendor: 'Replit',
    kind: 'Agent workspace',
    tagline: 'A full cloud workspace: agent, database, deployments and mobile.',
    bestFor: [
      'One environment from idea to deployed product',
      'Projects that need long-running agents and real hosting control',
      'Teaching a team to work in a shared cloud IDE',
    ],
    strengths: [
      'Workspace, database, auth, hosting and mobile in one place',
      'Agent runs commands, tests and fixes its own errors',
      'Deployments with custom domains and usage controls',
    ],
    watchouts: [
      'Usage-based billing is easy to underestimate',
      'Design polish trails design-first tools',
    ],
    free: 'Starter: daily agent credits',
    entry: 'Core $18–20/mo',
    entryMonthly: 20,
    billing: 'Usage credit',
    codeExport: 'Full repo, GitHub sync',
    mobile: 'Web + Expo',
    backend: 'Postgres, auth, object storage, deployments',
    handoff: 'GitHub or download the repo',
    url: 'https://replit.com',
    caps: {
      spec: 4, design: 2, fullstack: 4, backend: 4, mobile: 4, integrations: 4,
      ai: 4, hardening: 4, deploy: 5, speed: 3, value: 3, ownership: 5,
    },
  },
  {
    id: 'v0',
    name: 'v0',
    vendor: 'Vercel',
    kind: 'Design-to-code',
    tagline: 'Vercel-native React and Next.js UI generation.',
    bestFor: [
      'Marketing pages and polished dashboards on Next.js',
      'Teams already deploying on Vercel',
      'Component-level iteration with a design eye',
    ],
    strengths: [
      'Best-looking React / Next.js output in the category',
      'Deploys straight to Vercel with preview URLs',
      'Good at turning a screenshot or brief into components',
    ],
    watchouts: [
      'You assemble the backend, auth and database yourself',
      'Per-user pricing plus model usage',
    ],
    free: '$5 one-time credit, 7 messages/day',
    entry: 'Plus $30/user/mo',
    entryMonthly: 30,
    billing: 'Per user + model usage',
    codeExport: 'Code download / Vercel project',
    mobile: 'Responsive web only',
    backend: 'Bring your own (Supabase, Neon, …)',
    handoff: 'Copy code or connect the GitHub repo',
    url: 'https://v0.app',
    caps: {
      spec: 3, design: 5, fullstack: 3, backend: 2, mobile: 2, integrations: 3,
      ai: 3, hardening: 3, deploy: 5, speed: 4, value: 3, ownership: 3,
    },
  },
  {
    id: 'cursor',
    name: 'Cursor',
    vendor: 'Anysphere',
    kind: 'Agent workspace',
    tagline: 'AI editor with repo-wide agents, rules and cloud tasks.',
    bestFor: [
      'Refactoring and hardening an exported codebase',
      'Teams that live in an IDE and want control',
      'Test coverage, migrations and code review',
    ],
    strengths: [
      'Strong whole-repo edits and multi-file changes',
      'Rules files keep conventions stable across sessions',
      'Good at tests, migrations and reviewing a diff',
    ],
    watchouts: [
      'You still drive the work and review every change',
      'Frontier models are billed at API rates on some plans',
    ],
    free: 'Limited agent and chat',
    entry: 'Plus $8 / Premium $30/mo',
    entryMonthly: 8,
    billing: 'Weekly model pool',
    codeExport: 'It is your repo',
    mobile: 'Anything — code level',
    backend: 'Bring your own',
    handoff: 'Commit and push branches',
    url: 'https://cursor.com',
    caps: {
      spec: 4, design: 3, fullstack: 3, backend: 3, mobile: 2, integrations: 3,
      ai: 3, hardening: 5, deploy: 3, speed: 3, value: 4, ownership: 5,
    },
  },
  {
    id: 'claude-code',
    name: 'Claude Code',
    vendor: 'Anthropic',
    kind: 'Agent workspace',
    tagline: 'Terminal agent for careful, long-horizon engineering.',
    bestFor: [
      'Writing the spec, architecture and data contracts',
      'Security review and disciplined refactors',
      'Projects with a CLAUDE.md that encodes the rules',
    ],
    strengths: [
      'Deep repo understanding and patient multi-step work',
      'Excellent at specs, tests, migrations and reviews',
      'Project instructions keep behaviour consistent',
    ],
    watchouts: [
      'No hosted backend, auth or deploy target',
      'Usage windows are shared with your Claude chat',
    ],
    free: 'No free tier for Claude Code',
    entry: 'Claude Pro $17–20/mo',
    entryMonthly: 20,
    billing: 'Subscription usage limits',
    codeExport: 'It is your repo',
    mobile: 'Anything — code level',
    backend: 'Bring your own',
    handoff: 'Commit and push branches',
    url: 'https://claude.com/product/claude-code',
    caps: {
      spec: 5, design: 3, fullstack: 3, backend: 4, mobile: 3, integrations: 3,
      ai: 3, hardening: 5, deploy: 3, speed: 3, value: 4, ownership: 5,
    },
  },
  {
    id: 'codex',
    name: 'Codex',
    vendor: 'OpenAI',
    kind: 'Agent workspace',
    tagline: 'OpenAI coding agent across CLI, IDE, app and cloud tasks.',
    bestFor: [
      'Well-scoped tickets you can run in parallel',
      'Cheap second-opinion reviews on a diff',
      'Teams already on ChatGPT Plus',
    ],
    strengths: [
      'Fast, parallel task execution',
      'Cloud tasks for scoped jobs away from your laptop',
      'Low entry cost through ChatGPT plans',
    ],
    watchouts: [
      'Less design and frontend polish',
      'Needs precisely scoped issues to do its best work',
    ],
    free: 'Limited access on Free and Go',
    entry: 'ChatGPT Plus $20/mo',
    entryMonthly: 20,
    billing: 'ChatGPT plan limits',
    codeExport: 'It is your repo',
    mobile: 'Anything — code level',
    backend: 'Bring your own',
    handoff: 'Branches and pull requests',
    url: 'https://openai.com/codex',
    caps: {
      spec: 4, design: 2, fullstack: 3, backend: 3, mobile: 2, integrations: 3,
      ai: 3, hardening: 4, deploy: 3, speed: 4, value: 5, ownership: 5,
    },
  },
  {
    id: 'ai-studio',
    name: 'Google AI Studio',
    vendor: 'Google',
    kind: 'Code-gen builder',
    tagline: 'Free Gemini-powered full-stack prototyping with real deploys.',
    bestFor: [
      'Zero-budget prototypes and internal demos',
      'AI-heavy experiments on Gemini models',
      'Testing an idea before paying for a builder',
    ],
    strengths: [
      'Free tier with actual deployment',
      'Gemini models built into the build flow',
      'Good for prompt-heavy, AI-first prototypes',
    ],
    watchouts: [
      'Fewer guardrails and less polish than paid builders',
      'Limited mobile story',
    ],
    free: 'Free tier',
    entry: '$0 + usage',
    entryMonthly: 0,
    billing: 'Usage-based beyond free tier',
    codeExport: 'Download code / GitHub',
    mobile: 'Responsive web',
    backend: 'Firebase / Google Cloud, bring your own',
    handoff: 'Download the project',
    url: 'https://aistudio.google.com',
    caps: {
      spec: 3, design: 3, fullstack: 3, backend: 3, mobile: 2, integrations: 3,
      ai: 4, hardening: 2, deploy: 3, speed: 4, value: 5, ownership: 3,
    },
  },
  {
    id: 'copilot',
    name: 'GitHub Copilot',
    vendor: 'GitHub',
    kind: 'Agent workspace',
    tagline: 'In-editor agent and PR review inside your existing workflow.',
    bestFor: [
      'Cheap day-to-day coding help',
      'PR reviews and small scoped fixes',
      'Teams standardised on GitHub',
    ],
    strengths: [
      'Lowest entry price of the coding agents',
      'Works in VS Code, JetBrains, GitHub and the CLI',
      'Good inline completions and PR review',
    ],
    watchouts: [
      'Not a full app builder',
      'Weak at greenfield UX and architecture',
    ],
    free: 'Limited completions and agent use',
    entry: 'Pro $10/mo',
    entryMonthly: 10,
    billing: 'AI credits',
    codeExport: 'Your repo',
    mobile: 'Code level',
    backend: 'Bring your own',
    handoff: 'Branches and pull requests',
    url: 'https://github.com/features/copilot',
    caps: {
      spec: 2, design: 2, fullstack: 2, backend: 2, mobile: 2, integrations: 2,
      ai: 2, hardening: 4, deploy: 2, speed: 3, value: 5, ownership: 5,
    },
  },
  {
    id: 'bubble',
    name: 'Bubble',
    vendor: 'Bubble',
    kind: 'Visual no-code',
    tagline: 'Visual control over complex web apps, marketplaces and portals.',
    bestFor: [
      'Marketplaces with unusual rules logic',
      'Apps that need a precise visual editor',
      'Teams that will not maintain code',
    ],
    strengths: [
      'Fine-grained control over layout and workflows',
      'Powerful API connector and plugin ecosystem',
      'Mature platform with a large community',
    ],
    watchouts: [
      'No code export — rebuilding elsewhere is a full rewrite',
      'Learning curve and workload-unit billing',
    ],
    free: 'Free plan',
    entry: 'Starter $32/mo',
    entryMonthly: 32,
    billing: 'Workload units + AI credits',
    codeExport: 'None — hosted only',
    mobile: 'Responsive web; native via wrapper',
    backend: 'Built-in database, auth, API connector',
    handoff: 'Integrate over API; otherwise rebuild',
    url: 'https://bubble.io',
    caps: {
      spec: 3, design: 3, fullstack: 3, backend: 4, mobile: 2, integrations: 5,
      ai: 2, hardening: 2, deploy: 4, speed: 2, value: 2, ownership: 1,
    },
  },
  {
    id: 'flutterflow',
    name: 'FlutterFlow',
    vendor: 'FlutterFlow',
    kind: 'Visual no-code',
    tagline: 'Native iOS and Android from a visual Flutter editor.',
    bestFor: [
      'Store-ready native mobile apps',
      'Designers who want pixel control',
      'Apps that must feel native, not wrapped',
    ],
    strengths: [
      'True native output with full Flutter code export',
      'Design control, animations and custom widgets',
      'Firebase and Supabase integration',
    ],
    watchouts: [
      'Flutter / Dart learning curve',
      'AI assistance is a side feature, not the core',
    ],
    free: 'Free plan',
    entry: 'Basic $39/mo',
    entryMonthly: 39,
    billing: 'Seats + AI credits',
    codeExport: 'Full Flutter code export',
    mobile: 'Native iOS / Android',
    backend: 'Firebase / Supabase',
    handoff: 'Export the Flutter project',
    url: 'https://flutterflow.io',
    caps: {
      spec: 2, design: 4, fullstack: 3, backend: 3, mobile: 5, integrations: 3,
      ai: 2, hardening: 3, deploy: 3, speed: 2, value: 2, ownership: 4,
    },
  },
  {
    id: 'figma-make',
    name: 'Figma Make',
    vendor: 'Figma',
    kind: 'Design-to-code',
    tagline: 'Design-led prototypes from Figma frames and prompts.',
    bestFor: [
      'Validating flows before a real build',
      'Teams already working inside Figma',
      'Turning a design system into clickable code',
    ],
    strengths: [
      'Highest design fidelity of the code generators',
      'Reuses existing Figma components and tokens',
      'Fast concept validation with stakeholders',
    ],
    watchouts: [
      'Not a production backend or deployment target',
      'Throwaway code unless an engineer takes it over',
    ],
    free: 'Included on Figma plans',
    entry: 'Full seat $16/mo',
    entryMonthly: 16,
    billing: 'Seats + AI credits',
    codeExport: 'Limited code export, prototype-grade',
    mobile: 'Prototype only',
    backend: 'None',
    handoff: 'Hand the frame + code to a build tool',
    url: 'https://figma.com',
    caps: {
      spec: 2, design: 5, fullstack: 2, backend: 1, mobile: 2, integrations: 1,
      ai: 2, hardening: 1, deploy: 3, speed: 4, value: 3, ownership: 3,
    },
  },
  {
    id: 'softr',
    name: 'Softr',
    vendor: 'Softr',
    kind: 'Visual no-code',
    tagline: 'Client portals and internal tools on data you already have.',
    bestFor: [
      'Portals on top of Airtable, Sheets or Supabase',
      'Membership sites and simple CRMs',
      'Ops apps where code maintenance is unwanted',
    ],
    strengths: [
      'Fast portals on existing data',
      'Built-in users, permissions and gated content',
      'No generated code to babysit',
    ],
    watchouts: [
      'Constrained layouts and logic',
      'Not for novel product UX',
    ],
    free: 'Free plan',
    entry: 'Basic $19/mo',
    entryMonthly: 19,
    billing: 'App users + AI credits',
    codeExport: 'None — hosted only',
    mobile: 'Responsive PWA',
    backend: 'Airtable / Sheets / Supabase',
    handoff: 'Point it at your data; no code handoff',
    url: 'https://softr.io',
    caps: {
      spec: 2, design: 3, fullstack: 4, backend: 4, mobile: 3, integrations: 4,
      ai: 2, hardening: 2, deploy: 5, speed: 4, value: 4, ownership: 1,
    },
  },
  {
    id: 'firebase-studio',
    name: 'Firebase Studio',
    vendor: 'Google',
    kind: 'Agent workspace',
    tagline: 'Cloud IDE with Gemini agents, Firebase auth, data and hosting.',
    bestFor: [
      'Firebase-native apps with auth and data on day one',
      'Teams that want a cloud workspace plus hosting',
      'Flutter or web projects inside Google Cloud',
    ],
    strengths: [
      'Full repo workspace in the browser',
      'Firebase auth, database, storage and hosting baked in',
      'Gemini assistance across the stack',
    ],
    watchouts: [
      'Firebase lock-in and configuration overhead',
      'UI polish usually needs another pass',
    ],
    free: 'Free workspace and previews',
    entry: '$0 + Firebase usage',
    entryMonthly: 0,
    billing: 'Usage-based',
    codeExport: 'GitHub / download',
    mobile: 'Web + Flutter',
    backend: 'Firebase suite',
    handoff: 'Push to GitHub',
    url: 'https://firebase.studio',
    caps: {
      spec: 3, design: 3, fullstack: 3, backend: 4, mobile: 3, integrations: 3,
      ai: 3, hardening: 3, deploy: 4, speed: 3, value: 4, ownership: 4,
    },
  },
];

export const BUILDER_MAP: Record<string, Builder> = BUILDERS.reduce(
  (acc, b) => ({ ...acc, [b.id]: b }),
  {},
);

export const PRICE_NOTE =
  'Entry prices were checked in November 2026 and usually exclude usage credits, seats and taxes. Confirm on the vendor page before you buy.';
