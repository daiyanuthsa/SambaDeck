# SambaDeck (`sambadeck`)

SambaDeck is a non-destructive Samba management web application and CLI built as a single Go binary (`//go:embed`) with SQLite and an embedded React SPA, targeting Armbian Linux STB (`linux/arm64`) accessed over Tailscale / private LAN.

## Naming & System Conventions

- **App / Binary / System User / Service:** `sambadeck` (`/usr/local/bin/sambadeck`, `sambadeck.service`)
- **Restricted Root Wrapper:** `sambadeck-ctl` (`/usr/local/bin/sambadeck-ctl`)
- **Data Directory & DB:** `/var/lib/sambadeck/data.db` (SQLite with `WAL`, `foreign_keys=ON`, `busy_timeout=5000`)
- **Managed Samba Include:** `/etc/samba/managed_shares.conf` (included from `/etc/samba/smb.conf`)
- **Go Module:** `github.com/local/sambadeck` (Go `1.26.0`)

## Repository Layout

- `cmd/sambadeck/` — CLI entrypoint (`serve`, `import`, `doctor`, `admin-reset`)
- `internal/api/` — HTTP router (`chi/v5`), auth middleware, REST handlers, SSE stream, and embedded frontend (`dist/`)
- `internal/config/` — Existing Samba user/share discovery (`pdbedit`, `testparm`) and `managed_shares.conf` renderer
- `internal/db/` — SQLite connection, embedded SQL migrations, and repository queries (`modernc.org/sqlite`)
- `internal/audit/` — Local UDP syslog listener (`127.0.0.1:5514`, `local5`) for Samba `full_audit` logs
- `internal/sysctl/` — Non-shell `exec.Command` executor for `sudo /usr/local/bin/sambadeck-ctl` (with `DryRun` support)
- `scripts/` — `sambadeck-ctl.sh`, `sudoers-sambadeck`, `sambadeck.service`, `rsyslog-sambadeck.conf`, `install.sh`
- `web/` — Frontend React + TypeScript + Vite + Tailwind CSS SPA (builds into `internal/api/dist`)

## Core Architecture & Safety Rules

1. **Non-Destructive / Zero-Wipe Coexistence:**
   - Never overwrite or wipe existing `/etc/samba/smb.conf` or `tdbsam` user passwords.
   - Existing shares remain `unmanaged` (read-only view) until explicitly adopted into `managed` mode via `sambadeck-ctl adopt-share`.
   - Always preserve custom parameters from imported shares under `# Preserved existing options` in `managed_shares.conf`.
   - Never run recursive `chown -R` on existing data directories; use `prep-dir` safe/ACL modes only.
   - Deleting a share only removes Samba configuration; never delete physical directories on disk.
   - Users with `is_protected = 1` (e.g., `root`, system accounts, UID `< 1000`) cannot be deleted via API/UI.
2. **OS Execution & Input Validation:**
   - All privileged OS actions must go through `internal/sysctl` calling `sudo /usr/local/bin/sambadeck-ctl` directly via `exec.Command` (never `/bin/sh -c`).
   - Strictly validate user, group, and share names with `^[a-zA-Z0-9_-]+$` to prevent command injection.
   - Every `/etc/samba/` modification must create a timestamped backup (`smb.conf.bak.<timestamp>`) and validate with `testparm -s` before `smbcontrol all reload-config`.
3. **Cross-Compilation & Embedded UI:**
   - `CGO_ENABLED=0` is required for static `linux/arm64` builds (`modernc.org/sqlite` is pure Go).
   - Frontend builds output to `internal/api/dist` and are embedded into the Go binary.

## Reference Documents

- Architecture blueprint: [rancangan_lengkap_aplikasi_samba_manager.md](rancangan_lengkap_aplikasi_samba_manager.md)
- Implementation checklist: [implementation_task.md](implementation_task.md)
