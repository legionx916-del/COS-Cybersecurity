'use client';

import { useEffect, useMemo, useRef, useState } from 'react';
import styles from './compliance.module.css';
import { CONTROL_LIBRARY, PRACTICE_GROUPS } from '@/lib/compliance/controls';
import {
  DEFAULT_INTAKE,
  FRAMEWORK_META,
  FRAMEWORK_ORDER,
  type Assessment,
  type DataType,
  type Framework,
  type Intake,
  type PracticeKey,
  type ScopedControl,
} from '@/lib/compliance/types';
import {
  INDUSTRY_LABEL,
  SIZE_LABEL,
  generateAssessment,
  normalizeIntake,
  refsFor,
  suggestFrameworks,
  toMarkdown,
} from '@/lib/compliance/engine';

const STORAGE_KEY = 'aria.compliance.intake.v1';

const DATA_TYPES: { key: DataType; label: string; hint: string }[] = [
  { key: 'phi', label: 'PHI / health data', hint: 'Diagnosis, treatment, claims, clinical records' },
  { key: 'pii', label: 'Personal data (PII)', hint: 'Names, emails, addresses, account data' },
  { key: 'payment', label: 'Card / payment data', hint: 'PAN, bank details, transaction records' },
  { key: 'biometric', label: 'Biometrics', hint: 'Face, fingerprint, voice, behavioral' },
  { key: 'children', label: "Children's data", hint: 'Users under 13 (COPPA) or 16 (GDPR)' },
  { key: 'secrets', label: 'Customer secrets / IP', hint: 'Source code, credentials, trade secrets' },
];

const STATUS_LABEL: Record<string, string> = {
  applies: 'APPLIES',
  conditional: 'REVIEW',
  'not-selected': 'NOT IN SCOPE',
};

const PRIORITY_LABEL: Record<number, string> = {
  1: 'P1 · blocking',
  2: 'P2 · core',
  3: 'P3 · maturity',
};

function cloneIntake(): Intake {
  return {
    ...DEFAULT_INTAKE,
    dataTypes: [...DEFAULT_INTAKE.dataTypes],
    frameworks: [...DEFAULT_INTAKE.frameworks],
    practices: { ...DEFAULT_INTAKE.practices },
  };
}

function slugify(value: string): string {
  return (
    value
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-|-$/g, '') || 'organization'
  );
}

function downloadFile(filename: string, content: string, type: string) {
  const blob = new Blob([content], { type });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}

export default function ComplianceGenerator() {
  const [intake, setIntake] = useState<Intake>(cloneIntake);
  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [generated, setGenerated] = useState(false);
  const [hydrated, setHydrated] = useState(false);
  const [filter, setFilter] = useState<'all' | 'gap' | 'in-place'>('all');
  const [tab, setTab] = useState<'controls' | 'risks' | 'roadmap' | 'evidence'>('controls');
  const [expanded, setExpanded] = useState<string[]>([]);
  const [copied, setCopied] = useState(false);
  const resultsRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    try {
      const raw = window.localStorage.getItem(STORAGE_KEY);
      if (raw) setIntake(normalizeIntake(JSON.parse(raw)));
    } catch {
      // Ignore malformed or unavailable storage; the defaults remain usable.
    }
    setHydrated(true);
  }, []);

  useEffect(() => {
    if (!hydrated) return;
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(intake));
    } catch {
      // Storage may be blocked; the app still works in memory.
    }
  }, [intake, hydrated]);

  const assessment = useMemo(() => generateAssessment(intake), [intake]);
  const suggested = useMemo(() => suggestFrameworks(intake), [intake]);
  const missingSuggested = suggested.filter((framework) => !intake.frameworks.includes(framework));
  const checkedCount = Object.values(intake.practices).filter(Boolean).length;
  const totalPractices = Object.keys(intake.practices).length;

  const update = <K extends keyof Intake>(key: K, value: Intake[K]) =>
    setIntake((previous) => ({ ...previous, [key]: value }));

  const toggleFramework = (framework: Framework) => {
    setIntake((previous) => {
      const has = previous.frameworks.includes(framework);
      const frameworks = has
        ? previous.frameworks.filter((item) => item !== framework)
        : [...previous.frameworks, framework];
      return { ...previous, frameworks };
    });
  };

  const togglePractice = (key: PracticeKey) => {
    setIntake((previous) => ({
      ...previous,
      practices: { ...previous.practices, [key]: !previous.practices[key] },
    }));
  };

  const toggleDataType = (key: DataType) => {
    setIntake((previous) => {
      const has = previous.dataTypes.includes(key);
      const dataTypes = has
        ? previous.dataTypes.filter((item) => item !== key)
        : [...previous.dataTypes, key];
      return { ...previous, dataTypes };
    });
  };

  const toggleExpanded = (key: string) =>
    setExpanded((previous) =>
      previous.includes(key) ? previous.filter((item) => item !== key) : [...previous, key],
    );

  const generate = () => {
    setGenerated(true);
    setStep(3);
    setFilter('all');
    setTab('controls');
    window.setTimeout(() => resultsRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' }), 60);
  };

  const editProfile = () => {
    setStep(1);
    window.scrollTo({ top: 0, behavior: 'smooth' });
  };

  const markdown = () => toMarkdown(intake, assessment);
  const baseFilename = slugify(intake.orgName || 'organization');

  const exportMarkdown = () =>
    downloadFile(`${baseFilename}-compliance-plan.md`, markdown(), 'text/markdown;charset=utf-8');

  const exportJson = () =>
    downloadFile(
      `${baseFilename}-compliance-plan.json`,
      JSON.stringify({ intake, assessment }, null, 2),
      'application/json',
    );

  const copySummary = async () => {
    try {
      await navigator.clipboard.writeText(markdown());
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2200);
    } catch {
      setCopied(false);
    }
  };

  const reset = () => {
    if (!window.confirm('Clear your saved profile, control answers, and generated plan?')) return;
    try {
      window.localStorage.removeItem(STORAGE_KEY);
    } catch {
      // Nothing to clear if storage is unavailable.
    }
    setIntake(cloneIntake());
    setGenerated(false);
    setStep(1);
    setExpanded([]);
    window.scrollTo({ top: 0, behavior: 'smooth' });
  };

  const controls =
    filter === 'all'
      ? assessment.controls
      : assessment.controls.filter((control) => control.status === filter);

  const gapControls = assessment.controls.filter((control) => control.status === 'gap');

  const circumference = 2 * Math.PI * 54;

  return (
    <div className={styles.shell}>
      <header className={`${styles.topbar} ${styles.noPrint}`}>
        <div className={styles.brand}>
          <span className={styles.brandMark}>A</span>
          <div>
            <p className={styles.brandName}>ARIA</p>
            <p className={styles.brandSub}>Legion COS · Compliance Architecture</p>
          </div>
        </div>
        <div className={styles.topMeta}>
          <span className={styles.engineState}>
            <span className={styles.dot} /> ENGINE ONLINE
          </span>
          <a className={styles.textLink} href="/console">
            Quantum console →
          </a>
        </div>
      </header>

      <main className={styles.main}>
        <section className={`${styles.hero} ${styles.noPrint}`}>
          <p className={styles.eyebrow}>HIPAA · SOC 2 · GDPR</p>
          <h1 className={styles.title}>
            Describe what you need to protect.
            <br />
            <span>Get the architecture, controls, and evidence plan.</span>
          </h1>
          <p className={styles.lede}>
            ARIA turns your profile into a scoped control plan with real citations, a prioritized gap
            register, and a 90-day remediation sequence an assessor can follow.
          </p>
          <div className={styles.disclaimer}>
            <strong>Readiness aid, not certification.</strong> This generates a plan from your answers. It
            is not an audit opinion, a certification, or legal advice — those come from an independent
            assessor, auditor, or regulator.
          </div>
        </section>

        <nav className={`${styles.steps} ${styles.noPrint}`} aria-label="Progress">
          {[
            { id: 1, label: 'Profile', hint: 'What you protect' },
            { id: 2, label: 'Controls', hint: 'What you evidence today' },
            { id: 3, label: 'Architecture', hint: 'Controls, risks, roadmap' },
          ].map((item) => {
            const id = item.id as 1 | 2 | 3;
            const active = step === id;
            const reachable = id === 1 || id === 2 || generated;
            return (
              <button
                key={item.id}
                type="button"
                className={`${styles.step} ${active ? styles.stepActive : ''} ${
                  reachable ? '' : styles.stepLocked
                }`}
                onClick={() => reachable && setStep(id)}
                aria-current={active ? 'step' : undefined}
              >
                <span className={styles.stepNum}>0{item.id}</span>
                <span>
                  <span className={styles.stepLabel}>{item.label}</span>
                  <span className={styles.stepHint}>{item.hint}</span>
                </span>
              </button>
            );
          })}
        </nav>

        {step === 1 && (
          <section className={`${styles.panel} ${styles.noPrint}`} aria-label="Organization profile">
            <div className={styles.field}>
              <label className={styles.label} htmlFor="scope">
                What do you need to protect?
              </label>
              <p className={styles.help}>
                Write it the way you would brief a security lead: product, data, customers, hosting, and
                any AI features.
              </p>
              <textarea
                id="scope"
                className={styles.textarea}
                rows={3}
                value={intake.scope}
                placeholder="e.g. Patient scheduling SaaS for 40 clinics. We store PHI in AWS, send appointment SMS through a processor, and run an AI triage assistant on support tickets."
                onChange={(event) => update('scope', event.target.value)}
              />
            </div>

            <div className={styles.grid3}>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="orgName">
                  Organization
                </label>
                <input
                  id="orgName"
                  className={styles.input}
                  value={intake.orgName}
                  placeholder="Acme Health"
                  onChange={(event) => update('orgName', event.target.value)}
                />
              </div>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="industry">
                  Industry
                </label>
                <select
                  id="industry"
                  className={styles.select}
                  value={intake.industry}
                  onChange={(event) => update('industry', event.target.value as Intake['industry'])}
                >
                  {Object.entries(INDUSTRY_LABEL).map(([value, label]) => (
                    <option key={value} value={value}>
                      {label}
                    </option>
                  ))}
                </select>
              </div>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="size">
                  Headcount
                </label>
                <select
                  id="size"
                  className={styles.select}
                  value={intake.size}
                  onChange={(event) => update('size', event.target.value as Intake['size'])}
                >
                  {Object.entries(SIZE_LABEL).map(([value, label]) => (
                    <option key={value} value={value}>
                      {label}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <div className={styles.grid2}>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="deployment">
                  Where the data lives
                </label>
                <select
                  id="deployment"
                  className={styles.select}
                  value={intake.deployment}
                  onChange={(event) => update('deployment', event.target.value as Intake['deployment'])}
                >
                  <option value="cloud">Public cloud (AWS / Azure / GCP)</option>
                  <option value="onprem">On-premise / private data center</option>
                  <option value="hybrid">Hybrid</option>
                </select>
              </div>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="hipaaRole">
                  HIPAA role
                </label>
                <select
                  id="hipaaRole"
                  className={styles.select}
                  value={intake.hipaaRole}
                  onChange={(event) => update('hipaaRole', event.target.value as Intake['hipaaRole'])}
                >
                  <option value="none">Not a covered entity or business associate</option>
                  <option value="covered-entity">Covered entity (provider, plan, clearinghouse)</option>
                  <option value="business-associate">Business associate (vendor to healthcare)</option>
                  <option value="unsure">Unsure</option>
                </select>
              </div>
            </div>

            <fieldset className={styles.fieldset}>
              <legend className={styles.label}>Data classes in scope</legend>
              <p className={styles.help}>Select every category you create, receive, or transmit.</p>
              <div className={styles.chipGrid}>
                {DATA_TYPES.map((item) => {
                  const active = intake.dataTypes.includes(item.key);
                  return (
                    <button
                      key={item.key}
                      type="button"
                      className={`${styles.chip} ${active ? styles.chipActive : ''}`}
                      onClick={() => toggleDataType(item.key)}
                      aria-pressed={active}
                    >
                      <span className={styles.chipTitle}>{item.label}</span>
                      <span className={styles.chipHint}>{item.hint}</span>
                    </button>
                  );
                })}
              </div>
            </fieldset>

            <label className={styles.switchRow} htmlFor="euData">
              <span>
                <span className={styles.switchLabel}>EU / EEA data subjects</span>
                <span className={styles.switchHint}>
                  Anyone in the EU/EEA whose data you process, offer services to, or track.
                </span>
              </span>
              <input
                id="euData"
                type="checkbox"
                className={styles.switch}
                checked={intake.euDataSubjects}
                onChange={(event) => update('euDataSubjects', event.target.checked)}
              />
            </label>

            <div className={styles.field}>
              <span className={styles.label}>Frameworks to generate</span>
              <p className={styles.help}>
                Recommended for your profile: {suggested.map((f) => FRAMEWORK_META[f].short).join(', ')}.
                Select at least one.
              </p>
              {missingSuggested.length > 0 && (
                <div className={styles.suggestBar}>
                  <span>
                    Your answers suggest adding{' '}
                    <strong>{missingSuggested.map((f) => FRAMEWORK_META[f].short).join(' + ')}</strong>.
                  </span>
                  <button
                    type="button"
                    className={styles.smallButton}
                    onClick={() =>
                      update('frameworks', FRAMEWORK_ORDER.filter((f) =>
                        [...intake.frameworks, ...missingSuggested].includes(f),
                      ))
                    }
                  >
                    Add suggested
                  </button>
                </div>
              )}
              <div className={styles.frameworkGrid}>
                {FRAMEWORK_ORDER.map((framework) => {
                  const active = intake.frameworks.includes(framework);
                  const count = CONTROL_LIBRARY.filter(
                    (control) => (control.refs[framework]?.length ?? 0) > 0,
                  ).length;
                  return (
                    <button
                      key={framework}
                      type="button"
                      className={`${styles.framework} ${styles[`accent${framework}`]} ${
                        active ? styles.frameworkActive : ''
                      }`}
                      onClick={() => toggleFramework(framework)}
                      aria-pressed={active}
                    >
                      <span className={styles.frameworkTop}>
                        <span className={styles.frameworkShort}>{FRAMEWORK_META[framework].short}</span>
                        {suggested.includes(framework) && (
                          <span className={styles.recommended}>Recommended</span>
                        )}
                        <span className={styles.checkboxVisual} aria-hidden="true">
                          {active ? '✓' : ''}
                        </span>
                      </span>
                      <span className={styles.frameworkName}>{FRAMEWORK_META[framework].name}</span>
                      <span className={styles.frameworkTag}>{FRAMEWORK_META[framework].tagline}</span>
                      <span className={styles.frameworkCount}>{count} controls in library</span>
                    </button>
                  );
                })}
              </div>
            </div>

            <div className={styles.actions}>
              <span className={styles.actionNote}>
                {intake.frameworks.length === 0
                  ? 'Select at least one framework to continue.'
                  : `${intake.frameworks.length} framework${intake.frameworks.length > 1 ? 's' : ''} selected`}
              </span>
              <button
                type="button"
                className={styles.primaryButton}
                onClick={() => {
                  setStep(2);
                  window.scrollTo({ top: 0, behavior: 'smooth' });
                }}
                disabled={intake.frameworks.length === 0}
              >
                Continue to controls →
              </button>
            </div>
          </section>
        )}

        {step === 2 && (
          <section className={`${styles.panel} ${styles.noPrint}`} aria-label="Control self-assessment">
            <div className={styles.panelHeading}>
              <div>
                <h2 className={styles.h2}>What can you evidence today?</h2>
                <p className={styles.help}>
                  Check only what you can prove with a document, configuration, or log. Everything
                  unchecked becomes a gap with an owner, a risk score, and a due date in the plan.
                </p>
              </div>
              <span className={styles.counter}>
                {checkedCount} / {totalPractices} evidenced
              </span>
            </div>

            <div className={styles.practiceGroups}>
              {PRACTICE_GROUPS.map((group) => {
                const groupChecked = group.items.filter((item) => intake.practices[item.key]).length;
                return (
                  <div key={group.group} className={styles.practiceGroup}>
                    <div className={styles.practiceHeader}>
                      <h3 className={styles.h3}>{group.group}</h3>
                      <span className={styles.groupCount}>
                        {groupChecked}/{group.items.length}
                      </span>
                    </div>
                    <p className={styles.groupHint}>{group.hint}</p>
                    {group.items.map((item) => (
                      <label key={item.key} className={styles.practice} htmlFor={`practice-${item.key}`}>
                        <input
                          id={`practice-${item.key}`}
                          type="checkbox"
                          className={styles.practiceInput}
                          checked={intake.practices[item.key]}
                          onChange={() => togglePractice(item.key)}
                        />
                        <span className={styles.practiceBox} aria-hidden="true" />
                        <span className={styles.practiceText}>
                          <span className={styles.practiceLabel}>{item.label}</span>
                          <span className={styles.practiceHint}>{item.hint}</span>
                        </span>
                      </label>
                    ))}
                  </div>
                );
              })}
            </div>

            <div className={styles.actions}>
              <button type="button" className={styles.ghostButton} onClick={() => setStep(1)}>
                ← Back to profile
              </button>
              <button type="button" className={styles.primaryButton} onClick={generate}>
                Generate architecture →
              </button>
            </div>
          </section>
        )}

        {step === 3 && generated && (
          <div ref={resultsRef} className={styles.results}>
            <section className={styles.summary}>
              <div className={styles.scoreCard}>
                <div className={styles.ringWrap}>
                  <svg viewBox="0 0 128 128" className={styles.ring} role="img" aria-label={`Readiness ${assessment.score} percent`}>
                    <circle cx="64" cy="64" r="54" className={styles.ringTrack} />
                    <circle
                      cx="64"
                      cy="64"
                      r="54"
                      className={styles.ringFill}
                      strokeDasharray={circumference}
                      strokeDashoffset={circumference - (assessment.score / 100) * circumference}
                    />
                  </svg>
                  <div className={styles.ringLabel}>
                    <span className={styles.ringValue}>{assessment.score}%</span>
                    <span className={styles.ringCaption}>evidenced</span>
                  </div>
                </div>
                <div>
                  <p className={styles.eyebrow}>Readiness snapshot</p>
                  <h2 className={styles.h2}>{intake.orgName.trim() || 'Your organization'}</h2>
                  <p className={styles.summaryLine}>
                    {assessment.inPlace} of {assessment.controls.length} applicable controls evidenced ·{' '}
                    {assessment.gaps} open gaps
                  </p>
                  <p className={styles.summaryLine}>
                    {assessment.risks.filter((risk) => risk.severity === 'critical').length} critical risks ·{' '}
                    {assessment.evidenceCount} evidence artifacts to assemble
                  </p>
                  <div className={styles.frameworkBars}>
                    {assessment.frameworkScores.map((entry) => (
                      <div key={entry.framework} className={styles.barRow}>
                        <span className={styles.barLabel}>{FRAMEWORK_META[entry.framework].short}</span>
                        <span className={styles.barTrack}>
                          <span
                            className={`${styles.barFill} ${styles[`bar${entry.framework}`]}`}
                            style={{ width: `${entry.score}%` }}
                          />
                        </span>
                        <span className={styles.barValue}>
                          {entry.score}% · {entry.gaps} gaps
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              </div>

              <div className={styles.actions}>
                <button type="button" className={styles.ghostButton} onClick={editProfile}>
                  Edit profile
                </button>
                <button type="button" className={styles.ghostButton} onClick={() => setStep(2)}>
                  Update controls
                </button>
                <button type="button" className={styles.ghostButton} onClick={() => window.print()}>
                  Print / save PDF
                </button>
                <button type="button" className={styles.ghostButton} onClick={exportMarkdown}>
                  Download Markdown
                </button>
                <button type="button" className={styles.ghostButton} onClick={exportJson}>
                  Download JSON
                </button>
                <button type="button" className={styles.ghostButton} onClick={copySummary}>
                  {copied ? 'Copied ✓' : 'Copy plan'}
                </button>
                <button type="button" className={styles.ghostButtonDanger} onClick={reset}>
                  Reset
                </button>
              </div>
            </section>

            <section aria-label="Scope determination">
              <h2 className={styles.sectionTitle}>Scope determination</h2>
              <div className={styles.scopeGrid}>
                {assessment.scope.map((finding) => (
                  <article
                    key={finding.framework}
                    className={`${styles.scopeCard} ${styles[`scope${finding.status.replace('-', '')}`]}`}
                  >
                    <div className={styles.scopeTop}>
                      <span className={styles.scopeFramework}>
                        {FRAMEWORK_META[finding.framework].short}
                      </span>
                      <span className={styles.scopeStatus}>{STATUS_LABEL[finding.status]}</span>
                    </div>
                    <h3 className={styles.scopeHeadline}>{finding.headline}</h3>
                    <ul className={styles.scopeList}>
                      {finding.details.map((detail) => (
                        <li key={detail}>{detail}</li>
                      ))}
                    </ul>
                  </article>
                ))}
              </div>
            </section>

            <div className={`${styles.tabBar} ${styles.noPrint}`} role="tablist" aria-label="Plan sections">
              {[
                { id: 'controls', label: `Controls (${assessment.controls.length})` },
                { id: 'risks', label: `Risk register (${assessment.risks.length})` },
                { id: 'roadmap', label: '90-day roadmap' },
                { id: 'evidence', label: `Evidence (${gapControls.length})` },
              ].map((item) => (
                <button
                  key={item.id}
                  type="button"
                  role="tab"
                  aria-selected={tab === item.id}
                  className={`${styles.tab} ${tab === item.id ? styles.tabActive : ''}`}
                  onClick={() => setTab(item.id as typeof tab)}
                >
                  {item.label}
                </button>
              ))}
            </div>

            {tab === 'controls' && (
              <section className={styles.tabPanel} aria-label="Control plan">
                <div className={`${styles.filterRow} ${styles.noPrint}`}>
                  {(['all', 'gap', 'in-place'] as const).map((value) => (
                    <button
                      key={value}
                      type="button"
                      className={`${styles.filter} ${filter === value ? styles.filterActive : ''}`}
                      onClick={() => setFilter(value)}
                    >
                      {value === 'all' ? 'All' : value === 'gap' ? 'Open gaps' : 'In place'}
                    </button>
                  ))}
                  <span className={styles.filterNote}>
                    {controls.length} control{controls.length === 1 ? '' : 's'} shown
                  </span>
                </div>

                <div className={styles.controlList}>
                  {controls.map((control) => (
                    <ControlRow
                      key={control.key}
                      control={control}
                      expanded={expanded.includes(control.key)}
                      onToggle={() => toggleExpanded(control.key)}
                      onStatus={() => togglePractice(control.practice)}
                    />
                  ))}
                  {controls.length === 0 && <p className={styles.empty}>Nothing in this filter.</p>}
                </div>
              </section>
            )}

            {tab === 'risks' && (
              <section className={styles.tabPanel} aria-label="Risk register">
                <p className={styles.help}>
                  Each open gap is scored 1–9 using control priority, data sensitivity, and organization
                  size. Treatment starts with the first implementation step.
                </p>
                {assessment.risks.length === 0 ? (
                  <p className={styles.empty}>No open gaps. Keep the evidence current.</p>
                ) : (
                  <div className={styles.riskList}>
                    {assessment.risks.map((risk) => (
                      <article key={risk.id} className={styles.riskRow}>
                        <div className={`${styles.severity} ${styles[`sev${risk.severity}`]}`}>
                          <span>{risk.severity}</span>
                          <strong>{risk.score}/9</strong>
                        </div>
                        <div className={styles.riskBody}>
                          <h3 className={styles.riskTitle}>{risk.title}</h3>
                          <p className={styles.riskText}>{risk.consequence}</p>
                          <p className={styles.riskMitigation}>
                            <span>Mitigation</span> {risk.mitigation}
                          </p>
                          <div className={styles.tagRow}>
                            {risk.frameworks.map((framework) => (
                              <span key={framework} className={styles.tag}>
                                {FRAMEWORK_META[framework].short}
                              </span>
                            ))}
                            <span className={styles.tagMuted}>control: {risk.controlKey}</span>
                          </div>
                        </div>
                      </article>
                    ))}
                  </div>
                )}
              </section>
            )}

            {tab === 'roadmap' && (
              <section className={styles.tabPanel} aria-label="90-day roadmap">
                <div className={styles.phaseGrid}>
                  {assessment.roadmap.map((phase) => (
                    <article key={phase.window} className={styles.phase}>
                      <h3 className={styles.phaseWindow}>{phase.window}</h3>
                      <p className={styles.phaseGoal}>{phase.goal}</p>
                      {phase.items.length === 0 ? (
                        <p className={styles.empty}>No open items in this phase.</p>
                      ) : (
                        <ul className={styles.phaseList}>
                          {phase.items.map((item) => (
                            <li key={item.controlKey}>
                              <span className={styles.phaseItemTitle}>{item.title}</span>
                              <span className={styles.phaseRefs}>{item.refs}</span>
                            </li>
                          ))}
                        </ul>
                      )}
                    </article>
                  ))}
                </div>
              </section>
            )}

            {tab === 'evidence' && (
              <section className={styles.tabPanel} aria-label="Evidence checklist">
                <p className={styles.help}>
                  Assemble these artifacts as you close each gap. Store them where an assessor can read
                  them without asking you for context.
                </p>
                {gapControls.length === 0 ? (
                  <p className={styles.empty}>No open gaps. Evidence is complete for this scope.</p>
                ) : (
                  <div className={styles.evidenceList}>
                    {gapControls.map((control) => (
                      <article key={control.key} className={styles.evidenceRow}>
                        <div>
                          <h3 className={styles.evidenceTitle}>{control.title}</h3>
                          <p className={styles.evidenceRefs}>{refsFor(control)}</p>
                        </div>
                        <ul className={styles.evidenceItems}>
                          {control.evidence.map((item) => (
                            <li key={item}>{item}</li>
                          ))}
                        </ul>
                      </article>
                    ))}
                  </div>
                )}
              </section>
            )}

            <footer className={styles.footer}>
              <p>
                Generated {new Date(assessment.generatedAt).toLocaleString()} · ARIA / Legion COS
                Cybersecurity System Generator · Built by Michael Lopez.
              </p>
              <p>
                This plan is a readiness aid. It does not certify compliance, does not constitute legal
                advice, and does not replace an independent assessor or supervisory authority review.
              </p>
              <div className={styles.footerLinks}>
                <a href="/console">Quantum console</a>
                <button type="button" className={styles.textButton} onClick={reset}>
                  Clear saved data
                </button>
              </div>
            </footer>
          </div>
        )}
      </main>
    </div>
  );
}

function ControlRow({
  control,
  expanded,
  onToggle,
  onStatus,
}: {
  control: ScopedControl;
  expanded: boolean;
  onToggle: () => void;
  onStatus: () => void;
}) {
  return (
    <article className={`${styles.control} ${expanded ? styles.controlOpen : ''}`}>
      <button type="button" className={styles.controlHead} onClick={onToggle} aria-expanded={expanded}>
        <span
          className={`${styles.status} ${control.status === 'in-place' ? styles.statusGood : styles.statusGap}`}
        >
          {control.status === 'in-place' ? 'IN PLACE' : 'GAP'}
        </span>
        <span className={styles.controlMain}>
          <span className={styles.controlTitle}>{control.title}</span>
          <span className={styles.controlRefs}>{refsFor(control)}</span>
        </span>
        <span className={styles.controlPriority}>{PRIORITY_LABEL[control.priority]}</span>
        <span className={styles.chevron} aria-hidden="true">
          {expanded ? '−' : '+'}
        </span>
      </button>

      {expanded && (
        <div className={styles.controlBody}>
          <p className={styles.objective}>{control.objective}</p>
          <div className={styles.controlColumns}>
            <div>
              <h4 className={styles.miniHeading}>Implementation</h4>
              <ol className={styles.implSteps}>
                {control.implementation.map((step) => (
                  <li key={step}>{step}</li>
                ))}
              </ol>
            </div>
            <div>
              <h4 className={styles.miniHeading}>Evidence to retain</h4>
              <ul className={styles.evidenceMini}>
                {control.evidence.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
              <div className={styles.controlActions}>
                <button type="button" className={styles.smallButton} onClick={onStatus}>
                  {control.status === 'in-place' ? 'Mark as gap' : 'Mark as in place'}
                </button>
              </div>
            </div>
          </div>
          <div className={styles.tagRow}>
            {control.frameworks.map((framework) => (
              <span key={framework} className={styles.tag}>
                {FRAMEWORK_META[framework].short} · {(control.refs[framework] ?? []).join(', ')}
              </span>
            ))}
          </div>
        </div>
      )}
    </article>
  );
}
