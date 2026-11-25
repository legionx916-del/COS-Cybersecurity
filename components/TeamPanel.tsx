'use client';

import { useCallback, useEffect, useState } from 'react';
import AppShell, { useShell } from '@/components/AppShell';
import { api, ApiError, formatDate } from '@/lib/client';
import { ROLES, ROLE_BLURB, type Role } from '@/lib/session';

interface Member {
  user_id: string;
  email: string;
  name: string;
  role: Role;
  created_at: string;
  permissions?: string[];
}

interface Invitation {
  id: string;
  email: string;
  role: Role;
  created_at: string;
  expires_at: string;
  accepted_at?: string;
  revoked_at?: string;
  expired: boolean;
}

export default function TeamPanel() {
  return (
    <AppShell>
      <TeamBody />
    </AppShell>
  );
}

function TeamBody() {
  const { session, workspace, workspaces } = useShell();
  const [members, setMembers] = useState<Member[] | null>(null);
  const [invitations, setInvitations] = useState<Invitation[]>([]);
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<Role>('analyst');
  const [newName, setNewName] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [redeemToken, setRedeemToken] = useState('');
  const [inviteToken, setInviteToken] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [forbidden, setForbidden] = useState(false);

  const workspaceName = workspaces.find((item) => item.id === workspace)?.name ?? workspace;
  const myRole = session.role_for[workspace];

  const load = useCallback(async () => {
    try {
      const [memberData, invitationData] = await Promise.all([
        api<{ members: Member[] }>(`workspaces/${workspace}/members`),
        api<{ invitations: Invitation[] }>(`workspaces/${workspace}/invitations`),
      ]);
      setMembers(memberData.members ?? []);
      setInvitations(invitationData.invitations ?? []);
      setForbidden(false);
      setError(null);
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        setForbidden(true);
        setMembers([]);
        setError(null);
      } else {
        setError((err as Error).message);
      }
    }
  }, [workspace]);

  useEffect(() => {
    void load();
  }, [load]);

  async function invite(event: React.FormEvent) {
    event.preventDefault();
    setBusy('invite');
    setError(null);
    setNotice(null);
    setInviteToken('');
    try {
      const data = await api<{ invitation: Invitation; token: string }>(`workspaces/${workspace}/members/invite`, {
        method: 'POST',
        body: JSON.stringify({ email: email.trim(), role }),
      });
      setInviteToken(data.token);
      setEmail('');
      setNotice(`Invitation created for ${data.invitation.email} as ${data.invitation.role}. Share the one-time token below.`);
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  async function createAccount(event: React.FormEvent) {
    event.preventDefault();
    setBusy('account');
    setError(null);
    setNotice(null);
    try {
      await api('auth/users', {
        method: 'POST',
        body: JSON.stringify({ email: email.trim(), name: newName.trim() || email.trim(), password: newPassword, is_owner: false }),
      });
      setNotice(`Account created for ${email.trim()}. Share the temporary password, then invite them below.`);
      setNewName('');
      setNewPassword('');
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  async function redeemInvitation(event: React.FormEvent) {
    event.preventDefault();
    setBusy('redeem');
    setError(null);
    setNotice(null);
    try {
      await api('auth/invitations/accept', { method: 'POST', body: JSON.stringify({ token: redeemToken.trim() }) });
      setRedeemToken('');
      setNotice('Invitation accepted. The workspace is now in your switcher.');
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  async function setMemberRole(member: Member, next: Role) {
    setBusy(member.user_id);
    setError(null);
    setNotice(null);
    try {
      await api(`workspaces/${workspace}/members/${member.user_id}`, {
        method: 'PATCH',
        body: JSON.stringify({ role: next }),
      });
      setNotice(`${member.email} is now ${next}.`);
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  async function removeMember(member: Member) {
    setBusy(member.user_id);
    setError(null);
    setNotice(null);
    try {
      await api(`workspaces/${workspace}/members/${member.user_id}`, { method: 'DELETE' });
      setNotice(`${member.email} was removed from ${workspaceName}.`);
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-xl font-semibold text-zinc-100">Team</h1>
        <p className="mt-1 text-xs text-zinc-500">
          Members of <span className="text-zinc-300">{workspaceName}</span>. Your role: <span className="text-zinc-300">{myRole ?? 'none'}</span>.
          Every change is written to the identity audit.
        </p>
      </div>

      {notice && <p className="rounded border border-emerald-500/30 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-200">{notice}</p>}
      {inviteToken && (
        <div className="rounded border border-emerald-500/40 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-100">
          <p className="font-semibold">One-time invitation token</p>
          <code className="mt-1 block break-all rounded bg-black/50 px-2 py-1 text-emerald-200">{inviteToken}</code>
          <p className="mt-1 text-emerald-200/70">
            The invitee signs in with the invited address, then accepts it from their security page. Only its hash is stored; it cannot be shown again.
          </p>
        </div>
      )}
      {error && <p className="rounded border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">{error}</p>}

      {forbidden ? (
        <div className="rounded-lg border border-zinc-800 bg-zinc-950 p-6 text-sm text-zinc-400">
          <p className="font-semibold text-zinc-200">Member management needs the admin or owner role.</p>
          <p className="mt-2 text-xs">
            Your role in {workspaceName} is {myRole ?? 'none'}. Ask an owner to promote you, or switch to a workspace where you are an owner.
          </p>
        </div>
      ) : (
        <div className="grid gap-4 lg:grid-cols-[2fr_1fr]">
          <section className="rounded-lg border border-zinc-800 bg-zinc-950">
            <div className="border-b border-zinc-800 px-4 py-2.5">
              <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Members</h2>
            </div>
            <div className="divide-y divide-zinc-900">
              {(members ?? []).map((member) => (
                <div key={member.user_id} className="flex flex-wrap items-center gap-3 px-4 py-3">
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm text-zinc-200">
                      {member.name} {member.user_id === session.user.id && <span className="text-[10px] uppercase text-emerald-300">you</span>}
                    </p>
                    <p className="truncate text-[11px] text-zinc-500">{member.email} · joined {formatDate(member.created_at)}</p>
                  </div>
                  <select
                    aria-label={`Role for ${member.email}`}
                    value={member.role}
                    disabled={busy === member.user_id}
                    onChange={(event) => void setMemberRole(member, event.target.value as Role)}
                    className="rounded border border-zinc-700 bg-black px-2 py-1 text-xs text-zinc-200"
                  >
                    {ROLES.map((value) => (
                      <option key={value} value={value}>
                        {value}
                      </option>
                    ))}
                  </select>
                  <button
                    onClick={() => void removeMember(member)}
                    disabled={busy === member.user_id}
                    className="rounded border border-zinc-700 px-2 py-1 text-[11px] text-zinc-400 hover:border-red-500/50 hover:text-red-300 disabled:opacity-40"
                  >
                    Remove
                  </button>
                </div>
              ))}
              {members?.length === 0 && <p className="px-4 py-6 text-xs text-zinc-500">No members.</p>}
            </div>
          </section>

          <div className="space-y-4">
            <section className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
              <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Invite someone</h2>
              <form onSubmit={invite} className="mt-3 space-y-3">
                <input
                  type="email"
                  required
                  value={email}
                  onChange={(event) => setEmail(event.target.value)}
                  placeholder="colleague@company.com"
                  className="w-full rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
                />
                <select
                  aria-label="Invitation role"
                  value={role}
                  onChange={(event) => setRole(event.target.value as Role)}
                  className="w-full rounded border border-zinc-700 bg-black px-2 py-2 text-sm text-zinc-200"
                >
                  {ROLES.map((value) => (
                    <option key={value} value={value}>
                      {value}
                    </option>
                  ))}
                </select>
                <p className="text-[11px] leading-relaxed text-zinc-500">{ROLE_BLURB[role]}</p>
                <button
                  type="submit"
                  disabled={busy === 'invite' || !email.trim()}
                  className="w-full rounded bg-emerald-500 px-3 py-2 text-xs font-semibold text-black hover:bg-emerald-400 disabled:opacity-40"
                >
                  {busy === 'invite' ? 'Inviting…' : 'Create invitation'}
                </button>
              </form>
            </section>

            {session.user.is_owner && (
              <section className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
                <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Create an account</h2>
                <p className="mt-2 text-[11px] leading-relaxed text-zinc-500">
                  Accounts are created by the installation owner, then invited to a workspace. The person signs in with this address and changes the password through their own session.
                </p>
                <form onSubmit={createAccount} className="mt-3 space-y-2">
                  <input
                    type="email"
                    required
                    value={email}
                    onChange={(event) => setEmail(event.target.value)}
                    placeholder="person@company.com"
                    className="w-full rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
                  />
                  <input
                    value={newName}
                    onChange={(event) => setNewName(event.target.value)}
                    placeholder="Full name"
                    className="w-full rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
                  />
                  <input
                    type="password"
                    required
                    minLength={12}
                    value={newPassword}
                    onChange={(event) => setNewPassword(event.target.value)}
                    placeholder="Temporary password (12+ characters)"
                    className="w-full rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
                  />
                  <button
                    type="submit"
                    disabled={busy === 'account' || !email.trim() || newPassword.length < 12}
                    className="w-full rounded border border-zinc-600 px-3 py-2 text-xs font-semibold text-zinc-200 hover:border-emerald-500/40 disabled:opacity-40"
                  >
                    {busy === 'account' ? 'Creating…' : 'Create account'}
                  </button>
                </form>
              </section>
            )}

            <section className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
              <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Redeem an invitation</h2>
              <form onSubmit={redeemInvitation} className="mt-3 space-y-2">
                <input
                  value={redeemToken}
                  onChange={(event) => setRedeemToken(event.target.value)}
                  placeholder="ishi_inv_…"
                  className="w-full rounded border border-zinc-700 bg-black px-3 py-2 text-xs text-zinc-100 outline-none focus:border-emerald-500/60"
                />
                <button
                  type="submit"
                  disabled={busy === 'redeem' || !redeemToken.trim()}
                  className="w-full rounded border border-zinc-600 px-3 py-2 text-xs font-semibold text-zinc-200 hover:border-emerald-500/40 disabled:opacity-40"
                >
                  {busy === 'redeem' ? 'Accepting…' : 'Accept invitation'}
                </button>
              </form>
            </section>

            <section className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
              <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Pending invitations</h2>
              {invitations.length === 0 ? (
                <p className="mt-3 text-xs text-zinc-500">No invitations issued.</p>
              ) : (
                <ul className="mt-3 space-y-2">
                  {invitations.map((invitation) => (
                    <li key={invitation.id} className="rounded border border-zinc-800 px-3 py-2 text-xs">
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate text-zinc-300">{invitation.email}</span>
                        <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] uppercase text-zinc-400">{invitation.role}</span>
                      </div>
                      <p className="mt-1 text-[10px] text-zinc-500">
                        {invitation.accepted_at
                          ? `accepted ${formatDate(invitation.accepted_at)}`
                          : invitation.expired
                            ? 'expired'
                            : `expires ${formatDate(invitation.expires_at)}`}
                      </p>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </div>
        </div>
      )}
    </div>
  );
}
