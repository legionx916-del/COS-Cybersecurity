// Shared session types for the Omnibot Buddy console. Server and client safe.

export const SESSION_COOKIE = 'ob_session';

export interface SessionUser {
  id: string;
  email: string;
  name: string;
  is_owner: boolean;
  disabled?: boolean;
  created_at?: string;
  last_login_at?: string | null;
}

export interface Membership {
  workspace: string;
  role: Role;
  permissions: string[];
}

export type Role = 'owner' | 'admin' | 'manager' | 'analyst' | 'operator';

export const ROLES: Role[] = ['owner', 'admin', 'manager', 'analyst', 'operator'];

export const ROLE_BLURB: Record<Role, string> = {
  owner: 'Full control, including members, keys and workspace creation.',
  admin: 'Members, invitations, mailbox credentials and key rotation.',
  manager: 'Read, write, approve and send.',
  analyst: 'Research, drafting and record edits. No sending.',
  operator: 'Day-to-day sending and responses. No record edits.',
};

export interface SessionState {
  user: SessionUser;
  session_id: string;
  role_for: Record<string, Role>;
  memberships: Membership[];
  require_session: boolean;
}

export interface AuthStatus {
  identity_available: boolean;
  bootstrap_available: boolean;
  require_session?: boolean;
  detail?: string;
}
