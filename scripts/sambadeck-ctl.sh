#!/usr/bin/env bash
set -euo pipefail

# SambaDeck Restricted Root Wrapper (/usr/local/bin/sambadeck-ctl)
# Executed by the non-root `sambadeck` service via sudoers.

readonly SMB_CONF="/etc/samba/smb.conf"
readonly MANAGED_SHARES_CONF="/etc/samba/managed_shares.conf"
readonly NAME_REGEX='^[a-zA-Z0-9_-]+$'
readonly PATH_REGEX='^/[a-zA-Z0-9_./-]+$'
readonly PID_REGEX='^[0-9]+$'

die() {
    echo "ERROR: $*" >&2
    exit 1
}

validate_name() {
    local val="$1"
    local label="${2:-identifier}"
    [[ -n "$val" ]] || die "$label cannot be empty"
    [[ "$val" =~ $NAME_REGEX ]] || die "Invalid $label '$val': must match $NAME_REGEX"
}

validate_path() {
    local p="$1"
    [[ -n "$p" ]] || die "Path cannot be empty"
    [[ "$p" =~ $PATH_REGEX ]] || die "Invalid path '$p'"
    [[ "$p" != *".."* ]] || die "Path traversal ('..') is not allowed"
    case "$p" in
        /|/bin|/bin/*|/boot|/boot/*|/dev|/dev/*|/etc|/etc/*|/lib|/lib/*|/lib64|/lib64/*|/proc|/proc/*|/root|/root/*|/run|/run/*|/sbin|/sbin/*|/sys|/sys/*|/usr|/usr/*)
            die "Refusing to operate on protected system path '$p'"
            ;;
    esac
}

validate_pid() {
    local pid="$1"
    [[ "$pid" =~ $PID_REGEX ]] || die "Invalid PID '$pid'"
    [[ "$pid" -gt 1 ]] || die "Refusing to signal PID '$pid'"
}

backup_samba_configs() {
    local ts
    ts="$(date +%Y%m%d%H%M%S)"
    if [[ -f "$SMB_CONF" ]]; then
        cp -a "$SMB_CONF" "${SMB_CONF}.bak.${ts}"
    fi
    if [[ -f "$MANAGED_SHARES_CONF" ]]; then
        cp -a "$MANAGED_SHARES_CONF" "${MANAGED_SHARES_CONF}.bak.${ts}"
    fi
    echo "$ts"
}

validate_and_reload() {
    testparm -s >/dev/null 2>&1 || die "Samba configuration validation (testparm -s) failed"
    smbcontrol all reload-config
}

cmd_discover_users() {
    pdbedit -L -v
}

cmd_discover_shares() {
    testparm -s 2>/dev/null
}

cmd_adopt_share() {
    local share="${1:-}"
    validate_name "$share" "share name"
    [[ -f "$SMB_CONF" ]] || die "$SMB_CONF not found"

    local ts
    ts="$(backup_samba_configs)"

    # Collect smb.conf and any included config files (excluding managed_shares.conf)
    local -a conf_files=("$SMB_CONF")
    local inc_line inc_path
    while IFS= read -r inc_line; do
        inc_path="$(echo "$inc_line" | sed -E 's/^[[:space:]]*include[[:space:]]*=[[:space:]]*//' | tr -d '\r' | xargs)"
        if [[ -n "$inc_path" && "$inc_path" != "$MANAGED_SHARES_CONF" && -f "$inc_path" ]]; then
            conf_files+=("$inc_path")
        fi
    done < <(grep -Ei '^[[:space:]]*include[[:space:]]*=' "$SMB_CONF" || true)

    local target_file=""
    local already_adopted=0
    local f
    for f in "${conf_files[@]}"; do
        if grep -Eqi "^[[:space:]]*\[${share}\][[:space:]]*$" "$f"; then
            target_file="$f"
            break
        fi
        if grep -Eqi "^#[[:space:]]*\[adopted-by-sambadeck\][[:space:]]*\[${share}\]" "$f"; then
            already_adopted=1
        fi
    done

    local tmp_smb
    tmp_smb="$(mktemp)"
    trap 'rm -f "${tmp_smb:-}"' RETURN

    if [[ -n "$target_file" ]]; then
        if [[ "$target_file" != "$SMB_CONF" ]]; then
            cp -a "$target_file" "${target_file}.bak.${ts}"
        fi

        # Comment out only the target [share] section in target_file
        awk -v target="$share" '
        BEGIN { in_target = 0; found = 0 }
        /^[[:space:]]*\[.*\][[:space:]]*$/ {
            line = $0
            gsub(/^[[:space:]]*\[|\][[:space:]]*$/, "", line)
            if (tolower(line) == tolower(target)) {
                in_target = 1
                found = 1
            } else {
                in_target = 0
            }
        }
        {
            if (in_target == 1) {
                print "# [adopted-by-sambadeck] " $0
            } else {
                print $0
            }
        }
        END {
            if (found == 0) {
                exit 2
            }
        }' "$target_file" > "$tmp_smb" || die "Failed to process $target_file"

        cp "$tmp_smb" "$target_file"
        chmod 0644 "$target_file"
    elif [[ "$already_adopted" -eq 0 ]]; then
        die "Share '[$share]' not found in $SMB_CONF or included files"
    fi

    # Ensure managed_shares.conf exists and is included in smb.conf
    touch "$MANAGED_SHARES_CONF"
    chmod 0644 "$MANAGED_SHARES_CONF"

    if ! grep -Eq "^[[:space:]]*include[[:space:]]*=[[:space:]]*${MANAGED_SHARES_CONF}[[:space:]]*$" "$SMB_CONF"; then
        {
            echo ""
            echo "# SambaDeck managed shares"
            echo "include = ${MANAGED_SHARES_CONF}"
        } >> "$SMB_CONF"
    fi

    if ! testparm -s >/dev/null 2>&1; then
        cp -a "${SMB_CONF}.bak.${ts}" "$SMB_CONF"
        if [[ -n "$target_file" && "$target_file" != "$SMB_CONF" && -f "${target_file}.bak.${ts}" ]]; then
            cp -a "${target_file}.bak.${ts}" "$target_file"
        fi
        die "testparm -s failed after adopting '$share'; restored backup ${ts}"
    fi

    smbcontrol all reload-config
}

cmd_user_create() {
    local user="${1:-}"
    validate_name "$user" "username"
    if [[ "$user" == "root" ]]; then
        die "Refusing to create/modify root"
    fi

    if ! id -u "$user" >/dev/null 2>&1; then
        useradd -M -s /usr/sbin/nologin "$user"
    fi
}

cmd_user_passwd() {
    local user="${1:-}"
    validate_name "$user" "username"
    if [[ "$user" == "root" ]]; then
        die "Refusing to modify root Samba password"
    fi
    id -u "$user" >/dev/null 2>&1 || die "Linux user '$user' does not exist"

    local password
    IFS= read -r password || true
    [[ -n "$password" ]] || die "Password cannot be empty"

    printf '%s\n%s\n' "$password" "$password" | smbpasswd -a -s "$user" >/dev/null
    smbpasswd -e "$user" >/dev/null
}

cmd_user_toggle() {
    local user="${1:-}"
    local state="${2:-}"
    validate_name "$user" "username"
    if [[ "$user" == "root" ]]; then
        die "Refusing to toggle root"
    fi

    case "$state" in
        enable)
            smbpasswd -e "$user" >/dev/null
            ;;
        disable)
            smbpasswd -d "$user" >/dev/null
            ;;
        *)
            die "Invalid toggle state '$state': expected 'enable' or 'disable'"
            ;;
    esac
}

cmd_user_delete() {
    local user="${1:-}"
    local delete_linux="${2:-}"
    validate_name "$user" "username"
    if [[ "$user" == "root" ]]; then
        die "Refusing to delete root"
    fi

    local uid
    uid="$(id -u "$user" 2>/dev/null || true)"
    if [[ -n "$uid" && "$uid" -lt 1000 ]]; then
        die "Refusing to delete protected system user '$user' (UID $uid < 1000)"
    fi

    smbpasswd -x "$user" >/dev/null 2>&1 || true

    if [[ "$delete_linux" == "--with-linux" && -n "$uid" && "$uid" -ge 1000 ]]; then
        local shell
        shell="$(getent passwd "$user" | cut -d: -f7)"
        if [[ "$shell" == "/usr/sbin/nologin" || "$shell" == "/sbin/nologin" || "$shell" == "/bin/false" ]]; then
            userdel "$user"
        fi
    fi
}

cmd_group_sync() {
    local group="${1:-}"
    local members="${2:-}"
    validate_name "$group" "group name"

    if [[ -n "$members" ]]; then
        IFS=',' read -ra member_arr <<< "$members"
        for m in "${member_arr[@]}"; do
            validate_name "$m" "group member"
        done
    fi

    groupadd -f "$group"
    gpasswd -M "$members" "$group" >/dev/null
}

cmd_prep_dir() {
    local path="${1:-}"
    local group="${2:-}"
    local mode="${3:-safe}"
    validate_path "$path"
    if [[ -n "$group" ]]; then
        validate_name "$group" "group name"
    fi

    case "$mode" in
        safe)
            mkdir -p "$path"
            ;;
        acl)
            mkdir -p "$path"
            [[ -n "$group" ]] || die "Group name is required for ACL mode"
            command -v setfacl >/dev/null 2>&1 || die "setfacl is not installed (install acl package)"
            setfacl -m "g:${group}:rwx" "$path"
            setfacl -d -m "g:${group}:rwx" "$path"
            ;;
        *)
            die "Invalid prep-dir mode '$mode': expected 'safe' or 'acl'"
            ;;
    esac
}

cmd_apply_config() {
    local temp_file="${1:-}"
    [[ -n "$temp_file" ]] || die "Temp config file path is required"
    [[ -f "$temp_file" ]] || die "Temp config file '$temp_file' does not exist"

    # Validate the staged config snippet first
    local testparm_err
    if ! testparm_err="$(testparm -s "$temp_file" 2>&1 >/dev/null)"; then
        die "Staged config '$temp_file' failed testparm -s validation: $testparm_err"
    fi

    local ts
    ts="$(backup_samba_configs)"

    touch "$MANAGED_SHARES_CONF"
    cp "$temp_file" "$MANAGED_SHARES_CONF"
    chmod 0644 "$MANAGED_SHARES_CONF"

    # Ensure include line exists in smb.conf
    if [[ -f "$SMB_CONF" ]] && ! grep -Eq "^[[:space:]]*include[[:space:]]*=[[:space:]]*${MANAGED_SHARES_CONF}[[:space:]]*$" "$SMB_CONF"; then
        {
            echo ""
            echo "# SambaDeck managed shares"
            echo "include = ${MANAGED_SHARES_CONF}"
        } >> "$SMB_CONF"
    fi

    if ! testparm_err="$(testparm -s 2>&1 >/dev/null)"; then
        if [[ -f "${MANAGED_SHARES_CONF}.bak.${ts}" ]]; then
            cp -a "${MANAGED_SHARES_CONF}.bak.${ts}" "$MANAGED_SHARES_CONF"
        fi
        if [[ -f "${SMB_CONF}.bak.${ts}" ]]; then
            cp -a "${SMB_CONF}.bak.${ts}" "$SMB_CONF"
        fi
        die "Full Samba config validation failed ($testparm_err); restored backups from timestamp $ts"
    fi

    smbcontrol all reload-config
}

cmd_status_json() {
    smbstatus -j
}

cmd_kick_pid() {
    local pid="${1:-}"
    validate_pid "$pid"

    local comm
    comm="$(ps -p "$pid" -o comm= 2>/dev/null | tr -d '[:space:]' || true)"
    [[ "$comm" == "smbd" ]] || die "PID $pid is not an smbd process (found: '${comm:-none}')"

    kill -TERM "$pid"
}

main() {
    local subcmd="${1:-}"
    [[ -n "$subcmd" ]] || die "Usage: sambadeck-ctl <subcommand> [args...]"
    shift

    case "$subcmd" in
        discover-users)  cmd_discover_users "$@" ;;
        discover-shares) cmd_discover_shares "$@" ;;
        adopt-share)     cmd_adopt_share "$@" ;;
        user-create)     cmd_user_create "$@" ;;
        user-passwd)     cmd_user_passwd "$@" ;;
        user-toggle)     cmd_user_toggle "$@" ;;
        user-delete)     cmd_user_delete "$@" ;;
        group-sync)      cmd_group_sync "$@" ;;
        prep-dir)        cmd_prep_dir "$@" ;;
        apply-config)    cmd_apply_config "$@" ;;
        status-json)     cmd_status_json "$@" ;;
        kick-pid)        cmd_kick_pid "$@" ;;
        *)               die "Unknown subcommand: $subcmd" ;;
    esac
}

main "$@"
