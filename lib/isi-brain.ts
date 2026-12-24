import { LEADS, getLead, formatCurrency, type Lead } from './leads';

export interface IsiReply {
  reply: string;
  chips: string[];
  link?: { href: string; label: string };
  /** When present, the runtime must authorize this action through the COS Φ chain first. */
  authorize?: { action: string; subject: string };
}

export const PACKAGES = [
  {
    name: 'Sentinel Baseline',
    price: '$2,400 / mo',
    body: 'EDR on every endpoint, managed firewall, MFA rollout, quarterly phishing simulation, 24/7 alert triage. Built for 25–250 seat businesses that have never had a real security function.',
  },
  {
    name: 'Guardian SOC',
    price: '$6,800 / mo',
    body: 'Everything in Sentinel plus SIEM, a 15-minute incident SLA, an incident response retainer, and audit-ready evidence for SOC 2, HIPAA, ISO 27001 and NIST CSF.',
  },
  {
    name: 'Sovereign Quantum',
    price: '$18,500 / mo',
    body: 'Guardian plus a post-quantum programme: crypto inventory, Kyber-1024 / Dilithium migration, key custody with rotation, and governance receipts for quantum-class workloads — including Willow-class backends.',
  },
];

export const TIERS = [
  { tier: 'Field Partner', booked: '$0 – $50k', rate: '15% of year-one contract value' },
  { tier: 'Senior Partner', booked: '$50k – $150k', rate: '18% + $500 per qualified discovery call' },
  { tier: 'Principal Partner', booked: '$150k+', rate: '22% + deal-desk priority and co-branded proposals' },
];

function uniqueChips(chips: string[]): string[] {
  return chips.slice(0, 6);
}

const DEFAULT_CHIPS = [
  'Tell me about the job',
  'How much can I earn?',
  'Show me the packages',
  'What is COS-Cybersecurity?',
  'Willow quantum governance',
  'Find businesses near me',
];

function commissionLine(acv: number, rate = 0.15): string {
  return formatCurrency(Math.round(acv * rate));
}

function leadBrief(lead: Lead): IsiReply {
  const pkg = PACKAGES.find((p) => p.name === lead.recommendedTier);
  return {
    reply: [
      `Account loaded: ${lead.company} — ${lead.city}, ${lead.state}. ${lead.employees} employees, ${lead.sector}.`,
      `Buying score ${lead.score}/100. Estimated year-one value ${formatCurrency(lead.estimatedAcv)} — a ${commissionLine(lead.estimatedAcv)} commission at the base 15% rate.`,
      `Why now: ${lead.signals[0].toLowerCase()}.`,
      `Gap: ${lead.gap}`,
      `Recommended fit: ${lead.recommendedTier} (${pkg?.price}).`,
      `Opening angle: ${lead.angle}`,
      `Ask for ${lead.contact.name}, ${lead.contact.role}. Say you are calling from the ISI partner desk about ${lead.signals[0].toLowerCase()} — then stop talking and let them describe the incident.`,
      `Want the full outreach sequence, or the objection sheet for this account?`,
    ].join('\n\n'),
    chips: [
      `Draft the pitch for ${lead.company}`,
      'Which objections will I hit?',
      'What tier should I quote?',
      'Back to the map',
    ],
    link: { href: '/map', label: 'Back to the territory map' },
    authorize: { action: 'issue_outreach', subject: lead.company },
  };
}

interface Intent {
  id: string;
  keys: string[];
  build: (lead?: Lead) => IsiReply;
}

const INTENTS: Intent[] = [
  {
    id: 'job',
    keys: [
      'job', 'role', 'hire', 'hiring', 'work for', 'partner program', 'partner', 'apply', 'join',
      'commission', 'sell', 'side', 'earn', 'income', '1099', 'recurring', 'pay', 'payout',
    ],
    build: (lead) => ({
      reply: [
        'Yes — the role is real, and it takes about ten minutes to start.',
        'You become an ISI Field Partner: a 1099 introducer for COS-Cybersecurity. You find businesses that are one incident away from a bad quarter, bring them to a discovery call, and our security engineers do the technical scoping, the proposal and the delivery.',
        'What you get:',
        '• 15% of year-one contract value on your first $50k booked, 18% to $150k, 22% above that.',
        '• $500 per qualified discovery call, paid whether or not the deal closes.',
        '• A demo tenant, co-branded proposals and a solutions engineer on every call.',
        '• No quota floor, no territory lock, no inventory, no cold-call script you have to memorise.',
        'A typical Guardian SOC deal at $81,600 puts about $12,240 in your pocket. Principal-rate accounts clear $40k per close.',
        'Want me to open the territory map and point at the three accounts most likely to say yes?',
        lead ? `By the way — ${lead.company} is already flagged at ${lead.score}/100. That is a warm place to start.` : '',
      ]
        .filter(Boolean)
        .join('\n\n'),
      chips: [
        'How do commissions work?',
        'What would I be selling?',
        'Show me the best accounts',
        'Is this a good fit for me?',
      ],
      link: { href: '/map', label: 'Open the territory map' },
    }),
  },
  {
    id: 'commission',
    keys: ['commission', 'how much', 'earn', 'rate', 'percent', '%', 'payout', 'bonus', 'bounty', 'paid'],
    build: () => ({
      reply: [
        'Commission is paid on booked contract value, monthly, via direct deposit — no clawback unless the customer cancels inside 90 days.',
        TIERS.map((t) => `${t.tier} — ${t.booked} booked → ${t.rate}`).join('\n'),
        'Worked example: a 340-person healthcare group takes Guardian SOC at $6,800/mo. Year one is $81,600. At base rate that is $12,240; as a Principal Partner it is $17,952 — plus continuity commission of 3% of year-two revenue if the account renews.',
        'The quantum engagements are where the numbers get silly: Sovereign Quantum at $18,500/mo is a $222,000 year one, and that is a $33,300 close at 15%.',
        'Want the account list sorted by contract value?',
      ].join('\n\n'),
      chips: ['Show me the biggest accounts', 'How fast do deals close?', 'What support do I get?', 'Open the map'],
      link: { href: '/map', label: 'Sort accounts on the map' },
    }),
  },
  {
    id: 'packages',
    keys: ['package', 'product', 'price', 'pricing', 'cost', 'offer', 'service', 'what do you sell', 'stack', 'soc', 'siem', 'edr'],
    build: () => ({
      reply: [
        'Three engagements, all custom-scoped around the customer’s actual attack surface. You quote the tier, we tune the scope.',
        PACKAGES.map((p) => `${p.name} — ${p.price}\n${p.body}`).join('\n\n'),
        'Every engagement includes a named security engineer, a written remediation roadmap, and a quarterly executive readout the buyer can forward to their board or insurer.',
        'Which sector are you thinking about? I can tell you which package converts there.',
      ].join('\n\n'),
      chips: ['Healthcare accounts', 'Financial services accounts', 'Willow quantum governance', 'Open the map'],
    }),
  },
  {
    id: 'cos',
    keys: [
      'cos-cybersecurity', 'cos cybersecurity', 'cos platform', 'constitutional', 'runtime',
      'security core', 'evidence ledger', 'verification receipt', 'what is cos', 'the stack',
      'phi', 'how does it work under', 'is it real', 'what runs the',
    ],
    build: () => ({
      reply: [
        'COS-Cybersecurity is a nine-layer constitutional operating system. The single most important design decision: no AI model ever holds execution authority.',
        'A model can recommend anything it likes. The recommendation then has to travel through post-quantum transport, a semantic firewall and the deterministic safety kernel, where all five checks have to pass — authority, quorum signature, token epoch, state hash, hardware attestation. Only then does anything execute, and only with a signed receipt.',
        'The nine layers, in order: GCB (Genesis Config Bundle), QCL (Quorum Consensus Layer), ESCC (Event Set Commit Certificate), COE (Canonical Ordering Engine), DPE (Distributed Policy Engine), CT-VM (Capability Token Verification VM), WESM, DSEC (Deterministic State Encoding) and CSR. WESM and CSR are named in the spec without an expansion, so they are described by role and nothing is invented for them.',
        'Authority is distributed too. Approval is N-of-M across the quorum, not one operator with a master key, because a single gatekeeper is a single point of failure and a single key to steal.',
        'For the buyer, the output is tangible: a threat model, a Zero Trust design and a compliance mapping, each backed by the evidence chain rather than a slide deck.',
        'The commercial timing is the reason this sells: companies are adopting AI faster than they can govern it, and governance, audit trails and evidence are where the budget is moving.',
        'Page three of this app lays the nine layers out in writing, with an honest status marker on each.',
      ].join('\n\n'),
      chips: [
        'Willow quantum governance',
        'What do the packages include?',
        'Which accounts buy this?',
        'Tell me about the job',
      ],
      link: { href: '/cos', label: 'Open the COS-Cybersecurity page' },
    }),
  },
  {
    id: 'willow',
    keys: [
      'willow', 'quantum', 'pqc', 'post-quantum', 'crypto', 'kyber', 'dilithium', 'governance',
      'google', 'qubit', 'hndl', 'harvest',
    ],
    build: () => ({
      reply: [
        'This is the part that opens doors nobody else can open.',
        'Sovereign Quantum is a governance layer for quantum-class workloads. It holds the policy, the key custody and the audit trail around them — including Willow-class backends such as Google’s Quantum Willow. The point is not to run circuits; it is to prove to a board, a regulator or an auditor who authorised what, on which key, and that nothing drifted.',
        'What ships in the engagement:',
        '• A cryptographic inventory of every key and certificate, ranked by how long the data must stay secret.',
        '• Harvest-now-decrypt-later exposure scoring — the argument that actually unlocks budget.',
        '• Kyber-1024 and Dilithium migration with a rollback path per system.',
        '• Governance receipts: signed, hash-chained records of each quantum-class job, its policy and its approver.',
        '• Board attestation pack, refreshed quarterly.',
        'The pitch to a buyer is simple: any data with a ten-year confidentiality requirement is already exposed, because it will be decryptable by the time it stops mattering.',
        'Long-lived telemetry keys in utilities and grid operators are the easiest sale in this category.',
      ].join('\n\n'),
      chips: ['Which accounts need this?', 'How do I sell PQC?', 'Show me the packages', 'Open the map'],
      link: { href: '/map', label: 'See quantum-ready accounts' },
    }),
  },
  {
    id: 'map',
    keys: [
      'map', 'near me', 'nearby', 'territory', 'lead', 'leads', 'prospect', 'account', 'business',
      'company', 'who should i', 'target', 'best accounts', 'biggest', 'pipelines', 'pipeline',
    ],
    build: () => {
      const top = [...LEADS].sort((a, b) => b.score - a.score).slice(0, 3);
      return {
        reply: [
          `The second page of this app is the territory map. ${LEADS.length} mid-market accounts are pinned with a buying score, the signals that make them warm, the gap we would fix, and the commission on the table.`,
          'Highest intent right now:',
          top
            .map(
              (l) =>
                `• ${l.company} (${l.city}, ${l.state}) — ${l.score}/100 · ${formatCurrency(l.estimatedAcv)} year one · ${commissionLine(l.estimatedAcv)} to you`,
            )
            .join('\n'),
          'Filter by sector, or push the minimum score up to 85 and you are looking at four accounts that are already in pain. Click a pin, read the account brief, then hit “Open in ISI chat” and I will write the outreach for you.',
        ].join('\n\n'),
        chips: ['Pitch Northgate Medical Group', 'Pitch Cobalt Ridge Capital', 'How do I open a call?', 'What objections will I hit?'],
        link: { href: '/map', label: 'Open the territory map' },
      };
    },
  },
  {
    id: 'pitch',
    keys: ['pitch', 'script', 'outreach', 'email', 'call', 'open a call', 'say', 'approach', 'draft', 'sequence', 'linkedin'],
    build: (lead) => {
      const target = lead ?? LEADS[0];
      return {
        reply: [
          `Outreach for ${target.company} — ${target.city}, ${target.state}.`,
          `Subject: ${target.signals[0]} — a 20-minute question`,
          `Hi ${target.contact.name.split(' ')[0]},\n\nI work with the ISI partner desk on cybersecurity for ${target.sector.toLowerCase()} operators. I saw that ${target.signals[0].toLowerCase()}, and I had one question rather than a pitch: who owns ${target.sector === 'Healthcare' ? 'patient-record access' : 'the incident response plan'} today?\n\nWe run a 45-minute technical assessment that maps ${target.gap.toLowerCase()} and tells you what an insurer or auditor would flag. No cost, no obligation, and you keep the report either way.\n\nWould Tuesday or Thursday work for a short call?\n\n— sent from the ISI partner desk`,
          'On the call, in this order:',
          '1. Ask what happened the last time something broke. Let them talk for four minutes.',
          '2. Name the exposure in their language, not ours.',
          '3. Offer the assessment, not the retainer.',
          '4. Close on a calendar slot, never on a proposal.',
          `Expected value here is ${formatCurrency(target.estimatedAcv)} year one, so ${commissionLine(target.estimatedAcv)} for you. Worth eleven minutes of typing.`,
        ].join('\n\n'),
        chips: [`Which objections will I hit at ${target.company}?`, 'What tier should I quote?', 'Show me another account', 'Open the map'],
        link: { href: '/map', label: 'Back to the territory map' },
        authorize: { action: 'issue_outreach', subject: target.company },
      };
    },
  },
  {
    id: 'objections',
    keys: ['objection', 'no budget', 'too expensive', 'already have', 'msp', 'in-house', 'why you', 'competitor', 'pushback', 'reject', 'not interested', 'small'],
    build: (lead) => ({
      reply: [
        'The four objections you will hear, and the answer that works:',
        '“We already have an MSP.” → Good. Ask for their last incident report and their mean time to detect. Most MSPs resell antivirus and call it a SOC. Offer a side-by-side table; the conversation ends itself.',
        '“No budget this year.” → Then do not sell a retainer. Sell the assessment, which is free, and let the findings become next year’s line item. Insurance renewals and audit dates create the budget, not you.',
        '“Our IT guy handles security.” → Ask what happens at 2am on a Saturday. One person is not a rota. Nobody is insulting him; you are covering the hours he is asleep.',
        '“We are too small to be a target.” → Small businesses are the supply chain entry point. Ask who their biggest enterprise customer is, and whether that customer has started sending security questionnaires. That is the real deadline.',
        lead
          ? `For ${lead.company} specifically: ${lead.gap.toLowerCase()} Lead with that, and the objection usually dissolves.`
          : 'Pick an account on the map and I will tailor this to their exact situation.',
      ].join('\n\n'),
      chips: ['Pick an account for me', 'What is the assessment?', 'How do I get paid?', 'Open the map'],
    }),
  },
  {
    id: 'process',
    keys: ['start', 'onboard', 'onboarding', 'process', 'next step', 'sign up', 'how does it work', 'deal desk', 'support', 'training', 'time', 'fast', 'close'],
    build: () => ({
      reply: [
        'From handshake to commission, this is the whole path:',
        '1. Ten-minute onboarding — you get a partner ID, the demo tenant and the assessment offer you are allowed to give away.',
        '2. You book a discovery call. Our solutions engineer joins; you never have to answer a technical question alone.',
        '3. We scope and send a co-branded proposal inside three business days.',
        '4. Customer signs. Delivery starts within two weeks. You are paid monthly on booked value.',
        'Typical cycle: 21 days for Sentinel, 45 for Guardian, 60–90 for Sovereign Quantum because procurement and legal get involved.',
        'The only thing that kills a deal is going quiet after the first call. Book the assessment before you hang up.',
      ].join('\n\n'),
      chips: ['What do I say on the first call?', 'Show me warm accounts', 'How much can I earn?', 'Open the map'],
    }),
  },
  {
    id: 'compliance',
    keys: ['soc 2', 'soc2', 'hipaa', 'iso', 'nist', 'cmmc', 'gdpr', 'audit', 'compliance', 'regulator', 'insurer', 'insurance'],
    build: () => ({
      reply: [
        'Compliance is the easiest budget in the room because the deadline belongs to someone else.',
        'What we cover: SOC 2 Type II evidence pipelines, HIPAA safeguard mapping, ISO 27001 Annex A control mapping, NIST CSF 2.0 maturity scoring, and CMMC Level 2 readiness for defence subcontractors.',
        'The commercial trick: an insurer-required control is not a discretionary spend. When a renewal questionnaire demands MFA proof or segmented payment networks, the CFO has already approved the money — you are just choosing the vendor.',
        'Ask every prospect two questions: “When is your next audit or insurance renewal?” and “Who is compiling the evidence today?” The second answer is usually a spreadsheet with a single owner, and that is your opening.',
      ].join('\n\n'),
      chips: ['Healthcare accounts', 'Defence and manufacturing accounts', 'Show me the packages', 'Open the map'],
      link: { href: '/map', label: 'Find regulated accounts' },
    }),
  },
  {
    id: 'about',
    keys: ['who are you', 'what is isi', 'about isi', 'about you', 'what is this', 'cos', 'real', 'legit', 'trust', 'proof', 'cos-cybersecurity'],
    build: () => ({
      reply: [
        'ISI is the field intelligence layer for COS-Cybersecurity. Same engine that governs runtime state in the COS stack: every action is signed, hash-chained and verifiable — which is why we can hand a customer an attestation instead of a slide.',
        'The stack underneath: policy verification, tamper-evident audit chain, post-quantum transport, and a governance layer built to hold quantum-class workloads.',
        'For you as a partner this means one thing: you are not selling fear. You are selling a receipt. When a customer asks “how do I know this works”, you hand them the chain.',
      ].join('\n\n'),
      chips: ['What do you sell?', 'Willow quantum governance', 'Tell me about the job', 'Open the map'],
    }),
  },
  {
    id: 'hey',
    keys: ['hello', 'hi ', 'hey', 'yo ', 'good morning', 'good afternoon', 'start'],
    build: () => ({
      reply: [
        'ISI online. Two ways to use me:',
        '1. Take the field role — introduce businesses to COS-Cybersecurity and earn 15–22% of every contract you close.',
        '2. Stay with the account you already have in mind and let me scope the engagement and write the outreach.',
        'Where do you want to start?',
      ].join('\n\n'),
      chips: DEFAULT_CHIPS,
      link: { href: '/map', label: 'Open the territory map' },
    }),
  },
];

function scoreIntent(intent: Intent, text: string): number {
  let score = 0;
  for (const key of intent.keys) {
    if (text.includes(key)) {
      score += key.length > 4 ? 2 : 1;
    }
  }
  return score;
}

export function respond(message: string, leadId?: string): IsiReply {
  const text = ` ${(message || '').toLowerCase().trim()} `;
  const lead = getLead(leadId);

  if (!message || message.trim() === 'brief') {
    return lead ? leadBrief(lead) : INTENTS[INTENTS.length - 1].build();
  }

  let best: Intent | undefined;
  let bestScore = 0;

  for (const intent of INTENTS) {
    const score = scoreIntent(intent, text);
    if (score > bestScore) {
      best = intent;
      bestScore = score;
    }
  }

  if (best) {
    const reply = best.build(lead);
    return { ...reply, chips: uniqueChips(reply.chips) };
  }

  return {
    reply: [
      'I can work with that once you narrow it down. Pick the lane you care about:',
      '• The partner role and what it pays.',
      '• The three engagements we sell.',
      '• The territory map — who to call first and why.',
      lead
        ? `• ${lead.company} specifically: score ${lead.score}/100, ${formatCurrency(lead.estimatedAcv)} year one, ${lead.recommendedTier} recommended.`
        : '• Quantum governance for Willow-class workloads.',
      'Say the word and I will go deep on any of them.',
    ].join('\n\n'),
    chips: DEFAULT_CHIPS,
    link: { href: '/map', label: 'Open the territory map' },
  };
}
