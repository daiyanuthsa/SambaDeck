-- 1. Admin Panel Users (Web UI authentication)
CREATE TABLE IF NOT EXISTS admin_users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 2. Samba Users (synced with Linux users & existing/new tdbsam)
CREATE TABLE IF NOT EXISTS smb_users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    linux_uid INTEGER NOT NULL UNIQUE,
    display_name TEXT NOT NULL DEFAULT '',
    origin TEXT NOT NULL DEFAULT 'managed' CHECK (origin IN ('imported', 'managed')),
    is_protected BOOLEAN NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 3. Samba Groups (synced with Linux groups)
CREATE TABLE IF NOT EXISTS smb_groups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    linux_gid INTEGER NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    origin TEXT NOT NULL DEFAULT 'managed' CHECK (origin IN ('imported', 'managed')),
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 4. Many-to-Many User <-> Group
CREATE TABLE IF NOT EXISTS smb_user_groups (
    user_id INTEGER NOT NULL,
    group_id INTEGER NOT NULL,
    PRIMARY KEY (user_id, group_id),
    FOREIGN KEY (user_id) REFERENCES smb_users(id) ON DELETE CASCADE,
    FOREIGN KEY (group_id) REFERENCES smb_groups(id) ON DELETE CASCADE
);

-- 5. Share Folder Configurations (Unmanaged & Managed)
CREATE TABLE IF NOT EXISTS smb_shares (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    path TEXT NOT NULL UNIQUE,
    comment TEXT NOT NULL DEFAULT '',
    management_mode TEXT NOT NULL DEFAULT 'managed' CHECK (management_mode IN ('managed', 'unmanaged')),
    source_file TEXT NOT NULL DEFAULT '/etc/samba/managed_shares.conf',
    raw_extra_options TEXT NOT NULL DEFAULT '',
    browseable BOOLEAN NOT NULL DEFAULT 1,
    guest_ok BOOLEAN NOT NULL DEFAULT 0,
    hide_unreadable BOOLEAN NOT NULL DEFAULT 1,
    enable_recycle BOOLEAN NOT NULL DEFAULT 0,
    enable_audit BOOLEAN NOT NULL DEFAULT 0,
    enable_macos_fruit BOOLEAN NOT NULL DEFAULT 0,
    hosts_allow TEXT NOT NULL DEFAULT '',
    veto_files TEXT NOT NULL DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 6. Granular RBAC Permissions per Share
CREATE TABLE IF NOT EXISTS smb_share_permissions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    share_id INTEGER NOT NULL,
    subject_type TEXT NOT NULL CHECK (subject_type IN ('user', 'group')),
    subject_name TEXT NOT NULL,
    access_level TEXT NOT NULL CHECK (access_level IN ('read', 'write', 'admin', 'deny')),
    FOREIGN KEY (share_id) REFERENCES smb_shares(id) ON DELETE CASCADE,
    UNIQUE (share_id, subject_type, subject_name)
);

-- 7. Audit & Activity Log (from syslog full_audit & admin actions)
CREATE TABLE IF NOT EXISTS audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    source TEXT NOT NULL CHECK (source IN ('samba_vfs', 'admin_panel')),
    username TEXT NOT NULL,
    client_ip TEXT NOT NULL DEFAULT '',
    share_name TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    target_path TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'ok',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_audit_created_at ON audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_username ON audit_logs(username);
