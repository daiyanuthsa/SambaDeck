export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  });

  const text = await res.text();
  let data: unknown = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }

  if (!res.ok) {
    const errMsg =
      typeof data === 'object' && data !== null && 'error' in data
        ? String((data as { error: unknown }).error)
        : `HTTP ${res.status}`;
    throw new ApiError(res.status, errMsg);
  }

  return data as T;
}

export interface MountUsage {
  path: string;
  total_bytes: number;
  used_bytes: number;
  free_bytes: number;
}

export interface SystemOverview {
  samba_version: string;
  smbd_status: string;
  total_users: number;
  managed_shares: number;
  unmanaged_shares: number;
  mounts: MountUsage[];
}

export interface SmbUser {
  id: number;
  username: string;
  linux_uid: number;
  display_name: string;
  origin: 'imported' | 'managed';
  is_protected: boolean;
  is_active: boolean;
  groups: string[];
  created_at: string;
  updated_at: string;
}

export interface SmbGroup {
  id: number;
  name: string;
  linux_gid: number;
  description: string;
  origin: 'imported' | 'managed';
  members: string[];
  created_at: string;
}

export interface SharePermission {
  id?: number;
  share_id?: number;
  subject_type: 'user' | 'group';
  subject_name: string;
  access_level: 'read' | 'write' | 'admin' | 'deny';
}

export interface SmbShare {
  id: number;
  name: string;
  path: string;
  comment: string;
  management_mode: 'managed' | 'unmanaged';
  source_file: string;
  raw_extra_options: string;
  browseable: boolean;
  guest_ok: boolean;
  hide_unreadable: boolean;
  enable_recycle: boolean;
  enable_audit: boolean;
  enable_macos_fruit: boolean;
  hosts_allow: string;
  veto_files: string;
  permissions: SharePermission[];
  created_at: string;
  updated_at: string;
}

export interface ActiveSession {
  pid: string;
  username: string;
  group: string;
  remote_machine: string;
  hostname: string;
  protocol_version: string;
  encryption: string;
  signing: string;
}

export interface AuditLog {
  id: number;
  source: 'samba_vfs' | 'admin_panel';
  username: string;
  client_ip: string;
  share_name: string;
  action: string;
  target_path: string;
  status: string;
  created_at: string;
}

export interface RecycleItem {
  relative_path: string;
  name: string;
  size_bytes: number;
  modified_at: string;
}

export const api = {
  // Auth
  login: (username: string, password: string) =>
    request<{ username: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  logout: () => request<{ status: string }>('/api/auth/logout', { method: 'POST' }),
  me: () => request<{ username: string }>('/api/auth/me'),

  // System
  overview: () => request<SystemOverview>('/api/system/overview'),
  discover: () =>
    request<{ users_imported: number; shares_imported: number }>('/api/system/discover', {
      method: 'POST',
    }),
  directories: (path = '/mnt') =>
    request<{ path: string; directories: { name: string; path: string }[] }>(
      `/api/system/directories?path=${encodeURIComponent(path)}`
    ),

  // Users & Groups
  listUsers: () => request<{ users: SmbUser[] }>('/api/users'),
  createUser: (payload: {
    username: string;
    password: string;
    display_name: string;
    groups: string[];
  }) => request<SmbUser>('/api/users', { method: 'POST', body: JSON.stringify(payload) }),
  resetUserPassword: (id: number, password: string) =>
    request<{ status: string }>(`/api/users/${id}/password`, {
      method: 'PATCH',
      body: JSON.stringify({ password }),
    }),
  toggleUserStatus: (id: number, is_active: boolean) =>
    request<SmbUser>(`/api/users/${id}/status`, {
      method: 'PATCH',
      body: JSON.stringify({ is_active }),
    }),
  deleteUser: (id: number) => request<{ status: string }>(`/api/users/${id}`, { method: 'DELETE' }),

  listGroups: () => request<{ groups: SmbGroup[] }>('/api/groups'),
  createGroup: (payload: { name: string; description: string; members: string[] }) =>
    request<SmbGroup>('/api/groups', { method: 'POST', body: JSON.stringify(payload) }),
  updateGroup: (id: number, payload: { description: string; members: string[] }) =>
    request<SmbGroup>(`/api/groups/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteGroup: (id: number) =>
    request<{ status: string }>(`/api/groups/${id}`, { method: 'DELETE' }),

  // Shares & Recycle
  listShares: () => request<{ shares: SmbShare[] }>('/api/shares'),
  createShare: (payload: Partial<SmbShare> & { prep_mode?: string; prep_group?: string }) =>
    request<SmbShare>('/api/shares', { method: 'POST', body: JSON.stringify(payload) }),
  updateShare: (id: number, payload: Partial<SmbShare>) =>
    request<SmbShare>(`/api/shares/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteShare: (id: number) =>
    request<{ status: string }>(`/api/shares/${id}`, { method: 'DELETE' }),
  adoptShare: (id: number) =>
    request<SmbShare>(`/api/shares/${id}/adopt`, { method: 'POST' }),

  listRecycle: (shareId: number) =>
    request<{ items: RecycleItem[] }>(`/api/shares/${shareId}/recycle`),
  restoreRecycle: (shareId: number, relative_path: string, overwrite = false) =>
    request<{ status: string; path: string }>(`/api/shares/${shareId}/recycle/restore`, {
      method: 'POST',
      body: JSON.stringify({ relative_path, overwrite }),
    }),
  emptyRecycle: (shareId: number, relative_path?: string) => {
    const q = relative_path ? `?relative_path=${encodeURIComponent(relative_path)}` : '';
    return request<{ status: string }>(`/api/shares/${shareId}/recycle${q}`, { method: 'DELETE' });
  },

  // Sessions & Audit
  listSessions: () => request<{ sessions: ActiveSession[] }>('/api/sessions'),
  kickSession: (pid: string) =>
    request<{ status: string }>(`/api/sessions/${encodeURIComponent(pid)}`, { method: 'DELETE' }),
  listLogs: (params: {
    source?: string;
    username?: string;
    share_name?: string;
    action?: string;
    page?: number;
    limit?: number;
  }) => {
    const qs = new URLSearchParams();
    if (params.source) qs.set('source', params.source);
    if (params.username) qs.set('username', params.username);
    if (params.share_name) qs.set('share_name', params.share_name);
    if (params.action) qs.set('action', params.action);
    if (params.page) qs.set('page', String(params.page));
    if (params.limit) qs.set('limit', String(params.limit));
    return request<{ logs: AuditLog[]; total: number; page: number; limit: number }>(
      `/api/logs?${qs.toString()}`
    );
  },
};
