# Rancangan Lengkap Aplikasi: Samba Manager (STB Armbian)

Dokumen ini berisi cetak biru (*blueprint*) arsitektur sistem, struktur database, kontrak API, mekanisme keamanan Linux/Samba, serta struktur proyek untuk aplikasi manajemen Samba berbasis **Go (Single Binary) + SQLite + React SPA** yang dirancang **non-destruktif (mendukung penuh instalasi Samba existing tanpa wipe)**.

## 1. Gambaran Arsitektur Sistem

Aplikasi berjalan sebagai *daemon* tunggal (`samba-mgr`) di STB Armbian dan terikat hanya pada antarmuka jaringan privat (Tailscale `100.x.x.x` / LAN) agar tidak terekspos ke publik.

```
+-------------------------------------------------------------------+
|                        Browser (Laptop / HP)                      |
|                    Akses via Tailscale / LAN                      |
+---------------------------------+---------------------------------+
                                  | HTTP / REST API + SSE
                                  v
+-------------------------------------------------------------------+
|               Single Binary: samba-mgr (Go Service)               |
|                                                                   |
|  +-------------------------+   +-------------------------------+  |
|  |  Embedded React SPA     |   |  REST API & SSE Handler       |  |
|  |  (//go:embed dist/*)    |   |  (Auth, Users, Shares, Logs)  |  |
|  +-------------------------+   +---------------+---------------+  |
|                                                |                  |
|  +-------------------------+   +---------------v---------------+  |
|  |  SQLite Database        |<->|  Discovery & Config Engine    |  |
|  |  (State & Audit Index)  |   |  (Import Existing + Sync)     |  |
|  +-------------------------+   +---------------+---------------+  |
+------------------------------------------------|------------------+
                                                 | Exec (Non-Shell)
                                                 v
+-------------------------------------------------------------------+
|                   OS & Samba Layer (Armbian Linux)                |
|                                                                   |
|  * /usr/local/bin/samba-ctl (Restricted Sudo Wrapper)             |
|  * /etc/samba/smb.conf (Existing / Unmanaged Shares Tetap Aman)   |
|  * /etc/samba/managed_shares.conf (Auto-generated Managed Shares) |
|  * CLI Tools: smbpasswd, pdbedit, smbstatus, smbcontrol, testparm |
|  * Storage Mounts (/mnt/storage/...) + POSIX ACL (setfacl)        |
+-------------------------------------------------------------------+

```

### Prinsip Desain Utama (Non-Destruktif / Existing-Safe)

1. **Zero-Wipe / Coexistence Mode:** Aplikasi **tidak pernah menimpa atau menghapus** konfigurasi `/etc/samba/smb.conf` maupun user `tdbsam` yang sudah ada. Share lama (seperti `SSD-Docker-Sys`, `SSD-Lokal-Storage`, `STB-25-Home`, `STB-28-BigData`) tetap berjalan normal sampai Anda memutuskan untuk mengimpornya ke mode *Managed*.
2. **Modular Include & Backup Otomatis:** Aplikasi cukup menyisipkan baris `include = /etc/samba/managed_shares.conf` di akhir `/etc/samba/smb.conf` (dengan membuat backup `/etc/samba/smb.conf.bak.<timestamp>` terlebih dahulu) dan hanya mengelola isi `managed_shares.conf`.
3. **Auto-Discovery & Import Existing State:** Tersedia perintah `samba-mgr import` dan tombol di Web UI untuk memindai user Samba lama (`pdbedit -L -v`) serta share aktif (`testparm -s`) agar bisa diambil alih secara bertahap tanpa mengubah password lama user maupun menyentuh isi file di disk.
4. **Safe Directory Adoption (No Force Chown):** Saat mengadopsi folder existing yang sudah berisi data (terutama volume Docker atau *BigData*), aplikasi **tidak otomatis** menjalankan `chown -R` secara rekursif kecuali admin secara eksplisit menekan tombol *Fix Permissions* pada folder non-sistem.
5. **Zero-Downtime Reload & Least Privilege:** Perubahan konfigurasi divalidasi dengan `testparm -s` sebelum memanggil `smbcontrol all reload-config`. Service utama berjalan sebagai user non-root (`samba-mgr`) via skrip wrapper tervalidasi `/usr/local/bin/samba-ctl`.

## 2. Mekanisme Migrasi & Coexistence dengan Samba Existing

Untuk memastikan transisi yang 100% aman di STB yang sudah berjalan:

* **Status Share (`unmanaged` vs `managed`):**
  * **`unmanaged` (Read-Only View):** Share yang masih didefinisikan di `/etc/samba/smb.conf` (atau file `include` bawaan lain seperti CasaOS/OpenMediaVault) tetap tampil di dashboard untuk dimonitor sesinya, tetapi tidak akan ditimpa oleh `samba-mgr`.
  * **`managed` (Full Control):** Ketika admin memilih *Adopt/Migrate Share*, aplikasi mengomentari blok share tersebut di `/etc/samba/smb.conf` (dengan backup otomatis) dan memindahkan definisinya ke `/etc/samba/managed_shares.conf` sehingga fitur RBAC, `hide unreadable`, Recycle Bin, dan Audit Log bisa langsung diaktifkan.
* **Sinkronisasi User Existing (`pdbedit`):**
  * Saat startup atau klik *Sync System Users*, `samba-mgr` membaca `pdbedit -L -v` dan mencocokkannya dengan `/etc/passwd` serta `/etc/group`.
  * User existing langsung terdaftar di SQLite beserta UID dan grup Linux-nya **tanpa mereset password SMB yang sudah ada**.
  * User sistem sensitif (`root`, `www-data`, user dengan UID `< 1000`) otomatis ditandai sebagai `system_protected` agar tidak bisa dihapus secara tidak sengaja lewat Web UI.

## 3. Skema Database (SQLite)

Database disimpan di `/var/lib/samba-mgr/data.db` menggunakan mode `WAL` (*Write-Ahead Logging*) agar pembacaan dan penulisan konkuren tetap ringan di eMMC/SD Card STB.

```sql
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

-- 1. Admin Panel Users (untuk login ke Web UI)
CREATE TABLE admin_users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 2. Samba Users (sinkron dengan Linux user & tdbsam existing/baru)
CREATE TABLE smb_users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    linux_uid INTEGER NOT NULL UNIQUE,
    display_name TEXT,
    origin TEXT NOT NULL DEFAULT 'managed' CHECK (origin IN ('imported', 'managed')),
    is_protected BOOLEAN NOT NULL DEFAULT 0, -- 1 untuk user sistem/utama agar tidak terhapus
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 3. Samba Groups (sinkron dengan Linux group existing/baru)
CREATE TABLE smb_groups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE, -- misal: smb_sysadmin, smb_keluarga
    linux_gid INTEGER NOT NULL UNIQUE,
    description TEXT,
    origin TEXT NOT NULL DEFAULT 'managed' CHECK (origin IN ('imported', 'managed')),
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 4. Relasi Many-to-Many User <-> Group
CREATE TABLE smb_user_groups (
    user_id INTEGER NOT NULL,
    group_id INTEGER NOT NULL,
    PRIMARY KEY (user_id, group_id),
    FOREIGN KEY (user_id) REFERENCES smb_users(id) ON DELETE CASCADE,
    FOREIGN KEY (group_id) REFERENCES smb_groups(id) ON DELETE CASCADE
);

-- 5. Konfigurasi Share Folder (Mendukung Unmanaged & Managed)
CREATE TABLE smb_shares (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,          -- Misal: SSD-Docker-Sys, STB-28-BigData
    path TEXT NOT NULL UNIQUE,          -- Path fisik di STB
    comment TEXT,
    management_mode TEXT NOT NULL DEFAULT 'managed' CHECK (management_mode IN ('managed', 'unmanaged')),
    source_file TEXT DEFAULT '/etc/samba/managed_shares.conf',
    raw_extra_options TEXT DEFAULT '',  -- Menyimpan parameter custom lama saat import agar tidak hilang
    browseable BOOLEAN NOT NULL DEFAULT 1,
    guest_ok BOOLEAN NOT NULL DEFAULT 0,
    hide_unreadable BOOLEAN NOT NULL DEFAULT 1,
    enable_recycle BOOLEAN NOT NULL DEFAULT 0,
    enable_audit BOOLEAN NOT NULL DEFAULT 0,
    enable_macos_fruit BOOLEAN NOT NULL DEFAULT 0,
    hosts_allow TEXT DEFAULT '',        -- Kosong = semua, atau '100.64.0.0/10 192.168.1.0/24'
    veto_files TEXT DEFAULT '',         -- Misal: '/*.exe/*.bat/.DS_Store/'
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 6. Hak Akses Granular per Share (RBAC)
CREATE TABLE smb_share_permissions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    share_id INTEGER NOT NULL,
    subject_type TEXT NOT NULL CHECK (subject_type IN ('user', 'group')),
    subject_name TEXT NOT NULL,         -- username atau nama group
    access_level TEXT NOT NULL CHECK (access_level IN ('read', 'write', 'admin', 'deny')),
    FOREIGN KEY (share_id) REFERENCES smb_shares(id) ON DELETE CASCADE,
    UNIQUE (share_id, subject_type, subject_name)
);

-- 7. Audit & Activity Log (dari parser syslog full_audit & aksi admin)
CREATE TABLE audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    source TEXT NOT NULL CHECK (source IN ('samba_vfs', 'admin_panel')),
    username TEXT NOT NULL,
    client_ip TEXT,
    share_name TEXT,
    action TEXT NOT NULL,               -- open, write, unlink, rename, mkdir, import_share, dll
    target_path TEXT,
    status TEXT DEFAULT 'ok',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_audit_created_at ON audit_logs(created_at DESC);
CREATE INDEX idx_audit_username ON audit_logs(username);
```

## 4. Lapisan Eksekusi OS & Keamanan (`samba-ctl`)

Untuk mencegah celah *command injection* dan melindungi data lama, aplikasi Go memanggil `sudo /usr/local/bin/samba-ctl <subcommand> <args...>` dengan validasi ketat regex `^[a-zA-Z0-9_-]+$` pada nama user, grup, dan share.

### Daftar Perintah `samba-ctl`

| Subcommand | Aksi Sistem yang Dijalankan |
| :--- | :--- |
| `discover-users` | Menjalankan `pdbedit -L -v` dan membaca grup Linux user untuk diimpor ke database secara *read-only* |
| `discover-shares` | Menjalankan `testparm -s` untuk membaca daftar share existing dan lokasi file definisinya |
| `adopt-share <share>` | Membuat backup `/etc/samba/smb.conf.bak.<ts>`, mengomentari blok `[<share>]` di file lama, dan memastikan `include = /etc/samba/managed_shares.conf` terpasang |
| `user-create <user>` | Mengecek apakah user Linux sudah ada (`id -u <user>`); jika belum, membuat `useradd -M -s /usr/sbin/nologin <user>` |
| `user-passwd <user>` | Membaca password dari `stdin`, lalu menjalankan `smbpasswd -a -s <user>` & `smbpasswd -e <user>` |
| `user-toggle <user> <enable\|disable>` | Menjalankan `smbpasswd -e <user>` atau `smbpasswd -d <user>` |
| `user-delete <user>` | Menghapus dari Samba (`smbpasswd -x <user>`); hanya menghapus user Linux jika dibuat oleh `samba-mgr` (bukan user login existing) |
| `group-sync <group> <user1,user2>` | `groupadd -f <group>` dan sinkronisasi anggota grup via `gpasswd -M` |
| `prep-dir <path> <group> <mode>` | Mode `safe`: hanya `mkdir -p` jika belum ada (tidak menyentuh ownership data lama). Mode `acl`: menerapkan `setfacl -m g:<group>:rwx` tanpa mengubah pemilik asli file Docker/sistem |
| `apply-config <temp_file>` | Validasi `testparm -s <temp_file>`, backup `managed_shares.conf` sebelumnya, timpa file baru, lalu `smbcontrol all reload-config` |
| `status-json` | Menjalankan `smbstatus -j` untuk mengambil sesi aktif dan file locks dalam format JSON |
| `kick-pid <pid>` | Memvalidasi bahwa `<pid>` milik proses `smbd`, lalu mengirim `SIGTERM` |

### Konfigurasi `/etc/sudoers.d/samba-mgr`

```text
samba-mgr ALL=(root) NOPASSWD: /usr/local/bin/samba-ctl *
```

## 5. Template Konfigurasi Samba yang Dihasilkan

Saat share existing diadopsi ke `managed_shares.conf`, parameter custom lama tetap dipertahankan di bawah komentar `# Preserved existing options` agar perilaku lama (seperti `force user` pada volume Docker) tidak rusak.

```ini
# AUTO-GENERATED BY samba-mgr. DO NOT EDIT MANUALLY.

[SSD-Docker-Sys]
    comment = Volume Data Docker (Restricted)
    path = /mnt/ssd/docker-sys
    browseable = no
    guest ok = no
    valid users = @smb_sysadmin
    write list = @smb_sysadmin
    admin users = @smb_sysadmin
    hide unreadable = yes
    # Preserved existing options
    force user = root

[STB-28-BigData]
    comment = Penyimpanan Utama BigData
    path = /mnt/hdd/bigdata
    browseable = yes
    guest ok = no
    valid users = @smb_keluarga, @smb_sysadmin
    read list = @smb_keluarga
    write list = @smb_sysadmin
    hide unreadable = yes
    vfs objects = recycle full_audit
    recycle:repository = .recycle/%U
    recycle:keeptree = yes
    recycle:versions = yes
    recycle:touch = yes
    recycle:exclude = *.tmp, *.temp, ~$*
    full_audit:prefix = %u|%I|%S
    full_audit:success = mkdir rmdir unlink rename write
    full_audit:failure = none
    full_audit:facility = local5
    full_audit:priority = notice
```

## 6. Spesifikasi REST API & Real-Time Stream

Semua endpoint `/api/*` dilindungi oleh middleware JWT / HTTP-Only Session Cookie.

### Autentikasi, Sistem & Discovery

* `POST /api/auth/login` & `POST /api/auth/logout` — Autentikasi admin panel.
* `GET /api/system/overview` — Info versi Samba, status service `smbd`/`nmbd`, penggunaan disk per mount point (`/mnt/*`), dan ringkasan share *Managed vs Unmanaged*.
* `POST /api/system/discover` — Memindai ulang user Samba (`pdbedit`) dan share existing (`testparm`) secara non-destruktif.
* `GET /api/system/directories?path=/mnt` — Directory browser aman untuk memilih folder saat membuat share baru.

### Manajemen User & Group

* `GET /api/users` — Daftar user Samba (menampilkan badge `Imported` vs `Managed`, grup, dan status aktif/nonaktif).
* `POST /api/users` — Buat user baru + set password awal.
* `PATCH /api/users/:id/password` — Reset password user.
* `PATCH /api/users/:id/status` — Aktifkan atau suspend user (`is_active`).
* `DELETE /api/users/:id` — Hapus user (diblokir otomatis jika `is_protected = 1`).
* `GET /api/groups` & `POST /api/groups` — Kelola grup dan daftar anggotanya.

### Manajemen Share, Adoption & Recycle Bin

* `GET /api/shares` — Daftar seluruh share (baik `managed` maupun `unmanaged`) beserta matriks permission.
* `POST /api/shares/:id/adopt` — Memindahkan share `unmanaged` existing ke `managed_shares.conf` dengan backup otomatis `smb.conf`.
* `POST /api/shares` — Buat share baru dan reload Samba.
* `PUT /api/shares/:id` — Update parameter share (RBAC, `browseable`, `hide_unreadable`, Recycle Bin, Audit, Host Allow, Veto Files) dan reload Samba.
* `DELETE /api/shares/:id` — Hapus share dari konfigurasi Samba (**tidak pernah menghapus folder/file fisik di disk**).
* `GET /api/shares/:id/recycle`, `POST /api/shares/:id/recycle/restore`, `DELETE /api/shares/:id/recycle` — Kelola file terhapus di `.recycle/`.

### Monitoring & Audit Log

* `GET /api/sessions` — Parse output `smbstatus -j` (user terkoneksi, IP Tailscale/LAN, share yang dibuka, dan file yang sedang terkunci).
* `DELETE /api/sessions/:pid` — Putus paksa koneksi client tertentu.
* `GET /api/logs` — Query log audit dengan filter (`username`, `share_name`, `action`, rentang tanggal).
* `GET /api/events/stream` — Endpoint **Server-Sent Events (SSE)** untuk pembaruan langsung sesi aktif dan log aktivitas.

## 7. Desain Antarmuka Web UI (React + Tailwind)

Antarmuka terdiri dari 5 halaman utama yang fokus pada keamanan data existing:

1. **Dashboard Overview:**
   * Kartu metrik: Total User Aktif, Share (*Managed* / *Unmanaged*), Koneksi Client Saat Ini, Kapasitas Disk STB.
   * Tabel **Active Connections** (IP Client, User, Share, File Terkunci) dengan tombol *Disconnect*.
2. **Users & Groups:**
   * Tombol **Sync Existing Users** untuk menarik user Samba lama tanpa mengubah password.
   * Tabel user dengan badge asal (`Imported` / `Managed`), status (`Active` / `Suspended`), tag grup, serta aksi cepat *Reset Password* dan *Toggle Status*.
3. **Shares Manager:**
   * Menampilkan daftar share existing (seperti `SSD-Docker-Sys`, `SSD-Lokal-Storage`, `STB-25-Home`, `STB-28-BigData`).
   * Share yang belum dikelola menampilkan tombol **Adopt Share** (dengan preview diff konfigurasi sebelum diterapkan).
   * Drawer pengaturan RBAC (`Read`, `Write`, `Admin`, `Deny` per user/grup), toggle `Hide Unreadable` / `Browseable`, dan opsi VFS.
4. **Network Recycle Bin:**
   * Browser file terhapus per share lengkap dengan ukuran file, user yang menghapus, dan tombol **Restore** atau **Purge**.
5. **Audit Trail:**
   * Tabel riwayat aktivitas file (`DELETE`, `RENAME`, `WRITE`, `MKDIR`) serta log perubahan konfigurasi oleh admin.

## 8. Struktur Direktori Proyek

```text
samba-mgr/
├── cmd/
│   └── samba-mgr/
│       └── main.go                 # Entrypoint CLI (serve, import, user, doctor, rollback)
├── internal/
│   ├── api/
│   │   ├── router.go               # Chi/Echo HTTP router & middleware auth
│   │   ├── handlers_user.go        # Endpoint users & groups
│   │   ├── handlers_share.go       # Endpoint shares, adopt existing & recycle bin
│   │   ├── handlers_monitor.go     # Endpoint smbstatus & SSE stream
│   │   └── embed.go                # //go:embed all:dist
│   ├── config/
│   │   ├── importer.go             # Parser testparm -s & pdbedit -L -v (non-destruktif)
│   │   └── generator.go            # Render managed_shares.conf & validasi
│   ├── db/
│   │   ├── sqlite.go               # Koneksi SQLite (modernc.org/sqlite) & migrasi
│   │   └── queries.go              # Repository CRUD
│   ├── audit/
│   │   └── collector.go            # Listener syslog/rsyslog untuk full_audit
│   └── sysctl/
│       └── executor.go             # Wrapper pemanggilan sudo /usr/local/bin/samba-ctl
├── scripts/
│   ├── samba-ctl.sh                # Script root wrapper tervalidasi + auto-backup
│   ├── rsyslog-samba-audit.conf    # Routing log local5 ke aplikasi
│   └── samba-mgr.service           # Unit file systemd
├── web/                            # Frontend React + Vite + Tailwind + Lucide Icons
│   ├── src/
│   │   ├── components/
│   │   ├── pages/
│   │   └── lib/api.ts
│   └── package.json
├── Makefile                        # Build frontend + cross-compile GOOS=linux GOARCH=arm64
└── go.mod
```

## 9. Roadmap Implementasi Bertahap

* **Fase 1 — Fondasi Aman & Auto-Discovery (Hari 1):**
  * Buat skrip `/usr/local/bin/samba-ctl` dengan fitur auto-backup `smb.conf` dan aturan `/etc/sudoers.d/samba-mgr`.
  * Implementasi `samba-mgr doctor` dan `samba-mgr import` untuk memindai user (`pdbedit`) dan share existing (`SSD-Docker-Sys`, `SSD-Lokal-Storage`, `STB-25-Home`, `STB-28-BigData`) dalam mode `unmanaged` tanpa mengubah file konfigurasi apa pun.
* **Fase 2 — Core Engine, Adoption & REST API (Hari 2–3):**
  * Implementasi fitur *Adopt Share* yang memindahkan satu per satu share ke `managed_shares.conf` setelah validasi `testparm -s`.
  * Implementasi CRUD User, Group, dan RBAC (`valid users`, `read list`, `write list`, `hide unreadable`).
  * Implementasi endpoint `smbstatus -j` untuk monitoring sesi aktif.
* **Fase 3 — Web UI & Single Binary Packaging (Hari 4–5):**
  * Bangun halaman Dashboard, Users/Groups, dan Shares Manager (termasuk wizard *Adopt Share*) di React.
  * Konfigurasi `Makefile` untuk build frontend ke `internal/api/dist` lalu compile binary `linux/arm64`.
  * Deploy ke STB sebagai `systemd` service yang bind ke IP Tailscale STB.
* **Fase 4 — Fitur Lanjutan VFS (Hari 6+):**
  * Aktifkan modul `recycle` beserta UI Restore/Purge pada share kolaborasi (`SSD-Lokal-Storage` / `STB-28-BigData`).
  * Hubungkan `rsyslog` (`full_audit`) ke collector Go untuk menampilkan Audit Trail lengkap.