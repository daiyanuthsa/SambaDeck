import { useEffect, useState, type FormEvent } from 'react';
import {
  KeyRound,
  Plus,
  RefreshCw,
  Shield,
  Trash2,
  UserCheck,
  UserPlus,
  Users,
  UserX,
  X,
} from 'lucide-react';
import { api, type SmbGroup, type SmbUser } from '../lib/api';

export function UsersGroups() {
  const [users, setUsers] = useState<SmbUser[]>([]);
  const [groups, setGroups] = useState<SmbGroup[]>([]);
  const [loading, setLoading] = useState(true);
  const [syncing, setSyncing] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  // Create User Modal
  const [showAddUser, setShowAddUser] = useState(false);
  const [newUsername, setNewUsername] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [newDisplayName, setNewDisplayName] = useState('');
  const [newUserGroups, setNewUserGroups] = useState<string[]>([]);

  // Reset Password Modal
  const [resetTarget, setResetTarget] = useState<SmbUser | null>(null);
  const [resetPw, setResetPw] = useState('');

  // Create/Edit Group Modal
  const [showGroupModal, setShowGroupModal] = useState(false);
  const [editingGroup, setEditingGroup] = useState<SmbGroup | null>(null);
  const [groupName, setGroupName] = useState('');
  const [groupDesc, setGroupDesc] = useState('');
  const [groupMembers, setGroupMembers] = useState<string[]>([]);

  const loadData = async () => {
    try {
      const [uRes, gRes] = await Promise.all([api.listUsers(), api.listGroups()]);
      setUsers(uRes.users ?? []);
      setGroups(gRes.groups ?? []);
      setError('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load users and groups');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadData();
  }, []);

  const handleSync = async () => {
    setSyncing(true);
    setNotice('');
    try {
      const res = await api.discover();
      setNotice(`Synced ${res.users_imported} user(s) and ${res.shares_imported} share(s).`);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Sync failed');
    } finally {
      setSyncing(false);
    }
  };

  const handleCreateUser = async (e: FormEvent) => {
    e.preventDefault();
    try {
      await api.createUser({
        username: newUsername.trim(),
        password: newPassword,
        display_name: newDisplayName.trim(),
        groups: newUserGroups,
      });
      setShowAddUser(false);
      setNewUsername('');
      setNewPassword('');
      setNewDisplayName('');
      setNewUserGroups([]);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create user');
    }
  };

  const handleResetPassword = async (e: FormEvent) => {
    e.preventDefault();
    if (!resetTarget) return;
    try {
      await api.resetUserPassword(resetTarget.id, resetPw);
      setResetTarget(null);
      setResetPw('');
      setNotice(`Password updated for ${resetTarget.username}.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to reset password');
    }
  };

  const handleToggleUser = async (u: SmbUser) => {
    try {
      await api.toggleUserStatus(u.id, !u.is_active);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to toggle user status');
    }
  };

  const handleDeleteUser = async (u: SmbUser) => {
    if (!window.confirm(`Delete Samba user "${u.username}"?`)) return;
    try {
      await api.deleteUser(u.id);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete user');
    }
  };

  const openCreateGroup = () => {
    setEditingGroup(null);
    setGroupName('');
    setGroupDesc('');
    setGroupMembers([]);
    setShowGroupModal(true);
  };

  const openEditGroup = (g: SmbGroup) => {
    setEditingGroup(g);
    setGroupName(g.name);
    setGroupDesc(g.description);
    setGroupMembers(g.members ?? []);
    setShowGroupModal(true);
  };

  const handleSaveGroup = async (e: FormEvent) => {
    e.preventDefault();
    try {
      if (editingGroup) {
        await api.updateGroup(editingGroup.id, {
          description: groupDesc.trim(),
          members: groupMembers,
        });
      } else {
        await api.createGroup({
          name: groupName.trim(),
          description: groupDesc.trim(),
          members: groupMembers,
        });
      }
      setShowGroupModal(false);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save group');
    }
  };

  const handleDeleteGroup = async (g: SmbGroup) => {
    if (!window.confirm(`Delete group "${g.name}"?`)) return;
    try {
      await api.deleteGroup(g.id);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete group');
    }
  };

  if (loading) {
    return <div className="text-slate-400 text-sm">Loading users and groups...</div>;
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-white">Users & Groups</h1>
          <p className="text-sm text-slate-400">
            Manage Samba accounts and Linux group memberships non-destructively
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            onClick={() => void handleSync()}
            disabled={syncing}
            className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-slate-900 border border-slate-800 hover:border-slate-700 text-sm text-slate-200 transition cursor-pointer disabled:opacity-50"
          >
            <RefreshCw className={`w-4 h-4 ${syncing ? 'animate-spin' : ''}`} />
            <span>Sync Existing Users</span>
          </button>
          <button
            onClick={openCreateGroup}
            className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-sm text-white transition cursor-pointer"
          >
            <Plus className="w-4 h-4" />
            <span>Add Group</span>
          </button>
          <button
            onClick={() => setShowAddUser(true)}
            className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-sm font-medium text-white transition cursor-pointer"
          >
            <UserPlus className="w-4 h-4" />
            <span>Add User</span>
          </button>
        </div>
      </div>

      {error && (
        <div className="p-3 rounded-lg bg-rose-500/10 border border-rose-500/30 text-rose-300 text-sm">
          {error}
        </div>
      )}
      {notice && (
        <div className="p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/30 text-emerald-300 text-sm">
          {notice}
        </div>
      )}

      {/* Users Table */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="px-5 py-4 border-b border-slate-800 flex items-center gap-2">
          <Users className="w-4 h-4 text-indigo-400" />
          <h2 className="font-semibold text-white">Samba Users ({users.length})</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="bg-slate-950/60 text-xs uppercase text-slate-400">
              <tr>
                <th className="px-5 py-3">Username</th>
                <th className="px-5 py-3">UID</th>
                <th className="px-5 py-3">Origin</th>
                <th className="px-5 py-3">Groups</th>
                <th className="px-5 py-3">Status</th>
                <th className="px-5 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800">
              {users.length === 0 ? (
                <tr>
                  <td colSpan={6} className="px-5 py-8 text-center text-slate-500">
                    No Samba users found. Click "Sync Existing Users" or "Add User".
                  </td>
                </tr>
              ) : (
                users.map((u) => (
                  <tr key={u.id} className="hover:bg-slate-800/30">
                    <td className="px-5 py-3">
                      <div className="flex items-center gap-2">
                        <span className="font-medium text-white">{u.username}</span>
                        {u.is_protected && (
                          <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-amber-500/15 text-amber-300 border border-amber-500/30">
                            <Shield className="w-3 h-3" />
                            Protected
                          </span>
                        )}
                      </div>
                      {u.display_name && (
                        <div className="text-xs text-slate-500">{u.display_name}</div>
                      )}
                    </td>
                    <td className="px-5 py-3 font-mono text-slate-400">{u.linux_uid}</td>
                    <td className="px-5 py-3">
                      <span
                        className={`px-2 py-0.5 rounded-full text-xs font-medium ${
                          u.origin === 'imported'
                            ? 'bg-sky-500/15 text-sky-300 border border-sky-500/30'
                            : 'bg-indigo-500/15 text-indigo-300 border border-indigo-500/30'
                        }`}
                      >
                        {u.origin === 'imported' ? 'Imported' : 'Managed'}
                      </span>
                    </td>
                    <td className="px-5 py-3 text-slate-300">
                      {u.groups?.length ? u.groups.join(', ') : '-'}
                    </td>
                    <td className="px-5 py-3">
                      <span
                        className={`px-2 py-0.5 rounded-full text-xs font-medium ${
                          u.is_active
                            ? 'bg-emerald-500/15 text-emerald-300'
                            : 'bg-rose-500/15 text-rose-300'
                        }`}
                      >
                        {u.is_active ? 'Active' : 'Suspended'}
                      </span>
                    </td>
                    <td className="px-5 py-3 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <button
                          onClick={() => setResetTarget(u)}
                          disabled={u.is_protected}
                          title="Reset Password"
                          className="p-1.5 rounded-md bg-slate-800 hover:bg-slate-700 text-slate-300 disabled:opacity-30 cursor-pointer"
                        >
                          <KeyRound className="w-3.5 h-3.5" />
                        </button>
                        <button
                          onClick={() => void handleToggleUser(u)}
                          disabled={u.is_protected && u.is_active}
                          title={u.is_active ? 'Suspend User' : 'Enable User'}
                          className="p-1.5 rounded-md bg-slate-800 hover:bg-slate-700 text-slate-300 disabled:opacity-30 cursor-pointer"
                        >
                          {u.is_active ? (
                            <UserX className="w-3.5 h-3.5 text-amber-400" />
                          ) : (
                            <UserCheck className="w-3.5 h-3.5 text-emerald-400" />
                          )}
                        </button>
                        <button
                          onClick={() => void handleDeleteUser(u)}
                          disabled={u.is_protected}
                          title="Delete User"
                          className="p-1.5 rounded-md bg-rose-500/10 hover:bg-rose-500/20 text-rose-300 disabled:opacity-30 cursor-pointer"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Groups Table */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="px-5 py-4 border-b border-slate-800 flex items-center justify-between">
          <h2 className="font-semibold text-white">Samba Groups ({groups.length})</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="bg-slate-950/60 text-xs uppercase text-slate-400">
              <tr>
                <th className="px-5 py-3">Group Name</th>
                <th className="px-5 py-3">GID</th>
                <th className="px-5 py-3">Members</th>
                <th className="px-5 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800">
              {groups.length === 0 ? (
                <tr>
                  <td colSpan={4} className="px-5 py-6 text-center text-slate-500">
                    No groups configured.
                  </td>
                </tr>
              ) : (
                groups.map((g) => (
                  <tr key={g.id} className="hover:bg-slate-800/30">
                    <td className="px-5 py-3 font-medium text-white">
                      {g.name}
                      {g.description && (
                        <div className="text-xs text-slate-500">{g.description}</div>
                      )}
                    </td>
                    <td className="px-5 py-3 font-mono text-slate-400">{g.linux_gid}</td>
                    <td className="px-5 py-3 text-slate-300">
                      {g.members?.length ? g.members.join(', ') : '-'}
                    </td>
                    <td className="px-5 py-3 text-right space-x-2">
                      <button
                        onClick={() => openEditGroup(g)}
                        className="px-2.5 py-1 rounded-md bg-slate-800 hover:bg-slate-700 text-xs text-slate-200 cursor-pointer"
                      >
                        Edit Members
                      </button>
                      <button
                        onClick={() => void handleDeleteGroup(g)}
                        className="px-2.5 py-1 rounded-md bg-rose-500/10 hover:bg-rose-500/20 text-xs text-rose-300 cursor-pointer"
                      >
                        Delete
                      </button>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Add User Modal */}
      {showAddUser && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <div className="w-full max-w-md bg-slate-900 border border-slate-800 rounded-xl p-6">
            <div className="flex items-center justify-between mb-4">
              <h3 className="text-lg font-semibold text-white">Create Samba User</h3>
              <button onClick={() => setShowAddUser(false)} className="text-slate-400">
                <X className="w-5 h-5" />
              </button>
            </div>
            <form onSubmit={handleCreateUser} className="space-y-4">
              <div>
                <label className="block text-xs text-slate-400 mb-1">Username</label>
                <input
                  type="text"
                  required
                  value={newUsername}
                  onChange={(e) => setNewUsername(e.target.value)}
                  className="w-full px-3 py-2 bg-slate-950 border border-slate-800 rounded-lg text-sm text-white"
                  placeholder="budi"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">Display Name</label>
                <input
                  type="text"
                  value={newDisplayName}
                  onChange={(e) => setNewDisplayName(e.target.value)}
                  className="w-full px-3 py-2 bg-slate-950 border border-slate-800 rounded-lg text-sm text-white"
                  placeholder="Budi Santoso"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">Password (min 6 chars)</label>
                <input
                  type="password"
                  required
                  minLength={6}
                  value={newPassword}
                  onChange={(e) => setNewPassword(e.target.value)}
                  className="w-full px-3 py-2 bg-slate-950 border border-slate-800 rounded-lg text-sm text-white"
                />
              </div>
              {groups.length > 0 && (
                <div>
                  <label className="block text-xs text-slate-400 mb-1.5">Groups</label>
                  <div className="flex flex-wrap gap-2">
                    {groups.map((g) => (
                      <label key={g.id} className="inline-flex items-center gap-1.5 text-xs text-slate-300">
                        <input
                          type="checkbox"
                          checked={newUserGroups.includes(g.name)}
                          onChange={(e) => {
                            if (e.target.checked) {
                              setNewUserGroups((prev) => [...prev, g.name]);
                            } else {
                              setNewUserGroups((prev) => prev.filter((x) => x !== g.name));
                            }
                          }}
                        />
                        <span>{g.name}</span>
                      </label>
                    ))}
                  </div>
                </div>
              )}
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => setShowAddUser(false)}
                  className="px-4 py-2 rounded-lg bg-slate-800 text-sm text-slate-300 cursor-pointer"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  className="px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-sm font-medium text-white cursor-pointer"
                >
                  Create User
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Reset Password Modal */}
      {resetTarget && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <div className="w-full max-w-sm bg-slate-900 border border-slate-800 rounded-xl p-6">
            <h3 className="text-lg font-semibold text-white mb-4">
              Reset Password: {resetTarget.username}
            </h3>
            <form onSubmit={handleResetPassword} className="space-y-4">
              <input
                type="password"
                required
                minLength={6}
                value={resetPw}
                onChange={(e) => setResetPw(e.target.value)}
                placeholder="New password (min 6 chars)"
                className="w-full px-3 py-2 bg-slate-950 border border-slate-800 rounded-lg text-sm text-white"
              />
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setResetTarget(null)}
                  className="px-4 py-2 rounded-lg bg-slate-800 text-sm text-slate-300 cursor-pointer"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  className="px-4 py-2 rounded-lg bg-indigo-600 text-sm font-medium text-white cursor-pointer"
                >
                  Update
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Group Modal */}
      {showGroupModal && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <div className="w-full max-w-md bg-slate-900 border border-slate-800 rounded-xl p-6">
            <h3 className="text-lg font-semibold text-white mb-4">
              {editingGroup ? `Edit Group: ${editingGroup.name}` : 'Create Samba Group'}
            </h3>
            <form onSubmit={handleSaveGroup} className="space-y-4">
              {!editingGroup && (
                <div>
                  <label className="block text-xs text-slate-400 mb-1">Group Name</label>
                  <input
                    type="text"
                    required
                    value={groupName}
                    onChange={(e) => setGroupName(e.target.value)}
                    placeholder="smb_keluarga"
                    className="w-full px-3 py-2 bg-slate-950 border border-slate-800 rounded-lg text-sm text-white"
                  />
                </div>
              )}
              <div>
                <label className="block text-xs text-slate-400 mb-1">Description</label>
                <input
                  type="text"
                  value={groupDesc}
                  onChange={(e) => setGroupDesc(e.target.value)}
                  className="w-full px-3 py-2 bg-slate-950 border border-slate-800 rounded-lg text-sm text-white"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1.5">Members</label>
                <div className="max-h-40 overflow-y-auto space-y-1.5 p-2 bg-slate-950 border border-slate-800 rounded-lg">
                  {users.map((u) => (
                    <label key={u.id} className="flex items-center gap-2 text-sm text-slate-300">
                      <input
                        type="checkbox"
                        checked={groupMembers.includes(u.username)}
                        onChange={(e) => {
                          if (e.target.checked) {
                            setGroupMembers((prev) => [...prev, u.username]);
                          } else {
                            setGroupMembers((prev) => prev.filter((x) => x !== u.username));
                          }
                        }}
                      />
                      <span>{u.username}</span>
                    </label>
                  ))}
                </div>
              </div>
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setShowGroupModal(false)}
                  className="px-4 py-2 rounded-lg bg-slate-800 text-sm text-slate-300 cursor-pointer"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  className="px-4 py-2 rounded-lg bg-indigo-600 text-sm font-medium text-white cursor-pointer"
                >
                  Save Group
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
