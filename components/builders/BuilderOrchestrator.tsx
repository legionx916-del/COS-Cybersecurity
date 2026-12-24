'use client';

import React, { useEffect, useMemo, useState } from 'react';
import {
  Brief,
  EMPTY_BRIEF,
  Feature,
  buildPlan,
  handoffMarkdown,
  launchChecklist,
  planMarkdown,
  slugify,
} from '@/lib/plan';
import {
  Project,
  Workspace,
  exportWorkspaceJson,
  loadWorkspace,
  makeProject,
  projectJson,
  projectsFromImport,
  saveWorkspace,
  seedWorkspace,
} from '@/lib/workspace';
import { BriefPanel, HandoffPanel, LaunchPanel, PlanPanel, RosterPanel, WorkspacePanel } from './panels';
import { copyToClipboard, downloadText } from './utils';

type Tab = 'workspace' | 'brief' | 'plan' | 'handoffs' | 'launch' | 'roster';

const TABS: { id: Tab; label: string }[] = [
  { id: 'workspace', label: 'Workspace' },
  { id: 'brief', label: 'Brief' },
  { id: 'plan', label: 'Workstreams' },
  { id: 'handoffs', label: 'Handoffs' },
  { id: 'launch', label: 'Launch' },
  { id: 'roster', label: 'Builder roster' },
];

export default function BuilderOrchestrator() {
  const [workspace, setWorkspace] = useState<Workspace>(() => seedWorkspace());
  const [tab, setTab] = useState<Tab>('workspace');
  const [selected, setSelected] = useState<string>('scaffold');
  const [copied, setCopied] = useState('');
  const [ready, setReady] = useState(false);

  useEffect(() => {
    const loaded = loadWorkspace();
    if (loaded) setWorkspace(loaded);
    setReady(true);
  }, []);

  useEffect(() => {
    if (!ready) return;
    saveWorkspace(workspace);
  }, [workspace, ready]);

  const active =
    workspace.projects.find((p) => p.id === workspace.activeId) ?? workspace.projects[0];
  const brief = active.brief;
  const done = active.done ?? {};

  const plan = useMemo(() => buildPlan(brief), [brief]);
  const checks = useMemo(() => launchChecklist(brief, plan), [brief, plan]);
  const doneCount = checks.filter((c) => done[c.id]).length;

  useEffect(() => {
    if (!plan.workstreams.some((w) => w.id === selected)) {
      setSelected(plan.workstreams[0]?.id ?? '');
    }
  }, [plan, selected]);

  function patchActive(fn: (p: Project) => Project) {
    setWorkspace((prev) => ({
      ...prev,
      projects: prev.projects.map((p) => (p.id === prev.activeId ? fn(p) : p)),
    }));
  }

  function updateBrief<K extends keyof Brief>(key: K, value: Brief[K]) {
    patchActive((p) => ({
      ...p,
      brief: { ...p.brief, [key]: value } as Brief,
      updatedAt: Date.now(),
    }));
  }

  function toggleFeature(feature: Feature) {
    patchActive((p) => ({
      ...p,
      brief: {
        ...p.brief,
        features: p.brief.features.includes(feature)
          ? p.brief.features.filter((f) => f !== feature)
          : [...p.brief.features, feature],
      },
      updatedAt: Date.now(),
    }));
  }

  function toggleCheck(id: string) {
    patchActive((p) => ({
      ...p,
      done: { ...p.done, [id]: !p.done[id] },
      updatedAt: Date.now(),
    }));
  }

  function resetChecklist() {
    patchActive((p) => ({ ...p, done: {}, updatedAt: Date.now() }));
  }

  function openProject(id: string) {
    setWorkspace((prev) => ({ ...prev, activeId: id }));
    setTab('brief');
  }

  function newProject() {
    const project = makeProject({
      ...EMPTY_BRIEF,
      name: `Untitled application ${workspace.projects.length + 1}`,
    });
    setWorkspace((prev) => ({
      ...prev,
      projects: [...prev.projects, project],
      activeId: project.id,
    }));
    setSelected('scaffold');
    setTab('brief');
  }

  function duplicateProject(id: string) {
    const source = workspace.projects.find((p) => p.id === id);
    if (!source) return;
    const copy = makeProject({
      ...source.brief,
      name: `${source.brief.name || 'Untitled application'} copy`,
    });
    setWorkspace((prev) => ({
      ...prev,
      projects: [...prev.projects, copy],
      activeId: copy.id,
    }));
    setTab('brief');
  }

  function deleteProject(id: string) {
    const project = workspace.projects.find((p) => p.id === id);
    if (!project) return;
    const label = project.brief.name || 'Untitled application';
    if (!window.confirm(`Delete "${label}"? Its brief and checklist will be removed from this browser.`)) {
      return;
    }
    setWorkspace((prev) => {
      const remaining = prev.projects.filter((p) => p.id !== id);
      if (!remaining.length) {
        const fresh = makeProject(EMPTY_BRIEF);
        return { ...prev, projects: [fresh], activeId: fresh.id };
      }
      const activeId = remaining.some((p) => p.id === prev.activeId)
        ? prev.activeId
        : remaining[0].id;
      return { ...prev, projects: remaining, activeId };
    });
  }

  function exportPlan(id: string) {
    const project = workspace.projects.find((p) => p.id === id);
    if (!project) return;
    const projectPlan = buildPlan(project.brief);
    const projectChecks = launchChecklist(project.brief, projectPlan);
    const md = planMarkdown(
      project.brief,
      projectPlan,
      projectChecks.map((c) => ({
        id: c.id,
        title: c.title,
        checked: Boolean(project.done[c.id]),
        owner: c.owner,
      })),
    );
    downloadText(`${slugify(project.brief.name)}-plan.md`, md);
  }

  function exportProjectFile(id: string) {
    const project = workspace.projects.find((p) => p.id === id);
    if (!project) return;
    downloadText(`${slugify(project.brief.name)}.json`, projectJson(project), 'application/json');
  }

  function exportWorkspaceFile() {
    downloadText('all-builders-workspace.json', exportWorkspaceJson(workspace), 'application/json');
  }

  function importWorkspaceFile(file: File) {
    const reader = new FileReader();
    reader.onload = () => {
      try {
        const imported = projectsFromImport(String(reader.result || ''));
        setWorkspace((prev) => ({
          ...prev,
          projects: [...prev.projects, ...imported],
          activeId: imported[0].id,
        }));
        setTab('workspace');
      } catch {
        window.alert('That file did not contain an All Builders project or workspace export.');
      }
    };
    reader.readAsText(file);
  }

  async function copyText(text: string, key: string) {
    await copyToClipboard(text);
    setCopied(key);
    window.setTimeout(() => setCopied((c) => (c === key ? '' : c)), 2000);
  }

  const selectedWorkstream =
    plan.workstreams.find((w) => w.id === selected) ?? plan.workstreams[0];

  return (
    <div className="ab-shell">
      <header className="ab-topbar">
        <div className="ab-topbar-inner">
          <div className="ab-brand">
            <span className="ab-brand-mark">AB</span>
            <div>
              <span className="ab-brand-name">ALL BUILDERS</span>
              <span className="ab-brand-sub">
                {workspace.projects.length} application{workspace.projects.length === 1 ? '' : 's'} in
                this workspace
              </span>
            </div>
          </div>
          <div className="ab-topbar-right">
            <select
              className="ab-switcher"
              value={workspace.activeId}
              onChange={(e) => setWorkspace((prev) => ({ ...prev, activeId: e.target.value }))}
              aria-label="Active application"
            >
              {workspace.projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.brief.name || 'Untitled application'}
                </option>
              ))}
            </select>
            <button type="button" className="ab-btn ab-btn-small" onClick={newProject}>
              + New
            </button>
            <button
              type="button"
              className="ab-btn ab-btn-ghost ab-btn-small"
              onClick={() => exportPlan(active.id)}
            >
              ↓ Plan
            </button>
          </div>
        </div>
        <nav className="ab-tabs" aria-label="Sections">
          {TABS.map((t) => (
            <button
              key={t.id}
              type="button"
              className={`ab-tab${tab === t.id ? ' is-active' : ''}`}
              aria-current={tab === t.id ? 'page' : undefined}
              onClick={() => setTab(t.id)}
            >
              {t.label}
              {t.id === 'workspace' && <span className="ab-tab-badge">{workspace.projects.length}</span>}
              {t.id === 'plan' && <span className="ab-tab-badge">{plan.workstreams.length}</span>}
              {t.id === 'launch' && (
                <span className="ab-tab-badge">
                  {doneCount}/{checks.length}
                </span>
              )}
            </button>
          ))}
        </nav>
      </header>

      <main className="ab-main">
        {tab === 'workspace' && (
          <WorkspacePanel
            projects={workspace.projects}
            activeId={workspace.activeId}
            onOpen={openProject}
            onNew={newProject}
            onDuplicate={duplicateProject}
            onDelete={deleteProject}
            onImportFile={importWorkspaceFile}
            onExportWorkspace={exportWorkspaceFile}
            onExportProject={exportProjectFile}
            onExportPlan={exportPlan}
          />
        )}

        {tab === 'brief' && (
          <BriefPanel
            brief={brief}
            plan={plan}
            onChange={updateBrief}
            onToggleFeature={toggleFeature}
            onReset={() => {
              patchActive((p) => ({
                ...p,
                brief: { ...EMPTY_BRIEF, name: p.brief.name },
                done: {},
                updatedAt: Date.now(),
              }));
              setTab('brief');
            }}
            onNext={() => setTab('plan')}
          />
        )}

        {tab === 'plan' && (
          <PlanPanel
            brief={brief}
            plan={plan}
            copied={copied}
            onCopy={copyText}
            onOpenHandoffs={(id) => {
              setSelected(id);
              setTab('handoffs');
            }}
          />
        )}

        {tab === 'handoffs' && selectedWorkstream && (
          <HandoffPanel
            brief={brief}
            plan={plan}
            selectedId={selectedWorkstream.id}
            onSelect={setSelected}
            copied={copied}
            onCopy={copyText}
            onDownload={() => {
              downloadText(
                `${slugify(brief.name)}-${selectedWorkstream.id}-handoff.md`,
                handoffMarkdown(brief, selectedWorkstream),
              );
            }}
            onDownloadAll={() => exportPlan(active.id)}
          />
        )}

        {tab === 'launch' && (
          <LaunchPanel
            brief={brief}
            plan={plan}
            checks={checks}
            done={done}
            onToggle={toggleCheck}
            onReset={resetChecklist}
          />
        )}

        {tab === 'roster' && <RosterPanel />}
      </main>

      <footer className="ab-footer">
        <div>
          <strong>Deterministic routing, no vendor APIs.</strong> The console plans the work, writes the
          handoff packets and tracks the launch. You still bring your own accounts and paste the packets
          into each builder.
        </div>
        <div>
          Workspace data lives in this browser — export it to back up or move machines. Entry prices
          checked November 2026; confirm on the vendor page before you buy.
        </div>
      </footer>
    </div>
  );
}
