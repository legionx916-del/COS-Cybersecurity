// A workspace holds every application you are building. Each project keeps its
// own brief, checklist state and timestamps; the console derives plans from the
// brief, so nothing else needs to be stored.

import { Brief, EMPTY_BRIEF, EXAMPLE_BRIEF } from './plan';

export interface Project {
  id: string;
  brief: Brief;
  done: Record<string, boolean>;
  createdAt: number;
  updatedAt: number;
}

export interface Workspace {
  version: number;
  activeId: string;
  projects: Project[];
}

export const WORKSPACE_VERSION = 2;
export const STORAGE_KEY = 'allbuilders.workspace.v2';
export const LEGACY_KEY = 'allbuilders.project.v1';

export function createId(): string {
  return `p_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`;
}

export function makeProject(
  brief: Brief,
  done: Record<string, boolean> = {},
  now = Date.now(),
): Project {
  return {
    id: createId(),
    brief: { ...brief },
    done: { ...done },
    createdAt: now,
    updatedAt: now,
  };
}

const CLINIC_BRIEF: Brief = {
  name: 'ClinicQueue',
  oneLiner: 'Patient intake and reminders for small clinics',
  description:
    'A portal where patients book, fill intake forms and get SMS reminders, while staff see a queue and can reschedule. Small clinics, no in-house engineering, and the data rules matter more than the visuals.',
  appType: 'internal',
  stage: 'mvp',
  skill: 'nontechnical',
  budget: 'lean',
  timeline: 'flexible',
  ownCode: false,
  features: ['auth', 'admin', 'integrations'],
  integrations: 'Twilio SMS, Google Calendar',
};

export function seedWorkspace(): Workspace {
  // Fixed ids keep the server and client first render identical.
  const shiftPilot = {
    ...makeProject(EXAMPLE_BRIEF, {
      spec: true,
      metrics: true,
      tokens: true,
      auth: true,
      schema: true,
    }),
    id: 'seed-shiftpilot',
  };
  const clinic = {
    ...makeProject(CLINIC_BRIEF, { spec: true, states: true }),
    id: 'seed-clinicqueue',
  };
  return {
    version: WORKSPACE_VERSION,
    activeId: shiftPilot.id,
    projects: [shiftPilot, clinic],
  };
}

export function loadWorkspace(): Workspace | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as Workspace;
      if (parsed && Array.isArray(parsed.projects) && parsed.projects.length) {
        const projects = parsed.projects.filter((p) => p && p.id && p.brief);
        if (projects.length) {
          return {
            version: WORKSPACE_VERSION,
            activeId: parsed.activeId && projects.some((p) => p.id === parsed.activeId)
              ? parsed.activeId
              : projects[0].id,
            projects,
          };
        }
      }
    }

    // Migrate the single-project version of this console.
    const legacy = window.localStorage.getItem(LEGACY_KEY);
    if (legacy) {
      const old = JSON.parse(legacy);
      if (old && old.brief) {
        const project = makeProject({ ...EMPTY_BRIEF, ...old.brief }, old.done ?? {});
        return { version: WORKSPACE_VERSION, activeId: project.id, projects: [project] };
      }
    }
  } catch {
    // corrupt or unavailable storage: fall back to the seed workspace
  }
  return null;
}

export function saveWorkspace(workspace: Workspace): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(workspace));
  } catch {
    // quota or private mode: the workspace still works in memory
  }
}

export function exportWorkspaceJson(workspace: Workspace): string {
  return JSON.stringify(
    {
      app: 'all-builders',
      version: WORKSPACE_VERSION,
      exportedAt: new Date().toISOString(),
      projects: workspace.projects,
    },
    null,
    2,
  );
}

export function projectJson(project: Project): string {
  return JSON.stringify(
    {
      app: 'all-builders',
      version: WORKSPACE_VERSION,
      exportedAt: new Date().toISOString(),
      projects: [project],
    },
    null,
    2,
  );
}

function normaliseBrief(raw: unknown): Brief | null {
  if (!raw || typeof raw !== 'object') return null;
  const value = raw as Partial<Brief>;
  if (!value.name && !value.description && !value.oneLiner) return null;
  const features = Array.isArray(value.features)
    ? value.features.filter((f): f is Brief['features'][number] => typeof f === 'string')
    : [];
  return {
    ...EMPTY_BRIEF,
    ...value,
    features,
  };
}

// Accepts a workspace export, a single project export or a bare array of projects.
export function projectsFromImport(text: string): Project[] {
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new Error('Not valid JSON');
  }

  const record = parsed as { projects?: unknown };
  const rawList = Array.isArray(parsed)
    ? parsed
    : Array.isArray(record?.projects)
      ? record.projects
      : [parsed];

  const projects: Project[] = [];
  for (const item of rawList.slice(0, 20)) {
    const entry = item as { brief?: unknown; done?: unknown };
    const brief = normaliseBrief(entry?.brief ?? entry);
    if (!brief) continue;
    const done =
      entry?.done && typeof entry.done === 'object' && !Array.isArray(entry.done)
        ? (entry.done as Record<string, boolean>)
        : {};
    projects.push(makeProject(brief, done));
  }

  if (!projects.length) throw new Error('No projects found');
  return projects;
}
