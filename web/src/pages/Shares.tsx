import { useEffect, useState, type FormEvent } from 'react';
import {
  AlertTriangle,
  ArrowRightCircle,
  Edit3,
  FolderKanban,
  Plus,
  RefreshCw,
  Trash2,
  X,
} from 'lucide-react';
import {
  api,
  type SharePermission,
  type SmbGroup,
  type SmbShare,
  type SmbUser,
} from '../lib/api';

const emptyShareForm = (): Partial<SmbShare> & { prep_mode?: string; prep_group?: string } => ({
  name: '',
  path: '/mnt/',
  comment: '',
  browseable: true,
  guest_ok: false,
  hide_unreadable: true,
  enable_recycle: false,
  enable_audit: false,
  enable_macos_fruit: false,
  hosts_allow: '',
  veto_files: '',
  raw_extra_options: '',
  permissions: [],
  prep_mode: 'safe',
  prep_group: '',
});

export function Shares() {
  const [shares, setShares] = useState<SmbShare[]>([]);
  const [users, setUsers] = useState<SmbUser[]>([]);
  const [groups, setGroups] = useState<SmbGroup[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  // Adopt Modal
  const [adoptTarget, setAdoptTarget] = useState<SmbShare | null>(null);
  const [adopting, setAdopting] = useState(false);

  // Editor Drawer (Create or Edit)
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editingShare, setEditingShare] = useState<SmbShare | null>(null);
  const [form, setForm] = useState(emptyShareForm());

  const loadData = async () => {
    try {
      const [sRes, uRes, gRes] = await Promise.all([
        api.listShares(),
        api.listUsers(),
        api.listGroups(),
      ]);
      setShares(sRes.shares ?? []);
      setUsers(uRes.users ?? []);
      setGroups(gRes.groups ?? []);
      setError('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load shares');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadData();
  }, []);

  const handleDiscover = async () => {
    try {
      const res = await api.discover();
      setNotice(`Discovered ${res.shares_imported} share(s) and ${res.users_imported} user(s).`);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Discovery failed');
    }
  };

  const handleAdoptConfirm = async () => {
    if (!adoptTarget) return;
    setAdopting(true);
    try {
      await api.adoptShare(adoptTarget.id);
      setNotice(`Share "${adoptTarget.name}" adopted into Managed mode.`);
      setAdoptTarget(null);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to adopt share');
    } finally {
      setAdopting(false);
    }
  };

  const openCreateDrawer = () => {
    setEditingShare(null);
    setForm(emptyShareForm());
    setDrawerOpen(true);
  };

  const openEditDrawer = (sh: SmbShare) => {
    setEditingShare(sh);
    setForm({ ...sh, permissions: sh.permissions ?? [] });
    setDrawerOpen(true);
  };

  const handleSaveShare = async (e: FormEvent) => {
    e.preventDefault();
    try {
      if (editingShare) {
        await api.updateShare(editingShare.id, form);
        setNotice(`Share "${editingShare.name}" updated & Samba reloaded.`);
      } else {
        await api.createShare(form);
        setNotice(`Share "${form.name}" created & Samba reloaded.`);
      }
      setDrawerOpen(false);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save share');
    }
  };

  const handleDeleteShare = async (sh: SmbShare) => {
    if (
      !window.confirm(
        `Remove Samba share "${sh.name}" from configuration?\n(Physical folder "${sh.path}" on disk will NOT be deleted.)`
      )
    ) {
      return;
    }
    try {
      await api.deleteShare(sh.id);
      setNotice(`Share "${sh.name}" removed from Samba config (disk data preserved).`);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete share');
    }
  };

  const addPermissionRow = () => {
    const defaultSubject = groups[0]?.name ?? users[0]?.username ?? '';
    const defaultType: 'group' | 'user' = groups[0] ? 'group' : 'user';
    if (!defaultSubject) return;
    setForm((prev) => ({
      ...prev,
      permissions: [
        ...(prev.permissions ?? []),
        { subject_type: defaultType, subject_name: defaultSubject, access_level: 'read' },
      ],
    }));
  };

  const updatePermissionRow = (idx: number, patch: Partial<SharePermission>) => {
    setForm((prev) => {
      const next = [...(prev.permissions ?? [])];
      next[idx] = { ...next[idx], ...patch };
      return { ...prev, permissions: next };
    });
  };

  const removePermissionRow = (idx: number) => {
    setForm((prev) => ({
      ...prev,
      permissions: (prev.permissions ?? []).filter((_, i) => i !== idx),
    }));
  };

  if (loading) {
    return <div className="text-slate-400 text-sm">Loading shares...</div>;
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-white">Shares Manager</h1>
          <p className="text-sm text-slate-400">
            Adopt existing shares safely or create new managed Samba shares
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            onClick={() => void handleDiscover()}
            className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-slate-900 border border-slate-800 hover:border-slate-700 text-sm text-slate-200 cursor-pointer"
          >
            <RefreshCw className="w-4 h-4" />
            <span>Discover Shares</span>
          </button>
          <button
            onClick={openCreateDrawer}
            className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-sm font-medium text-white cursor-pointer"
          >
            <Plus className="w-4 h-4" />
            <span>Create Share</span>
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

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {shares.map((sh) => {
          const isManaged = sh.management_mode === 'managed';
          return (
            <div
              key={sh.id}
              className="bg-slate-900 border border-slate-800 rounded-xl p-5 flex flex-col justify-between gap-4"
            >
              <div>
                <div className="flex items-start justify-between gap-2">
                  <div className="flex items-center gap-2.5">
                    <FolderKanban className="w-5 h-5 text-indigo-400 shrink-0" />
                    <div>
                      <h3 className="font-semibold text-white">{sh.name}</h3>
                      <p className="text-xs font-mono text-slate-400">{sh.path}</p>
                    </div>
                  </div>
                  <span
                    className={`px-2.5 py-0.5 rounded-full text-xs font-medium ${
                      isManaged
                        ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/30'
                        : 'bg-amber-500/15 text-amber-300 border border-amber-500/30'
                    }`}
                  >
                    {isManaged ? 'Managed' : 'Unmanaged'}
                  </span>
                </div>

                {sh.comment && <p className="text-xs text-slate-400 mt-2">{sh.comment}</p>}

                <div className="flex flex-wrap gap-1.5 mt-3">
                  {sh.hide_unreadable && (
                    <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] text-slate-300">
                      hide unreadable
                    </span>
                  )}
                  {sh.enable_recycle && (
                    <span className="px-2 py-0.5 rounded bg-indigo-500/15 text-[11px] text-indigo-300">
                      Recycle Bin
                    </span>
                  )}
                  {sh.enable_audit && (
                    <span className="px-2 py-0.5 rounded bg-sky-500/15 text-[11px] text-sky-300">
                      Full Audit
                    </span>
                  )}
                  {sh.enable_macos_fruit && (
                    <span className="px-2 py-0.5 rounded bg-violet-500/15 text-[11px] text-violet-300">
                      macOS Fruit
                    </span>
                  )}
                </div>
              </div>

              <div className="pt-3 border-t border-slate-800 flex items-center justify-between gap-2">
                <span className="text-xs text-slate-500">
                  {sh.permissions?.length ?? 0} RBAC rule(s)
                </span>
                <div className="flex items-center gap-2">
                  {!isManaged ? (
                    <button
                      onClick={() => setAdoptTarget(sh)}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-amber-500/15 hover:bg-amber-500/25 text-amber-300 border border-amber-500/30 text-xs font-medium cursor-pointer"
                    >
                      <ArrowRightCircle className="w-3.5 h-3.5" />
                      <span>Adopt Share</span>
                    </button>
                  ) : (
                    <button
                      onClick={() => openEditDrawer(sh)}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-200 text-xs font-medium cursor-pointer"
                    >
                      <Edit3 className="w-3.5 h-3.5" />
                      <span>Edit RBAC & VFS</span>
                    </button>
                  )}
                  <button
                    onClick={() => void handleDeleteShare(sh)}
                    title="Remove from Samba config"
                    className="p-1.5 rounded-lg bg-rose-500/10 hover:bg-rose-500/20 text-rose-300 cursor-pointer"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            </div>
          );
        })}
      </div>

      {/* Adopt Share Modal */}
      {adoptTarget && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <div className="w-full max-w-md bg-slate-900 border border-slate-800 rounded-xl p-6 space-y-4">
            <div className="flex items-center gap-3 text-amber-400">
              <AlertTriangle className="w-6 h-6 shrink-0" />
              <h3 className="text-lg font-semibold text-white">Adopt Share: {adoptTarget.name}</h3>
            </div>
            <p className="text-sm text-slate-300">
              Adopting <span className="font-mono text-white">{adoptTarget.name}</span> will:
            </p>
            <ul className="text-xs text-slate-400 space-y-1.5 list-disc pl-5">
              <li>Create a timestamped backup of <code className="text-slate-200">/etc/samba/smb.conf</code>.</li>
              <li>Comment out the existing <code className="text-slate-200">[{adoptTarget.name}]</code> block in <code className="text-slate-200">smb.conf</code>.</li>
              <li>Move it to <code className="text-slate-200">/etc/samba/managed_shares.conf</code> while preserving custom options.</li>
              <li>Validate with <code className="text-slate-200">testparm -s</code> before reloading Samba.</li>
            </ul>
            {adoptTarget.name.toLowerCase().includes('docker') && (
              <div className="p-3 rounded-lg bg-amber-500/10 border border-amber-500/30 text-amber-200 text-xs">
                Sensitive system/Docker share detected. Existing <code className="font-mono">force user</code> and directory ownership will be preserved untouched.
              </div>
            )}
            <div className="flex justify-end gap-2 pt-2">
              <button
                onClick={() => setAdoptTarget(null)}
                className="px-4 py-2 rounded-lg bg-slate-800 text-sm text-slate-300 cursor-pointer"
              >
                Cancel
              </button>
              <button
                onClick={() => void handleAdoptConfirm()}
                disabled={adopting}
                className="px-4 py-2 rounded-lg bg-amber-600 hover:bg-amber-500 text-sm font-medium text-white cursor-pointer disabled:opacity-50"
              >
                {adopting ? 'Adopting...' : 'Confirm Adopt'}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Share Editor Drawer */}
      {drawerOpen && (
        <div className="fixed inset-0 z-50 flex justify-end">
          <div className="fixed inset-0 bg-black/60" onClick={() => setDrawerOpen(false)} />
          <div className="relative w-full max-w-xl bg-slate-900 border-l border-slate-800 h-full overflow-y-auto p-6 z-10">
            <div className="flex items-center justify-between mb-6">
              <h3 className="text-lg font-semibold text-white">
                {editingShare ? `Edit Share: ${editingShare.name}` : 'Create Managed Share'}
              </h3>
              <button onClick={() => setDrawerOpen(false)} className="text-slate-400">
                <X className="w-5 h-5" />
              </button>
            </div>

            <form onSubmit={handleSaveShare} className="space-y-5">
              {!editingShare && (
                <div>
                  <label className="block text-xs text-slate-400 mb-1">Share Name</label>
                  <input
                    type="text"
                    required
                    value={form.name ?? ''}
                    onChange={(e) => setForm({ ...form, name: e.target.value })}
                    placeholder="STB-Media"
                    className="w-full px-3 py-2 bg-slate-950 border border-slate-800 rounded-lg text-sm text-white"
                  />
                </div>
              )}

              <div>
                <label className="block text-xs text-slate-400 mb-1">Directory Path</label>
                <input
                  type="text"
                  required
                  value={form.path ?? ''}
                  onChange={(e) => setForm({ ...form, path: e.target.value })}
                  placeholder="/mnt/ssd-storage/media"
                  className="w-full px-3 py-2 bg-slate-950 border border-slate-800 rounded-lg text-sm font-mono text-white"
                />
              </div>

              <div>
                <label className="block text-xs text-slate-400 mb-1">Comment</label>
                <input
                  type="text"
                  value={form.comment ?? ''}
                  onChange={(e) => setForm({ ...form, comment: e.target.value })}
                  className="w-full px-3 py-2 bg-slate-950 border border-slate-800 rounded-lg text-sm text-white"
                />
              </div>

              <div className="grid grid-cols-2 gap-3 pt-1">
                {[
                  ['browseable', 'Browseable'],
                  ['guest_ok', 'Guest OK'],
                  ['hide_unreadable', 'Hide Unreadable'],
                  ['enable_recycle', 'VFS Recycle Bin'],
                  ['enable_audit', 'VFS Full Audit'],
                  ['enable_macos_fruit', 'VFS macOS Fruit'],
                ].map(([key, label]) => (
                  <label
                    key={key}
                    className="flex items-center gap-2 p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs text-slate-200 cursor-pointer"
                  >
                    <input
                      type="checkbox"
                      checked={Boolean(form[key as keyof typeof form])}
                      onChange={(e) => setForm({ ...form, [key]: e.target.checked })}
                    />
                    <span>{label}</span>
                  </label>
                ))}
              </div>

              {/* RBAC Permissions */}
              <div>
                <div className="flex items-center justify-between mb-2">
                  <label className="text-xs font-medium text-slate-300">RBAC Permissions</label>
                  <button
                    type="button"
                    onClick={addPermissionRow}
                    className="text-xs text-indigo-400 hover:text-indigo-300 cursor-pointer"
                  >
                    + Add Rule
                  </button>
                </div>
                <div className="space-y-2">
                  {(form.permissions ?? []).map((p, idx) => (
                    <div key={idx} className="flex items-center gap-2">
                      <select
                        value={p.subject_type}
                        onChange={(e) =>
                          updatePermissionRow(idx, {
                            subject_type: e.target.value as 'user' | 'group',
                          })
                        }
                        className="px-2 py-1.5 bg-slate-950 border border-slate-800 rounded text-xs text-white"
                      >
                        <option value="group">Group</option>
                        <option value="user">User</option>
                      </select>
                      <input
                        type="text"
                        value={p.subject_name}
                        onChange={(e) => updatePermissionRow(idx, { subject_name: e.target.value })}
                        placeholder="smb_keluarga"
                        className="flex-1 px-2 py-1.5 bg-slate-950 border border-slate-800 rounded text-xs text-white"
                      />
                      <select
                        value={p.access_level}
                        onChange={(e) =>
                          updatePermissionRow(idx, {
                            access_level: e.target.value as SharePermission['access_level'],
                          })
                        }
                        className="px-2 py-1.5 bg-slate-950 border border-slate-800 rounded text-xs text-white"
                      >
                        <option value="read">Read</option>
                        <option value="write">Write</option>
                        <option value="admin">Admin</option>
                        <option value="deny">Deny</option>
                      </select>
                      <button
                        type="button"
                        onClick={() => removePermissionRow(idx)}
                        className="p-1.5 text-rose-400 hover:text-rose-300 cursor-pointer"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  ))}
                </div>
              </div>

              <div className="flex justify-end gap-2 pt-4 border-t border-slate-800">
                <button
                  type="button"
                  onClick={() => setDrawerOpen(false)}
                  className="px-4 py-2 rounded-lg bg-slate-800 text-sm text-slate-300 cursor-pointer"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  className="px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-sm font-medium text-white cursor-pointer"
                >
                  Save & Apply Config
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
