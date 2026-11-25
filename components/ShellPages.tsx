'use client';

import AppShell, { useShell } from '@/components/AppShell';
import BusinessDevPanel from '@/components/BusinessDevPanel';
import ConnectionsPanel from '@/components/ConnectionsPanel';
import OutreachPanel from '@/components/OutreachPanel';

// The existing milestone panels keep their own logic; these wrappers give them
// the signed-in shell and the active workspace so they follow the workspace
// switcher instead of always reading the default tenant.
export function BusinessDevWorkspace() {
  return (
    <AppShell>
      <BusinessDevBody />
    </AppShell>
  );
}

function BusinessDevBody() {
  const { workspace } = useShell();
  return <BusinessDevPanel key={workspace} initialWorkspace={workspace === 'default' ? '' : workspace} />;
}

export function AiConnectionsWorkspace() {
  return (
    <AppShell>
      <ConnectionsPanel />
    </AppShell>
  );
}

export function OutreachWorkspace() {
  return (
    <AppShell>
      <OutreachBody />
    </AppShell>
  );
}

function OutreachBody() {
  const { workspace } = useShell();
  return <OutreachPanel key={workspace} workspace={workspace} />;
}
