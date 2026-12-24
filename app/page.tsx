import Link from 'next/link';
import ISIChat from '@/components/ISIChat';
import { LEADS, formatCurrency } from '@/lib/leads';

const TIERS = [
  { name: 'Field Partner', range: '$0 – $50k booked', rate: '15%' },
  { name: 'Senior Partner', range: '$50k – $150k booked', rate: '18%' },
  { name: 'Principal Partner', range: '$150k+ booked', rate: '22%' },
];

export default function Home() {
  const pipeline = LEADS.reduce((sum, lead) => sum + lead.estimatedAcv, 0);

  return (
    <main className="shell">
      <p className="eyebrow">ISI · intelligent systems interface · crewai + autogen + swarm</p>
      <h1 className="hero-title">
        Three brains. One interface. <em>No model in the driver&apos;s seat.</em>
      </h1>
      <p className="lede">
        ISI is the Intelligent Systems Interface. CrewAI runs the specialists, AutoGen negotiates when
        they disagree, and Swarm answers the same question from independent lenses and reports measured
        agreement. None of them can execute: every proposal they file goes through the deterministic
        safety kernel, and you get either a signed receipt or the exact reason it was refused. Ask it for
        the partner role, an engagement scope, or the account to call first.
      </p>

      <div className="statrow">
        <div className="stat">
          <b>3 engines</b>
          <span>crew · negotiation · swarm</span>
        </div>
        <div className="stat">
          <b>1 kernel gate</b>
          <span>every proposal checked</span>
        </div>
        <div className="stat">
          <b>0</b>
          <span>models with execution authority</span>
        </div>
        <div className="stat">
          <b>{LEADS.length} accounts</b>
          <span>{formatCurrency(pipeline)} open pipeline</span>
        </div>
      </div>

      <div className="grid-chat">
        <ISIChat />

        <aside className="aside">
          <div className="panel job-card">
            <div className="panel-head">
              <h2 className="panel-title">the role</h2>
              <span className="tag">open</span>
            </div>
            <div className="aside-body">
              <p className="note" style={{ marginBottom: 12 }}>
                <b>ISI Field Partner.</b> 1099 introducer, remote, no territory lock. You open the door; our
                security engineers scope, propose and deliver.
              </p>
              <div className="kv">
                <span>Compensation</span>
                <span>15–22% of year one</span>
              </div>
              <div className="kv">
                <span>Per qualified call</span>
                <span>$500</span>
              </div>
              <div className="kv">
                <span>Quota</span>
                <span>none</span>
              </div>
              <div className="kv">
                <span>Support</span>
                <span>engineer on every call</span>
              </div>
            </div>
          </div>

          <div className="panel">
            <div className="panel-head">
              <h2 className="panel-title">commission tiers</h2>
            </div>
            <div className="aside-body">
              {TIERS.map((tier) => (
                <div className="tier" key={tier.name}>
                  <div className="tier-top">
                    <span className="tier-name">{tier.name}</span>
                    <span className="tier-rate">{tier.rate}</span>
                  </div>
                  <div className="tier-sub">{tier.range}</div>
                </div>
              ))}
            </div>
          </div>

          <div className="panel">
            <div className="panel-head">
              <h2 className="panel-title">what you sell</h2>
            </div>
            <div className="aside-body">
              <div className="tier">
                <div className="tier-top">
                  <span className="tier-name">Sentinel Baseline</span>
                  <span className="tier-rate">$2,400/mo</span>
                </div>
                <div className="tier-sub">EDR · MFA · triage · 25–250 seats</div>
              </div>
              <div className="tier">
                <div className="tier-top">
                  <span className="tier-name">Guardian SOC</span>
                  <span className="tier-rate">$6,800/mo</span>
                </div>
                <div className="tier-sub">SIEM · 15-min SLA · SOC 2 / HIPAA evidence</div>
              </div>
              <div className="tier">
                <div className="tier-top">
                  <span className="tier-name">Sovereign Quantum</span>
                  <span className="tier-rate">$18,500/mo</span>
                </div>
                <div className="tier-sub">PQC migration · Willow-class governance receipts</div>
              </div>
            </div>
          </div>

          <Link className="btn primary" href="/map">
            Open the territory map →
          </Link>
        </aside>
      </div>
    </main>
  );
}
