import { useEffect, useState } from 'react';
import {
  Activity,
  FolderKanban,
  HardDrive,
  RefreshCw,
  Server,
  Unplug,
  Users,
} from 'lucide-react';
import { api, type ActiveSession, type SystemOverview } from '../lib/api';

function formatBytes(bytes: number): string {
  if (bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const val = bytes / Math.pow(1024, idx);
  return `${val.toFixed(idx >= 3 ? 1 : 0)} ${units[idx]}`;
}

export function Dashboard() {
  const [overview, setOverview] = useState<SystemOverview | null>(null);
  const [sessions, setSessions] = useState<ActiveSession[]>([]);
  const [loading, setLoading] = useState(true);
  const [kickingPid, setKickingPid] = useState<string | null>(null);
  const [error, setError] = useState('');

  const loadOverview = async () => {
    try {
      const [ov, sess] = await Promise.all([api.overview(), api.listSessions()]);
      setOverview(ov);
      setSessions(sess.sessions ?? []);
      setError('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load dashboard');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadOverview();

    const es = new EventSource('/api/events/stream', { withCredentials: true });
    es.addEventListener('update', (ev) => {
      try {
        const data = JSON.parse((ev as MessageEvent).data) as { sessions?: ActiveSession[] };
        if (Array.isArray(data.sessions)) {
          setSessions(data.sessions);
        }
      } catch {
        // Ignore malformed SSE frame
      }
    });

    return () => {
      es.close();
    };
  }, []);

  const handleDisconnect = async (pid: string, username: string) => {
    if (!window.confirm(`Disconnect session PID ${pid} (${username || 'guest'})?`)) {
      return;
    }
    setKickingPid(pid);
    try {
      await api.kickSession(pid);
      setSessions((prev) => prev.filter((s) => s.pid !== pid));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to disconnect session');
    } finally {
      setKickingPid(null);
    }
  };

  if (loading && !overview) {
    return <div className="text-slate-400 text-sm">Loading system overview...</div>;
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-white">System Overview</h1>
          <p className="text-sm text-slate-400">
            Real-time Samba status, storage mounts, and active client connections
          </p>
        </div>
        <button
          onClick={() => void loadOverview()}
          className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-slate-900 border border-slate-800 hover:border-slate-700 text-sm text-slate-200 transition cursor-pointer"
        >
          <RefreshCw className="w-4 h-4" />
          <span>Refresh</span>
        </button>
      </div>

      {error && (
        <div className="p-3 rounded-lg bg-rose-500/10 border border-rose-500/30 text-rose-300 text-sm">
          {error}
        </div>
      )}

      {/* Metric Cards */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-xs font-medium mb-2">
            <span>ACTIVE USERS</span>
            <Users className="w-4 h-4 text-indigo-400" />
          </div>
          <div className="text-2xl font-bold text-white">{overview?.total_users ?? 0}</div>
          <div className="text-xs text-slate-500 mt-1">Synced Samba accounts</div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-xs font-medium mb-2">
            <span>SHARES</span>
            <FolderKanban className="w-4 h-4 text-emerald-400" />
          </div>
          <div className="text-2xl font-bold text-white">
            {(overview?.managed_shares ?? 0) + (overview?.unmanaged_shares ?? 0)}
          </div>
          <div className="text-xs text-slate-400 mt-1">
            <span className="text-emerald-400">{overview?.managed_shares ?? 0} Managed</span> ·{' '}
            <span className="text-amber-400">{overview?.unmanaged_shares ?? 0} Unmanaged</span>
          </div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-xs font-medium mb-2">
            <span>ACTIVE CLIENTS</span>
            <Activity className="w-4 h-4 text-sky-400" />
          </div>
          <div className="text-2xl font-bold text-white">{sessions.length}</div>
          <div className="text-xs text-slate-500 mt-1">Live SMB sessions (SSE)</div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-xs font-medium mb-2">
            <span>SAMBA SERVICE</span>
            <Server className="w-4 h-4 text-violet-400" />
          </div>
          <div className="flex items-center gap-2">
            <span
              className={`inline-block w-2.5 h-2.5 rounded-full ${
                overview?.smbd_status === 'active' ? 'bg-emerald-400' : 'bg-amber-400'
              }`}
            />
            <span className="text-xl font-bold text-white capitalize">
              {overview?.smbd_status ?? 'unknown'}
            </span>
          </div>
          <div className="text-xs text-slate-500 mt-1 truncate">
            {overview?.samba_version ?? 'unknown'}
          </div>
        </div>
      </div>

      {/* Storage Mounts */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <div className="flex items-center gap-2 mb-4">
          <HardDrive className="w-4 h-4 text-indigo-400" />
          <h2 className="font-semibold text-white">Storage Usage (/mnt/*)</h2>
        </div>

        {!overview?.mounts || overview.mounts.length === 0 ? (
          <p className="text-sm text-slate-500">No storage mounts detected under /mnt.</p>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {overview.mounts.map((m) => {
              const pct = m.total_bytes > 0 ? Math.round((m.used_bytes / m.total_bytes) * 100) : 0;
              return (
                <div key={m.path} className="p-3.5 rounded-lg bg-slate-950 border border-slate-800">
                  <div className="flex items-center justify-between text-sm mb-1.5">
                    <span className="font-mono text-slate-200">{m.path}</span>
                    <span className="text-xs text-slate-400">
                      {formatBytes(m.used_bytes)} / {formatBytes(m.total_bytes)} ({pct}%)
                    </span>
                  </div>
                  <div className="w-full h-2 bg-slate-800 rounded-full overflow-hidden">
                    <div
                      className={`h-full rounded-full ${
                        pct > 85 ? 'bg-rose-500' : pct > 70 ? 'bg-amber-500' : 'bg-indigo-500'
                      }`}
                      style={{ width: `${pct}%` }}
                    />
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Active Connections Table */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="px-5 py-4 border-b border-slate-800 flex items-center justify-between">
          <h2 className="font-semibold text-white">Active Connections</h2>
          <span className="text-xs text-slate-400">Auto-updating via SSE</span>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="bg-slate-950/60 text-xs uppercase text-slate-400">
              <tr>
                <th className="px-5 py-3">PID</th>
                <th className="px-5 py-3">User</th>
                <th className="px-5 py-3">Client</th>
                <th className="px-5 py-3">Protocol</th>
                <th className="px-5 py-3">Encryption</th>
                <th className="px-5 py-3 text-right">Action</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800">
              {sessions.length === 0 ? (
                <tr>
                  <td colSpan={6} className="px-5 py-8 text-center text-slate-500">
                    No active SMB client connections.
                  </td>
                </tr>
              ) : (
                sessions.map((s) => (
                  <tr key={s.pid} className="hover:bg-slate-800/30">
                    <td className="px-5 py-3 font-mono text-slate-300">{s.pid}</td>
                    <td className="px-5 py-3 font-medium text-white">{s.username || '-'}</td>
                    <td className="px-5 py-3 text-slate-300">
                      {s.remote_machine || s.hostname || '-'}
                    </td>
                    <td className="px-5 py-3 text-slate-400">{s.protocol_version || '-'}</td>
                    <td className="px-5 py-3 text-slate-400">{s.encryption || '-'}</td>
                    <td className="px-5 py-3 text-right">
                      <button
                        onClick={() => void handleDisconnect(s.pid, s.username)}
                        disabled={kickingPid === s.pid}
                        className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-md bg-rose-500/10 hover:bg-rose-500/20 text-rose-300 border border-rose-500/30 text-xs font-medium transition cursor-pointer disabled:opacity-50"
                      >
                        <Unplug className="w-3.5 h-3.5" />
                        <span>Disconnect</span>
                      </button>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
