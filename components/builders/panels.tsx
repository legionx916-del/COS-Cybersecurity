'use client';

import React, { useMemo, useState } from 'react';
import { BUILDERS, Builder, CAP_META, CapKey, PRICE_NOTE } from '@/lib/builders';
import {
  Brief,
  ChecklistItem,
  FEATURE_META,
  Feature,
  OPERATING_PROTOCOL,
  PHASES,
  Plan,
  buildPlan,
  handoffMarkdown,
  launchChecklist,
} from '@/lib/plan';
import { Project } from '@/lib/workspace';

type UpdateFn = <K extends keyof Brief>(key: K, value: Brief[K]) => void;

/* ------------------------------- brief ------------------------------- */

export function BriefPanel({
  brief,
  plan,
  onChange,
  onToggleFeature,
  onReset,
  onNext,
}: {
  brief: Brief;
  plan: Plan;
  onChange: UpdateFn;
  onToggleFeature: (f: Feature) => void;
  onReset: () => void;
  onNext: () => void;
}) {
  return (
    <>
      <section className="ab-hero">
        <span className="ab-kicker">One project · every builder · clear handoffs</span>
        <h1>
          Stop picking one AI builder.
          <br />
          <em>Give each task to the best one.</em>
        </h1>
        <p>
          Describe the product. The console splits it into workstreams, routes every one to the
          strongest builder for that job, and writes the handoff packet and launch checklist that keeps
          Base44, Emergent, Floot, Bolt, Lovable, v0, Replit and the coding agents from undoing each
          other&apos;s work.
        </p>
      </section>

      <div className="ab-brief-grid">
        <form className="ab-card ab-form" onSubmit={(e) => e.preventDefault()}>
          <div className="ab-card-head">
            <h2>Project brief</h2>
            <span className="ab-hint">Live — the crew updates as you type</span>
          </div>

          <div className="ab-row-2">
            <label className="ab-field">
              <span className="ab-label">Project name</span>
              <input
                className="ab-input"
                value={brief.name}
                onChange={(e) => onChange('name', e.target.value)}
                placeholder="ShiftPilot"
              />
            </label>
            <label className="ab-field">
              <span className="ab-label">One-liner</span>
              <input
                className="ab-input"
                value={brief.oneLiner}
                onChange={(e) => onChange('oneLiner', e.target.value)}
                placeholder="Scheduling and invoicing for small service teams"
              />
            </label>
          </div>

          <label className="ab-field">
            <span className="ab-label">What are you building?</span>
            <textarea
              className="ab-textarea"
              rows={4}
              value={brief.description}
              onChange={(e) => onChange('description', e.target.value)}
              placeholder="Who it is for, what the core action is, and what v1 must do."
            />
          </label>

          <div className="ab-row-2">
            <label className="ab-field">
              <span className="ab-label">Product type</span>
              <select
                className="ab-select"
                value={brief.appType}
                onChange={(e) => onChange('appType', e.target.value as Brief['appType'])}
              >
                <option value="web">Website / web app</option>
                <option value="mobile">Mobile app</option>
                <option value="saas">SaaS product</option>
                <option value="internal">Internal tool</option>
                <option value="marketplace">Marketplace</option>
                <option value="content">Content / community</option>
              </select>
            </label>
            <label className="ab-field">
              <span className="ab-label">Stage</span>
              <select
                className="ab-select"
                value={brief.stage}
                onChange={(e) => onChange('stage', e.target.value as Brief['stage'])}
              >
                <option value="prototype">Prototype / demo</option>
                <option value="mvp">MVP with real users</option>
                <option value="production">Production / paid product</option>
              </select>
            </label>
          </div>

          <div className="ab-row-2">
            <label className="ab-field">
              <span className="ab-label">Who is building</span>
              <select
                className="ab-select"
                value={brief.skill}
                onChange={(e) => onChange('skill', e.target.value as Brief['skill'])}
              >
                <option value="nontechnical">Non-technical founder</option>
                <option value="semi">Some technical help</option>
                <option value="engineering">Engineering team</option>
              </select>
            </label>
            <label className="ab-field">
              <span className="ab-label">Budget for tools</span>
              <select
                className="ab-select"
                value={brief.budget}
                onChange={(e) => onChange('budget', e.target.value as Brief['budget'])}
              >
                <option value="lean">Lean (under $50/mo)</option>
                <option value="standard">Standard ($50–150/mo)</option>
                <option value="generous">Generous ($150+/mo)</option>
              </select>
            </label>
          </div>

          <div className="ab-row-2">
            <label className="ab-field">
              <span className="ab-label">Timeline</span>
              <select
                className="ab-select"
                value={brief.timeline}
                onChange={(e) => onChange('timeline', e.target.value as Brief['timeline'])}
              >
                <option value="asap">ASAP (days)</option>
                <option value="weeks">A few weeks</option>
                <option value="flexible">Flexible</option>
              </select>
            </label>
            <label className="ab-field">
              <span className="ab-label">Other systems</span>
              <input
                className="ab-input"
                value={brief.integrations}
                onChange={(e) => onChange('integrations', e.target.value)}
                placeholder="Stripe, Google Calendar, Twilio…"
              />
            </label>
          </div>

          <label className="ab-toggle">
            <input
              type="checkbox"
              checked={brief.ownCode}
              onChange={(e) => onChange('ownCode', e.target.checked)}
            />
            <span>
              <strong>I need to own the code</strong>
              <small>Only route work to tools that can hand over a repo or a zip.</small>
            </span>
          </label>

          <div className="ab-field">
            <span className="ab-label">What v1 must include</span>
            <div className="ab-chips">
              {FEATURE_META.map((f) => {
                const on = brief.features.includes(f.id);
                return (
                  <button
                    key={f.id}
                    type="button"
                    className={`ab-chip${on ? ' is-on' : ''}`}
                    aria-pressed={on}
                    onClick={() => onToggleFeature(f.id)}
                  >
                    <span>{f.label}</span>
                    <small>{f.hint}</small>
                  </button>
                );
              })}
            </div>
          </div>

          <div className="ab-btn-row">
            <button type="button" className="ab-btn ab-btn-primary" onClick={onNext}>
              See the workstream plan →
            </button>
            <button type="button" className="ab-btn ab-btn-ghost" onClick={onReset}>
              Start over
            </button>
          </div>
          <p className="ab-saved">Saved in this browser. Nothing is uploaded anywhere.</p>
        </form>

        <aside className="ab-aside">
          <div className="ab-card">
            <div className="ab-card-head">
              <h2>Your crew, live</h2>
              <span className="ab-badge">{plan.crew.length} tools</span>
            </div>
            <ul className="ab-crew-list">
              {plan.crew.map((m) => (
                <li key={m.builder.id}>
                  <span className="ab-crew-name">{m.builder.name}</span>
                  <span className="ab-crew-role">
                    {m.role}
                    {m.count > 1 ? ` +${m.count - 1}` : ''}
                  </span>
                </li>
              ))}
            </ul>
            <div className="ab-aside-stats">
              <div>
                <span>Avg fit</span>
                <strong>{plan.averageFit}%</strong>
              </div>
              <div>
                <span>From</span>
                <strong>${plan.monthlyFrom}/mo</strong>
              </div>
              <div>
                <span>Tasks</span>
                <strong>{plan.workstreams.length}</strong>
              </div>
            </div>
            {plan.warnings.length > 0 && (
              <ul className="ab-warn-list">
                {plan.warnings.slice(0, 2).map((w) => (
                  <li key={w}>{w}</li>
                ))}
              </ul>
            )}
          </div>

          <div className="ab-card ab-note-card">
            <h3>How the handoff works</h3>
            <ol>
              <li>
                <strong>One repo, three docs.</strong> SPEC, CONTRACTS and DECISIONS live in Git, not in
                a chat window.
              </li>
              <li>
                <strong>One builder per workstream.</strong> Each gets a packet with scope, guardrails and
                a definition of done.
              </li>
              <li>
                <strong>Different vendor reviews.</strong> The tool that wrote the money code never signs
                off on it alone.
              </li>
            </ol>
          </div>
        </aside>
      </div>
    </>
  );
}

/* ------------------------------- plan ------------------------------- */

export function PlanPanel({
  brief,
  plan,
  copied,
  onCopy,
  onOpenHandoffs,
}: {
  brief: Brief;
  plan: Plan;
  copied: string;
  onCopy: (text: string, key: string) => void;
  onOpenHandoffs: (id: string) => void;
}) {
  const waves = Array.from(new Set(plan.workstreams.map((w) => w.wave)))
    .sort((a, b) => a - b)
    .map((wave) => ({ wave, items: plan.workstreams.filter((w) => w.wave === wave) }));

  return (
    <>
      <section className="ab-section-head">
        <span className="ab-kicker">Generated plan</span>
        <h1>{brief.name || 'Untitled project'} — routed workstreams</h1>
        <p>
          {plan.workstreams.length} workstreams across {plan.crew.length} tools. Each one has a lead
          builder, a backup, and a packet you can paste straight into that tool.
        </p>
      </section>

      <div className="ab-stat-row">
        <Stat label="Workstreams" value={String(plan.workstreams.length)} />
        <Stat label="Tools in crew" value={String(plan.crew.length)} />
        <Stat label="Average fit" value={`${plan.averageFit}%`} />
        <Stat label="Entry cost" value={`$${plan.monthlyFrom}/mo`} hint="before credits" />
      </div>

      {plan.warnings.length > 0 && (
        <div className="ab-warn-box">
          <strong>Risks in this crew</strong>
          <ul>
            {plan.warnings.map((w) => (
              <li key={w}>{w}</li>
            ))}
          </ul>
        </div>
      )}

      <div className="ab-card">
        <div className="ab-card-head">
          <h2>The crew</h2>
          <span className="ab-hint">Routed by fit, not by who you already pay for</span>
        </div>
        <div className="ab-crew-grid">
          {plan.crew.map((m) => (
            <div className="ab-crew-card" key={m.builder.id}>
              <div className="ab-crew-card-top">
                <strong>{m.builder.name}</strong>
                <span>{m.count} task{m.count > 1 ? 's' : ''}</span>
              </div>
              <span className="ab-crew-card-role">{m.role}</span>
              <p>{m.builder.tagline}</p>
              <span className="ab-crew-card-price">{m.builder.entry}</span>
            </div>
          ))}
        </div>
      </div>

      <div className="ab-card">
        <div className="ab-card-head">
          <h2>Parallel lanes</h2>
          <span className="ab-hint">Everything in a wave can run at once</span>
        </div>
        <p className="ab-lane-note">
          Waves follow dependencies, not the order of the list. Tasks in the same wave can run at the
          same time — unless they share a builder or touch the same files, in which case run them
          back-to-back.
        </p>
        <div className="ab-lanes">
          {waves.map(({ wave, items: waveItems }) => {
            const counts: Record<string, number> = {};
            waveItems.forEach((ws) => {
              counts[ws.primary.builder.id] = (counts[ws.primary.builder.id] || 0) + 1;
            });
            return (
              <div className="ab-lane" key={wave}>
                <span className="ab-lane-label">Wave {wave}</span>
                <div className="ab-lane-tasks">
                  {waveItems.map((ws) => {
                    const clash = counts[ws.primary.builder.id] > 1;
                    return (
                      <div className={`ab-lane-task${clash ? ' is-clash' : ''}`} key={ws.id}>
                        <strong>{ws.primary.builder.name}</strong>
                        <span>{ws.title}</span>
                        {clash && <em>Same tool in this wave — run sequentially</em>}
                      </div>
                    );
                  })}
                </div>
              </div>
            );
          })}
        </div>
      </div>

      <div className="ab-card">
        <div className="ab-card-head">
          <h2>Operating protocol</h2>
          <span className="ab-hint">Put this in the repo as AGENTS.md</span>
        </div>
        <ol className="ab-protocol">
          {OPERATING_PROTOCOL.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ol>
      </div>

      <h2 className="ab-h2">Workstreams</h2>
      <div className="ab-ws-list">
        {plan.workstreams.map((ws, i) => (
          <article className="ab-ws" key={ws.id}>
            <div className="ab-ws-top">
              <span className={`ab-phase ab-phase-${ws.phase.toLowerCase()}`}>{ws.phase}</span>
              <span className="ab-role">{ws.role}</span>
              <span className="ab-ws-index">{String(i + 1).padStart(2, '0')}</span>
            </div>
            <h3>{ws.title}</h3>
            <p className="ab-ws-purpose">{ws.purpose}</p>

            <div className="ab-pick">
              <div className="ab-pick-main">
                <span className="ab-pick-label">Lead builder</span>
                <div className="ab-pick-name">
                  {ws.primary.builder.name}
                  <span className="ab-pick-pct">{ws.primary.pct}%</span>
                </div>
                <div className="ab-bar">
                  <i style={{ width: `${ws.primary.pct}%` }} />
                </div>
                <div className="ab-pick-meta">
                  {ws.primary.builder.kind} · {ws.primary.builder.entry}
                </div>
                <div className="ab-alt-line">
                  Backup: <strong>{ws.backup.builder.name}</strong> ({ws.backup.pct}%) · Also considered:{' '}
                  {ws.alternatives
                    .slice(2)
                    .map((a) => `${a.builder.name} ${a.pct}%`)
                    .join(', ')}
                </div>
              </div>
              <div className="ab-pick-side">
                <button
                  type="button"
                  className="ab-btn ab-btn-small"
                  onClick={() => onCopy(handoffMarkdown(brief, ws), ws.id)}
                >
                  {copied === ws.id ? 'Copied ✓' : 'Copy packet'}
                </button>
                <button
                  type="button"
                  className="ab-btn ab-btn-small ab-btn-ghost"
                  onClick={() => onOpenHandoffs(ws.id)}
                >
                  Open packet
                </button>
              </div>
            </div>

            <p className="ab-why">{ws.why}</p>

            <details className="ab-details">
              <summary>Deliverable & definition of done</summary>
              <p className="ab-deliverable">{ws.deliverable}</p>
              <ul>
                {ws.dod.map((d) => (
                  <li key={d}>{d}</li>
                ))}
              </ul>
            </details>
          </article>
        ))}
      </div>
    </>
  );
}

function Stat({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="ab-stat">
      <span>{label}</span>
      <strong>{value}</strong>
      {hint && <small>{hint}</small>}
    </div>
  );
}

/* ------------------------------- handoffs ------------------------------- */

export function HandoffPanel({
  brief,
  plan,
  selectedId,
  onSelect,
  copied,
  onCopy,
  onDownload,
  onDownloadAll,
}: {
  brief: Brief;
  plan: Plan;
  selectedId: string;
  onSelect: (id: string) => void;
  copied: string;
  onCopy: (text: string, key: string) => void;
  onDownload: () => void;
  onDownloadAll: () => void;
}) {
  const ws = plan.workstreams.find((w) => w.id === selectedId) ?? plan.workstreams[0];
  const packet = handoffMarkdown(brief, ws);

  return (
    <>
      <section className="ab-section-head">
        <span className="ab-kicker">Copy in, changelog out</span>
        <h1>Handoff packets</h1>
        <p>
          Each packet is self-contained: context, scope, guardrails, definition of done and the exact
          hand-back steps. Paste it as the first message in the builder you routed the task to.
        </p>
      </section>

      <div className="ab-handoff-grid">
        <div className="ab-card">
          <div className="ab-card-head">
            <h2>Operating protocol</h2>
          </div>
          <ol className="ab-protocol">
            {OPERATING_PROTOCOL.map((p) => (
              <li key={p}>{p}</li>
            ))}
          </ol>
          <div className="ab-card-sub">
            <h3>Merge gate</h3>
            <p>
              A workstream only lands when the build is green, the critical tests pass, and a different
              vendor has reviewed the diff. If the same tool writes and approves, it is not a review.
            </p>
          </div>
        </div>

        <div className="ab-card ab-packet-card">
          <div className="ab-packet-head">
            <label className="ab-field ab-field-inline">
              <span className="ab-label">Workstream</span>
              <select
                className="ab-select"
                value={selectedId}
                onChange={(e) => onSelect(e.target.value)}
              >
                {plan.workstreams.map((w) => (
                  <option key={w.id} value={w.id}>
                    {w.phase} — {w.title}
                  </option>
                ))}
              </select>
            </label>
            <div className="ab-packet-actions">
              <button
                type="button"
                className="ab-btn ab-btn-primary ab-btn-small"
                onClick={() => onCopy(packet, `packet-${ws.id}`)}
              >
                {copied === `packet-${ws.id}` ? 'Copied ✓' : 'Copy packet'}
              </button>
              <button type="button" className="ab-btn ab-btn-ghost ab-btn-small" onClick={onDownload}>
                ↓ .md
              </button>
              <button type="button" className="ab-btn ab-btn-ghost ab-btn-small" onClick={onDownloadAll}>
                ↓ full plan
              </button>
            </div>
          </div>
          <pre className="ab-pre">{packet}</pre>
        </div>
      </div>
    </>
  );
}

/* ------------------------------- launch ------------------------------- */

export function LaunchPanel({
  brief,
  plan,
  checks,
  done,
  onToggle,
  onReset,
}: {
  brief: Brief;
  plan: Plan;
  checks: ChecklistItem[];
  done: Record<string, boolean>;
  onToggle: (id: string) => void;
  onReset: () => void;
}) {
  const doneCount = checks.filter((c) => done[c.id]).length;
  const pct = checks.length ? Math.round((doneCount / checks.length) * 100) : 0;

  return (
    <>
      <section className="ab-section-head">
        <span className="ab-kicker">Ship it without an incident channel</span>
        <h1>Launch checklist</h1>
        <p>
          Generated from your brief and routed workstreams. The owner column names the builder that
          should do the work — or you, when it is a decision rather than a build task.
        </p>
      </section>

      <div className="ab-card ab-progress-card">
        <div className="ab-progress-head">
          <strong>{pct}% ready</strong>
          <span>
            {doneCount} of {checks.length} complete
          </span>
        </div>
        <div className="ab-bar ab-bar-lg">
          <i style={{ width: `${pct}%` }} />
        </div>
        <div className="ab-progress-foot">
          <span>
            {plan.crew.length} tools · {plan.workstreams.length} workstreams · from ${plan.monthlyFrom}/mo
          </span>
          <button type="button" className="ab-btn ab-btn-ghost ab-btn-small" onClick={onReset}>
            Reset checklist
          </button>
        </div>
      </div>

      {PHASES.map((phase) => {
        const items = checks.filter((c) => c.phase === phase);
        if (!items.length) return null;
        const phaseDone = items.filter((c) => done[c.id]).length;
        return (
          <section className="ab-launch-group" key={phase}>
            <div className="ab-launch-head">
              <h2>{phase}</h2>
              <span>
                {phaseDone}/{items.length}
              </span>
            </div>
            <ul className="ab-launch-list">
              {items.map((item) => {
                const checked = Boolean(done[item.id]);
                return (
                  <li key={item.id} className={checked ? 'is-done' : ''}>
                    <label>
                      <input type="checkbox" checked={checked} onChange={() => onToggle(item.id)} />
                      <span className="ab-check-body">
                        <strong>{item.title}</strong>
                        <span>{item.detail}</span>
                      </span>
                      <em className="ab-owner">{item.owner}</em>
                    </label>
                  </li>
                );
              })}
            </ul>
          </section>
        );
      })}
      <p className="ab-saved">
        Checklist state is saved in this browser. Export the plan to share it with the crew.
      </p>
    </>
  );
}

/* ------------------------------- workspace ------------------------------- */

export function WorkspacePanel({
  projects,
  activeId,
  onOpen,
  onNew,
  onDuplicate,
  onDelete,
  onImportFile,
  onExportWorkspace,
  onExportProject,
  onExportPlan,
}: {
  projects: Project[];
  activeId: string;
  onOpen: (id: string) => void;
  onNew: () => void;
  onDuplicate: (id: string) => void;
  onDelete: (id: string) => void;
  onImportFile: (file: File) => void;
  onExportWorkspace: () => void;
  onExportProject: (id: string) => void;
  onExportPlan: (id: string) => void;
}) {
  const fileRef = React.useRef<HTMLInputElement>(null);

  const rows = projects.map((project) => {
    const plan = buildPlan(project.brief);
    const checks = launchChecklist(project.brief, plan);
    const doneCount = checks.filter((c) => project.done[c.id]).length;
    const pct = checks.length ? Math.round((doneCount / checks.length) * 100) : 0;
    const next = checks.find((c) => !project.done[c.id]);
    return { project, plan, pct, doneCount, total: checks.length, next };
  });

  const uniqueTools = new Set<string>();
  rows.forEach((r) => r.plan.crew.forEach((c) => uniqueTools.add(c.builder.id)));
  const avg = rows.length ? Math.round(rows.reduce((sum, r) => sum + r.pct, 0) / rows.length) : 0;

  return (
    <>
      <section className="ab-section-head">
        <span className="ab-kicker">Portfolio</span>
        <h1>Every application, in one workspace</h1>
        <p>
          Keep several builds running at once. Each application has its own brief, routed crew and
          launch progress — switch from the selector above, or open one here. Export the workspace to
          move it to another machine or keep a backup.
        </p>
      </section>

      <div className="ab-stat-row">
        <Stat label="Applications" value={String(projects.length)} />
        <Stat label="Tools in play" value={String(uniqueTools.size)} />
        <Stat label="Avg readiness" value={`${avg}%`} />
        <Stat label="Lanes" value="Parallel-safe" hint="waves keep tasks independent" />
      </div>

      <div className="ab-workspace-bar">
        <button type="button" className="ab-btn ab-btn-primary" onClick={onNew}>
          + New application
        </button>
        <button type="button" className="ab-btn" onClick={() => fileRef.current?.click()}>
          ↑ Import workspace
        </button>
        <button type="button" className="ab-btn" onClick={onExportWorkspace}>
          ↓ Export workspace
        </button>
        <input
          ref={fileRef}
          type="file"
          accept="application/json,.json"
          hidden
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) onImportFile(file);
            e.target.value = '';
          }}
        />
      </div>

      <div className="ab-proj-grid">
        {rows.map(({ project, plan, pct, doneCount, total, next }) => (
          <article
            className={`ab-proj${project.id === activeId ? ' is-active' : ''}`}
            key={project.id}
          >
            <header>
              <div>
                <span className="ab-proj-state">
                  {pct >= 100 ? 'Launched' : pct > 0 ? 'In build' : 'Planning'}
                </span>
                <h3>{project.brief.name || 'Untitled application'}</h3>
                <p>{project.brief.oneLiner || 'No one-liner yet'}</p>
              </div>
              <button type="button" className="ab-btn ab-btn-small" onClick={() => onOpen(project.id)}>
                Open →
              </button>
            </header>

            <div className="ab-proj-meta">
              <span>{project.brief.appType}</span>
              <span>{project.brief.stage}</span>
              <span>{project.brief.features.length} features</span>
              <span>{plan.workstreams.length} tasks</span>
            </div>

            <div className="ab-proj-crew">
              {plan.crew.slice(0, 4).map((m) => (
                <span key={m.builder.id}>{m.builder.name}</span>
              ))}
              {plan.crew.length > 4 && <span>+{plan.crew.length - 4}</span>}
            </div>

            <div className="ab-proj-progress">
              <div className="ab-proj-progress-head">
                <span>Launch readiness</span>
                <strong>{pct}%</strong>
              </div>
              <div className="ab-bar">
                <i style={{ width: `${pct}%` }} />
              </div>
              <small>
                {doneCount}/{total} launch checks
              </small>
            </div>

            <div className="ab-proj-next">
              <span>Next up</span>
              <p>{next ? next.title : 'All checks done — ship it.'}</p>
              {next && <em>{next.owner}</em>}
            </div>

            <div className="ab-proj-actions">
              <button
                type="button"
                className="ab-btn ab-btn-small ab-btn-ghost"
                onClick={() => onExportPlan(project.id)}
              >
                Plan .md
              </button>
              <button
                type="button"
                className="ab-btn ab-btn-small ab-btn-ghost"
                onClick={() => onExportProject(project.id)}
              >
                JSON
              </button>
              <button
                type="button"
                className="ab-btn ab-btn-small ab-btn-ghost"
                onClick={() => onDuplicate(project.id)}
              >
                Duplicate
              </button>
              <button
                type="button"
                className="ab-btn ab-btn-small ab-danger"
                onClick={() => onDelete(project.id)}
              >
                Delete
              </button>
            </div>
          </article>
        ))}
      </div>

      <p className="ab-saved">
        Stored in this browser. Export the workspace before clearing site data or switching machines.
      </p>
    </>
  );
}

/* ------------------------------- roster ------------------------------- */

const ROSTER_CAPS: CapKey[] = ['design', 'fullstack', 'hardening', 'ownership'];

export function RosterPanel() {
  const [query, setQuery] = useState('');
  const [kind, setKind] = useState('All');

  const kinds = useMemo(() => ['All', ...Array.from(new Set(BUILDERS.map((b) => b.kind)))], []);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return BUILDERS.filter((b) => {
      if (kind !== 'All' && b.kind !== kind) return false;
      if (!q) return true;
      return [b.name, b.vendor, b.tagline, b.bestFor.join(' '), b.strengths.join(' ')]
        .join(' ')
        .toLowerCase()
        .includes(q);
    });
  }, [query, kind]);

  return (
    <>
      <section className="ab-section-head">
        <span className="ab-kicker">The roster</span>
        <h1>{BUILDERS.length} builders, one routing table</h1>
        <p>
          Base44, Emergent, Floot and Bolt are the start of the list, not the end. Every tool here is
          scored on twelve capabilities so the routing engine can put it on the right workstream.
        </p>
      </section>

      <div className="ab-roster-controls">
        <input
          className="ab-input"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search by name, strength or use case…"
          aria-label="Search builders"
        />
        <div className="ab-filter-chips">
          {kinds.map((k) => (
            <button
              key={k}
              type="button"
              className={`ab-filter${kind === k ? ' is-on' : ''}`}
              onClick={() => setKind(k)}
            >
              {k}
            </button>
          ))}
        </div>
      </div>

      <div className="ab-roster-grid">
        {filtered.map((b) => (
          <BuilderCard key={b.id} builder={b} />
        ))}
      </div>
      {filtered.length === 0 && <p className="ab-empty">No builder matches that search.</p>}

      <p className="ab-price-note">{PRICE_NOTE}</p>
    </>
  );
}

function BuilderCard({ builder }: { builder: Builder }) {
  return (
    <article className="ab-builder">
      <header>
        <div>
          <h3>{builder.name}</h3>
          <span>
            {builder.vendor} · {builder.kind}
          </span>
        </div>
        <a href={builder.url} target="_blank" rel="noreferrer">
          site ↗
        </a>
      </header>
      <p className="ab-builder-tag">{builder.tagline}</p>
      <div className="ab-bestfor">
        {builder.bestFor.slice(0, 3).map((x) => (
          <span key={x}>{x}</span>
        ))}
      </div>
      <div className="ab-capbars">
        {ROSTER_CAPS.map((cap) => (
          <div className="ab-capbar" key={cap}>
            <span>{CAP_META[cap].short}</span>
            <div className="ab-bar ab-bar-sm">
              <i style={{ width: `${(builder.caps[cap] / 5) * 100}%` }} />
            </div>
          </div>
        ))}
      </div>
      <dl className="ab-specs">
        <div>
          <dt>Free</dt>
          <dd>{builder.free}</dd>
        </div>
        <div>
          <dt>Entry</dt>
          <dd>{builder.entry}</dd>
        </div>
        <div>
          <dt>Billing</dt>
          <dd>{builder.billing}</dd>
        </div>
        <div>
          <dt>Code out</dt>
          <dd>{builder.codeExport}</dd>
        </div>
      </dl>
      <p className="ab-strength">+ {builder.strengths[0]}</p>
      <p className="ab-watch">− {builder.watchouts[0]}</p>
    </article>
  );
}
