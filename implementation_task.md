# SambaDeck (`sambadeck`) — Granular Implementation Checklist

Dokumen ini memecah pengembangan **SambaDeck** menjadi *atomic tasks* berurutan dari nol (0) hingga siap produksi di STB Armbian. Setiap task dirancang agar dapat dieksekusi secara mandiri tanpa membebani konteks (*context window*) AI coding agent.

**Konvensi Penamaan Proyek:**
- **Nama Aplikasi:** SambaDeck
- **Binary & CLI:** `sambadeck` (`/usr/local/bin/sambadeck`)
- **Wrapper Script:** `sambadeck-ctl` (`/usr/local/bin/sambadeck-ctl`)
- **System User & Service:** `sambadeck` (`sambadeck.service`)
- **Data Directory:** `/var/lib/sambadeck/` (SQLite: `data.db`)
- **Config Include:** `/etc/samba/managed_shares.conf`

---

## Phase 0: Project Scaffolding & Environment Setup

- [x] **T0.1 — Initialize Go Module & Directory Tree**
  - Buat struktur direktori: `cmd/sambadeck`, `internal/{api,config,db,audit,sysctl}`, `scripts`, `web`.
  - Jalankan `go mod init github.com/local/sambadeck`.
  - Tambahkan dependensi minimal: `github.com/go-chi/chi/v5`, `modernc.org/sqlite`, `golang.org/x/crypto`.
- [x] **T0.2 — Initialize Frontend React + Vite + Tailwind**
  - Inisialisasi proyek Vite React TypeScript di folder `web/`.
  - Install `tailwindcss`, `lucide-react`, dan konfigurasi `vite.config.ts` agar hasil build (`npm run build`) langsung keluar ke `../internal/api/dist`.
- [x] **T0.3 — Create Cross-Compile & Build `Makefile`**
  - Buat `Makefile` dengan target:
    - `build-ui`: build frontend React ke `internal/api/dist`.
    - `build-arm64`: kompilasi `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/sambadeck-arm64 ./cmd/sambadeck`.
    - `build-local`: kompilasi binary lokal untuk testing.

---

## Phase 1: Security Wrapper & OS Integration Layer

- [x] **T1.1 — Create Restricted Root Wrapper (`scripts/sambadeck-ctl.sh`)**
  - Buat skrip bash dengan `set -euo pipefail` dan validasi input regex ketat (`^[a-zA-Z0-9_-]+$`) untuk mencegah *command injection*.
  - Implementasikan subcommand: `discover-users`, `discover-shares`, `adopt-share`, `user-create`, `user-passwd`, `user-toggle`, `user-delete`, `group-sync`, `prep-dir`, `apply-config`, `status-json`, `kick-pid`.
  - Pastikan setiap modifikasi file di `/etc/samba/` selalu membuat backup `/etc/samba/smb.conf.bak.<timestamp>` dan menjalankan validasi `testparm -s` sebelum `smbcontrol all reload-config`.
- [x] **T1.2 — Create Sudoers & Systemd Service Templates**
  - Buat `scripts/sudoers-sambadeck`: `sambadeck ALL=(root) NOPASSWD: /usr/local/bin/sambadeck-ctl *`.
  - Buat `scripts/sambadeck.service` yang berjalan sebagai user `sambadeck`, binding ke port `8095` (atau variabel environment `SAMBADECK_ADDR`), dengan `Restart=always`.
- [x] **T1.3 — Implement Go OS Executor (`internal/sysctl/executor.go`)**
  - Buat struct `Executor` yang mengeksekusi `sudo /usr/local/bin/sambadeck-ctl` menggunakan `exec.Command` (tanpa shell `/bin/sh -c`).
  - Tambahkan mode `DryRun` (untuk unit testing di mesin non-STB) dan sanitasi argumen sebelum eksekusi.

---

## Phase 2: SQLite Database & Migration Engine

- [x] **T2.1 — Implement SQLite Connection & Pragmas (`internal/db/sqlite.go`)**
  - Buka koneksi SQLite menggunakan driver `modernc.org/sqlite`.
  - Aktifkan `PRAGMA journal_mode = WAL;`, `PRAGMA foreign_keys = ON;`, dan `PRAGMA busy_timeout = 5000;`.
- [x] **T2.2 — Create Schema Migrations (`internal/db/migrations.go`)**
  - Buat sistem migrasi SQL tertanam (`//go:embed migrations/*.sql`).
  - Definisikan tabel: `admin_users`, `smb_users`, `smb_groups`, `smb_user_groups`, `smb_shares`, `smb_share_permissions`, dan `audit_logs`.
- [x] **T2.3 — Implement Repository CRUD (`internal/db/queries.go`)**
  - Tulis fungsi query terstruktur untuk Admin Auth, Users (termasuk flag `origin` & `is_protected`), Groups, Shares (termasuk `management_mode`), Share Permissions, dan Audit Logs dengan pagination.

---

## Phase 3: Non-Destructive Discovery & Config Generator

- [x] **T3.1 — Implement Existing User Discovery (`internal/config/importer_users.go`)**
  - Parse output `pdbedit -L -v` dan `/etc/group` untuk mengambil daftar user Samba existing beserta UID dan grupnya.
  - Simpan/upsert ke `smb_users` dengan `origin = 'imported'` tanpa mengubah password SMB existing. Tandai UID `< 1000` atau user sistem sebagai `is_protected = 1`.
- [x] **T3.2 — Implement Existing Share Discovery (`internal/config/importer_shares.go`)**
  - Parse output `testparm -s` untuk mendeteksi blok `[share_name]` yang sudah aktif (seperti `SSD-Docker-Sys`, `SSD-Lokal-Storage`, `STB-25-Home`, `STB-28-BigData`).
  - Masukkan ke `smb_shares` dengan `management_mode = 'unmanaged'` serta simpan parameter kustom lama ke kolom `raw_extra_options`.
- [x] **T3.3 — Implement Config Renderer (`internal/config/generator.go`)**
  - Buat generator yang merender seluruh share dengan `management_mode = 'managed'` menjadi string konfigurasi valid untuk `/etc/samba/managed_shares.conf`.
  - Sertakan blok `valid users`, `read list`, `write list`, `admin users`, `hide unreadable`, opsi VFS (`recycle`, `full_audit`, `fruit`), dan baris `# Preserved existing options` dari `raw_extra_options`.
- [x] **T3.4 — Write Unit Tests for Parser & Generator (`internal/config/config_test.go`)**
  - Uji parsing sampel output `testparm -s` dan `pdbedit -L -v`.
  - Uji output render `managed_shares.conf` untuk memastikan sintaks valid dan parameter lama tidak hilang.

---

## Phase 4: CLI Subcommands (`cmd/sambadeck`)

- [x] **T4.1 — Build CLI Router & Flags (`cmd/sambadeck/main.go`)**
  - Implementasikan subcommand CLI tanpa library berat (pakai `flag` standar atau `cobra`):
    - `sambadeck serve`: menjalankan HTTP server Web UI & API.
    - `sambadeck import`: menjalankan discovery user & share existing ke SQLite secara interaktif/otomatis.
    - `sambadeck doctor`: mengecek keberadaan `smbd`, `pdbedit`, `testparm`, izin `sudoers`, dan keberadaan `include = /etc/samba/managed_shares.conf`.
    - `sambadeck admin-reset`: membuat atau mereset password akun admin Web UI lewat terminal darurat.

---

## Phase 5: Backend REST API & Real-Time Monitor

- [x] **T5.1 — Setup HTTP Router, Embedded Static & Auth Middleware (`internal/api/router.go`)**
  - Konfigurasi `chi` router dengan middleware logging, recovery, dan validasi session cookie/JWT untuk endpoint `/api/*`.
  - Serve file frontend dari `//go:embed all:dist` dengan SPA fallback ke `index.html`.
- [x] **T5.2 — Implement System & Discovery Endpoints (`internal/api/handlers_system.go`)**
  - `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/me`.
  - `GET /api/system/overview` (status `smbd`, versi Samba, disk usage `syscall.Statfs` pada mount point `/mnt/*`).
  - `POST /api/system/discover` (memicu sinkronisasi user & share existing).
  - `GET /api/system/directories` (directory picker dengan proteksi *path traversal*).
- [x] **T5.3 — Implement User & Group Endpoints (`internal/api/handlers_user.go`)**
  - `GET /api/users`, `POST /api/users`, `PATCH /api/users/{id}/password`, `PATCH /api/users/{id}/status`, `DELETE /api/users/{id}` (tolak jika `is_protected = 1`).
  - `GET /api/groups`, `POST /api/groups`, `PUT /api/groups/{id}`, `DELETE /api/groups/{id}`.
- [x] **T5.4 — Implement Share, Adoption & Recycle Bin Endpoints (`internal/api/handlers_share.go`)**
  - `GET /api/shares`, `POST /api/shares`, `PUT /api/shares/{id}`, `DELETE /api/shares/{id}` (hanya hapus config, dilarang menghapus folder fisik).
  - `POST /api/shares/{id}/adopt`: pindahkan share `unmanaged` ke `managed` via `sambadeck-ctl adopt-share` lalu regenerate `managed_shares.conf`.
  - `GET /api/shares/{id}/recycle`, `POST /api/shares/{id}/recycle/restore`, `DELETE /api/shares/{id}/recycle`.
- [x] **T5.5 — Implement Live Session & Audit Endpoints (`internal/api/handlers_monitor.go`)**
  - `GET /api/sessions`: parse JSON dari `sambadeck-ctl status-json` (`smbstatus -j`).
  - `DELETE /api/sessions/{pid}`: panggil `sambadeck-ctl kick-pid`.
  - `GET /api/logs` & `GET /api/events/stream` (Server-Sent Events untuk update sesi & log real-time).

---

## Phase 6: VFS Audit Log Collector

- [x] **T6.1 — Implement Syslog/UDP Audit Listener (`internal/audit/collector.go`)**
  - Buat listener UDP lokal (`127.0.0.1:5514`) untuk menerima log fasilitas `local5` dari `rsyslog` (`full_audit`).
  - Parse format `username|client_ip|share_name|action|status|target_path` dan simpan ke tabel `audit_logs` secara *batch* agar ramah I/O eMMC/SD Card.
- [x] **T6.2 — Create Rsyslog Forwarding Config (`scripts/rsyslog-sambadeck.conf`)**
  - Buat template konfigurasi `local5.notice @127.0.0.1:5514` untuk `/etc/rsyslog.d/30-sambadeck.conf`.

---

## Phase 7: Frontend Web UI (`web/`)

- [ ] **T7.1 — Setup API Client, Auth Context & App Shell (`web/src/lib/`, `web/src/components/`)**
  - Buat typed fetch wrapper (`api.ts`), halaman Login, dan layout sidebar navigasi (Overview, Users & Groups, Shares Manager, Recycle Bin, Audit Trail).
- [ ] **T7.2 — Build Dashboard Overview Page (`web/src/pages/Dashboard.tsx`)**
  - Tampilkan kartu metrik (Active Users, Managed/Unmanaged Shares, Active Clients, Storage Usage).
  - Tampilkan tabel koneksi aktif real-time dengan tombol **Disconnect**.
- [ ] **T7.3 — Build Users & Groups Page (`web/src/pages/UsersGroups.tsx`)**
  - Tombol **Sync Existing Users**, tabel user dengan badge `Imported`/`Managed` dan `Protected`, modal tambah user, reset password, toggle aktif/suspend, dan manajemen grup.
- [ ] **T7.4 — Build Shares Manager & Adopt Wizard (`web/src/pages/Shares.tsx`)**
  - Tampilkan daftar share dengan indikator status `Managed` vs `Unmanaged`.
  - Buat modal **Adopt Share** (menampilkan peringatan keamanan & opsi proteksi untuk share sensitif seperti `SSD-Docker-Sys`).
  - Buat drawer editor RBAC (`Read`, `Write`, `Admin`, `Deny`), `hide_unreadable`, `browseable`, dan toggle VFS (`Recycle Bin`, `Full Audit`, `macOS Fruit`).
- [ ] **T7.5 — Build Recycle Bin & Audit Trail Pages (`web/src/pages/RecycleBin.tsx`, `AuditLogs.tsx`)**
  - Antarmuka daftar file di `.recycle/` per share dengan aksi **Restore** dan **Empty Trash**.
  - Tabel pencarian & filter log aktivitas file serta perubahan konfigurasi.

---

## Phase 8: Packaging, Installation & Verification on STB

- [x] **T8.1 — Create Installer Script (`scripts/install.sh`)**
  - Buat skrip instalasi non-destruktif yang:
    1. Membuat user sistem `sambadeck` dan direktori `/var/lib/sambadeck`.
    2. Menyalin binary `sambadeck` dan `sambadeck-ctl` ke `/usr/local/bin/`.
    3. Memasang `/etc/sudoers.d/sambadeck` dan `/etc/systemd/system/sambadeck.service`.
    4. Menjalankan `sambadeck doctor` dan `sambadeck import` secara otomatis.
- [ ] **T8.2 — End-to-End Smoke Test on STB Armbian**
  - Verifikasi 4 share existing (`SSD-Docker-Sys`, `SSD-Lokal-Storage`, `STB-25-Home`, `STB-28-BigData`) tetap bisa diakses dari Windows Explorer tanpa gangguan.
  - Uji coba *Adopt* pada 1 share non-kritis terlebih dahulu, verifikasi login user dari Windows, lalu aktifkan service `sambadeck` pada IP Tailscale STB.