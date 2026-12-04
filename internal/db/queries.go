package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrNotFound      = errors.New("record not found")
	ErrProtectedUser = errors.New("cannot delete protected system user")
)

// Store provides structured repository access over SQLite.
type Store struct {
	db *sql.DB
}

// Open opens the SQLite database, applies pragmas, and runs embedded migrations.
func Open(dbPath string) (*Store, error) {
	sqlDB, err := OpenDB(dbPath)
	if err != nil {
		return nil, err
	}
	if err := Migrate(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return &Store{db: sqlDB}, nil
}

// NewStore wraps an existing *sql.DB.
func NewStore(sqlDB *sql.DB) *Store {
	return &Store{db: sqlDB}
}

// DB returns the underlying *sql.DB handle.
func (s *Store) DB() *sql.DB {
	return s.db
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	return s.db.Close()
}

// --- Models ---

type AdminUser struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

type SmbUser struct {
	ID          int64     `json:"id"`
	Username    string    `json:"username"`
	LinuxUID    int       `json:"linux_uid"`
	DisplayName string    `json:"display_name"`
	Origin      string    `json:"origin"`
	IsProtected bool      `json:"is_protected"`
	IsActive    bool      `json:"is_active"`
	Groups      []string  `json:"groups"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type SmbGroup struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	LinuxGID    int       `json:"linux_gid"`
	Description string    `json:"description"`
	Origin      string    `json:"origin"`
	Members     []string  `json:"members"`
	CreatedAt   time.Time `json:"created_at"`
}

type SmbShare struct {
	ID               int64             `json:"id"`
	Name             string            `json:"name"`
	Path             string            `json:"path"`
	Comment          string            `json:"comment"`
	ManagementMode   string            `json:"management_mode"`
	SourceFile       string            `json:"source_file"`
	RawExtraOptions  string            `json:"raw_extra_options"`
	Browseable       bool              `json:"browseable"`
	GuestOK          bool              `json:"guest_ok"`
	HideUnreadable   bool              `json:"hide_unreadable"`
	EnableRecycle    bool              `json:"enable_recycle"`
	EnableAudit      bool              `json:"enable_audit"`
	EnableMacOSFruit bool              `json:"enable_macos_fruit"`
	HostsAllow       string            `json:"hosts_allow"`
	VetoFiles        string            `json:"veto_files"`
	Permissions      []SharePermission `json:"permissions"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

type SharePermission struct {
	ID          int64  `json:"id"`
	ShareID     int64  `json:"share_id"`
	SubjectType string `json:"subject_type"`
	SubjectName string `json:"subject_name"`
	AccessLevel string `json:"access_level"`
}

type AuditLog struct {
	ID         int64     `json:"id"`
	Source     string    `json:"source"`
	Username   string    `json:"username"`
	ClientIP   string    `json:"client_ip"`
	ShareName  string    `json:"share_name"`
	Action     string    `json:"action"`
	TargetPath string    `json:"target_path"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
}

type AuditLogFilter struct {
	Source    string
	Username  string
	ShareName string
	Action    string
	Page      int
	Limit     int
}

// --- Admin Auth ---

func (s *Store) UpsertAdminUser(ctx context.Context, username, passwordHash string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO admin_users (username, password_hash)
		VALUES (?, ?)
		ON CONFLICT(username) DO UPDATE SET password_hash = excluded.password_hash
	`, username, passwordHash)
	return err
}

func (s *Store) GetAdminUserByUsername(ctx context.Context, username string) (*AdminUser, error) {
	var u AdminUser
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, password_hash, created_at
		FROM admin_users
		WHERE username = ?
	`, username).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) CountAdminUsers(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM admin_users`).Scan(&count)
	return count, err
}

// --- Samba Users ---

func (s *Store) UpsertUser(ctx context.Context, u *SmbUser) (*SmbUser, error) {
	if u.Origin == "" {
		u.Origin = "managed"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO smb_users (username, linux_uid, display_name, origin, is_protected, is_active)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(username) DO UPDATE SET
			linux_uid = excluded.linux_uid,
			display_name = CASE WHEN excluded.display_name != '' THEN excluded.display_name ELSE smb_users.display_name END,
			is_protected = CASE WHEN excluded.is_protected = 1 THEN 1 ELSE smb_users.is_protected END,
			is_active = excluded.is_active,
			updated_at = CURRENT_TIMESTAMP
	`, u.Username, u.LinuxUID, u.DisplayName, u.Origin, u.IsProtected, u.IsActive)
	if err != nil {
		return nil, err
	}
	return s.GetUserByUsername(ctx, u.Username)
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (*SmbUser, error) {
	var u SmbUser
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, linux_uid, display_name, origin, is_protected, is_active, created_at, updated_at
		FROM smb_users WHERE id = ?
	`, id).Scan(&u.ID, &u.Username, &u.LinuxUID, &u.DisplayName, &u.Origin, &u.IsProtected, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	groups, err := s.getUserGroups(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	u.Groups = groups
	return &u, nil
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*SmbUser, error) {
	var u SmbUser
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, linux_uid, display_name, origin, is_protected, is_active, created_at, updated_at
		FROM smb_users WHERE username = ?
	`, username).Scan(&u.ID, &u.Username, &u.LinuxUID, &u.DisplayName, &u.Origin, &u.IsProtected, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	groups, err := s.getUserGroups(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	u.Groups = groups
	return &u, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]SmbUser, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, username, linux_uid, display_name, origin, is_protected, is_active, created_at, updated_at
		FROM smb_users
		ORDER BY is_protected DESC, username ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []SmbUser
	for rows.Next() {
		var u SmbUser
		if err := rows.Scan(&u.ID, &u.Username, &u.LinuxUID, &u.DisplayName, &u.Origin, &u.IsProtected, &u.IsActive, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.Groups = []string{}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range users {
		groups, err := s.getUserGroups(ctx, users[i].ID)
		if err != nil {
			return nil, err
		}
		users[i].Groups = groups
	}
	return users, nil
}

func (s *Store) getUserGroups(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.name
		FROM smb_groups g
		JOIN smb_user_groups ug ON ug.group_id = g.id
		WHERE ug.user_id = ?
		ORDER BY g.name ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	groups := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		groups = append(groups, name)
	}
	return groups, rows.Err()
}

func (s *Store) SetUserActive(ctx context.Context, id int64, active bool) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE smb_users SET is_active = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?
	`, active, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	var isProtected bool
	err := s.db.QueryRowContext(ctx, `SELECT is_protected FROM smb_users WHERE id = ?`, id).Scan(&isProtected)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if isProtected {
		return ErrProtectedUser
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM smb_users WHERE id = ?`, id)
	return err
}

// --- Samba Groups ---

func (s *Store) UpsertGroup(ctx context.Context, g *SmbGroup) (*SmbGroup, error) {
	if g.Origin == "" {
		g.Origin = "managed"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO smb_groups (name, linux_gid, description, origin)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			linux_gid = excluded.linux_gid,
			description = CASE WHEN excluded.description != '' THEN excluded.description ELSE smb_groups.description END
	`, g.Name, g.LinuxGID, g.Description, g.Origin)
	if err != nil {
		return nil, err
	}
	return s.GetGroupByName(ctx, g.Name)
}

func (s *Store) GetGroupByID(ctx context.Context, id int64) (*SmbGroup, error) {
	var g SmbGroup
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, linux_gid, description, origin, created_at
		FROM smb_groups WHERE id = ?
	`, id).Scan(&g.ID, &g.Name, &g.LinuxGID, &g.Description, &g.Origin, &g.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	members, err := s.getGroupMembers(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	g.Members = members
	return &g, nil
}

func (s *Store) GetGroupByName(ctx context.Context, name string) (*SmbGroup, error) {
	var g SmbGroup
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, linux_gid, description, origin, created_at
		FROM smb_groups WHERE name = ?
	`, name).Scan(&g.ID, &g.Name, &g.LinuxGID, &g.Description, &g.Origin, &g.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	members, err := s.getGroupMembers(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	g.Members = members
	return &g, nil
}

func (s *Store) ListGroups(ctx context.Context) ([]SmbGroup, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, linux_gid, description, origin, created_at
		FROM smb_groups
		ORDER BY name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var groups []SmbGroup
	for rows.Next() {
		var g SmbGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.LinuxGID, &g.Description, &g.Origin, &g.CreatedAt); err != nil {
			return nil, err
		}
		g.Members = []string{}
		groups = append(groups, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range groups {
		members, err := s.getGroupMembers(ctx, groups[i].ID)
		if err != nil {
			return nil, err
		}
		groups[i].Members = members
	}
	return groups, nil
}

func (s *Store) getGroupMembers(ctx context.Context, groupID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.username
		FROM smb_users u
		JOIN smb_user_groups ug ON ug.user_id = u.id
		WHERE ug.group_id = ?
		ORDER BY u.username ASC
	`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	members := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		members = append(members, name)
	}
	return members, rows.Err()
}

func (s *Store) SetGroupMembers(ctx context.Context, groupID int64, usernames []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM smb_user_groups WHERE group_id = ?`, groupID); err != nil {
		return err
	}

	for _, uname := range usernames {
		var userID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM smb_users WHERE username = ?`, uname).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("user %q not found", uname)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO smb_user_groups (user_id, group_id) VALUES (?, ?)`, userID, groupID); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) DeleteGroup(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM smb_groups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Samba Shares & Permissions ---

func (s *Store) UpsertShare(ctx context.Context, sh *SmbShare) (*SmbShare, error) {
	if sh.ManagementMode == "" {
		sh.ManagementMode = "managed"
	}
	if sh.SourceFile == "" {
		sh.SourceFile = "/etc/samba/managed_shares.conf"
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO smb_shares (
			name, path, comment, management_mode, source_file, raw_extra_options,
			browseable, guest_ok, hide_unreadable, enable_recycle, enable_audit,
			enable_macos_fruit, hosts_allow, veto_files
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			path = excluded.path,
			comment = excluded.comment,
			management_mode = excluded.management_mode,
			source_file = excluded.source_file,
			raw_extra_options = excluded.raw_extra_options,
			browseable = excluded.browseable,
			guest_ok = excluded.guest_ok,
			hide_unreadable = excluded.hide_unreadable,
			enable_recycle = excluded.enable_recycle,
			enable_audit = excluded.enable_audit,
			enable_macos_fruit = excluded.enable_macos_fruit,
			hosts_allow = excluded.hosts_allow,
			veto_files = excluded.veto_files,
			updated_at = CURRENT_TIMESTAMP
	`, sh.Name, sh.Path, sh.Comment, sh.ManagementMode, sh.SourceFile, sh.RawExtraOptions,
		sh.Browseable, sh.GuestOK, sh.HideUnreadable, sh.EnableRecycle, sh.EnableAudit,
		sh.EnableMacOSFruit, sh.HostsAllow, sh.VetoFiles)
	if err != nil {
		return nil, err
	}

	saved, err := s.GetShareByName(ctx, sh.Name)
	if err != nil {
		return nil, err
	}

	if sh.Permissions != nil {
		if err := s.ReplaceSharePermissions(ctx, saved.ID, sh.Permissions); err != nil {
			return nil, err
		}
		saved, err = s.GetShareByID(ctx, saved.ID)
		if err != nil {
			return nil, err
		}
	}
	return saved, nil
}

func (s *Store) GetShareByID(ctx context.Context, id int64) (*SmbShare, error) {
	return s.getShareByQuery(ctx, `WHERE id = ?`, id)
}

func (s *Store) GetShareByName(ctx context.Context, name string) (*SmbShare, error) {
	return s.getShareByQuery(ctx, `WHERE name = ?`, name)
}

func (s *Store) getShareByQuery(ctx context.Context, whereClause string, arg any) (*SmbShare, error) {
	var sh SmbShare
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, path, comment, management_mode, source_file, raw_extra_options,
			browseable, guest_ok, hide_unreadable, enable_recycle, enable_audit,
			enable_macos_fruit, hosts_allow, veto_files, created_at, updated_at
		FROM smb_shares `+whereClause, arg).Scan(
		&sh.ID, &sh.Name, &sh.Path, &sh.Comment, &sh.ManagementMode, &sh.SourceFile, &sh.RawExtraOptions,
		&sh.Browseable, &sh.GuestOK, &sh.HideUnreadable, &sh.EnableRecycle, &sh.EnableAudit,
		&sh.EnableMacOSFruit, &sh.HostsAllow, &sh.VetoFiles, &sh.CreatedAt, &sh.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	perms, err := s.getSharePermissions(ctx, sh.ID)
	if err != nil {
		return nil, err
	}
	sh.Permissions = perms
	return &sh, nil
}

func (s *Store) ListShares(ctx context.Context) ([]SmbShare, error) {
	return s.listSharesWhere(ctx, "")
}

func (s *Store) ListManagedShares(ctx context.Context) ([]SmbShare, error) {
	return s.listSharesWhere(ctx, "WHERE management_mode = 'managed'")
}

func (s *Store) listSharesWhere(ctx context.Context, whereClause string) ([]SmbShare, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, path, comment, management_mode, source_file, raw_extra_options,
			browseable, guest_ok, hide_unreadable, enable_recycle, enable_audit,
			enable_macos_fruit, hosts_allow, veto_files, created_at, updated_at
		FROM smb_shares `+whereClause+`
		ORDER BY management_mode ASC, name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var shares []SmbShare
	for rows.Next() {
		var sh SmbShare
		if err := rows.Scan(
			&sh.ID, &sh.Name, &sh.Path, &sh.Comment, &sh.ManagementMode, &sh.SourceFile, &sh.RawExtraOptions,
			&sh.Browseable, &sh.GuestOK, &sh.HideUnreadable, &sh.EnableRecycle, &sh.EnableAudit,
			&sh.EnableMacOSFruit, &sh.HostsAllow, &sh.VetoFiles, &sh.CreatedAt, &sh.UpdatedAt,
		); err != nil {
			return nil, err
		}
		sh.Permissions = []SharePermission{}
		shares = append(shares, sh)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range shares {
		perms, err := s.getSharePermissions(ctx, shares[i].ID)
		if err != nil {
			return nil, err
		}
		shares[i].Permissions = perms
	}
	return shares, nil
}

func (s *Store) getSharePermissions(ctx context.Context, shareID int64) ([]SharePermission, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, share_id, subject_type, subject_name, access_level
		FROM smb_share_permissions
		WHERE share_id = ?
		ORDER BY subject_type ASC, subject_name ASC
	`, shareID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	perms := []SharePermission{}
	for rows.Next() {
		var p SharePermission
		if err := rows.Scan(&p.ID, &p.ShareID, &p.SubjectType, &p.SubjectName, &p.AccessLevel); err != nil {
			return nil, err
		}
		perms = append(perms, p)
	}
	return perms, rows.Err()
}

func (s *Store) ReplaceSharePermissions(ctx context.Context, shareID int64, perms []SharePermission) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM smb_share_permissions WHERE share_id = ?`, shareID); err != nil {
		return err
	}

	for _, p := range perms {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO smb_share_permissions (share_id, subject_type, subject_name, access_level)
			VALUES (?, ?, ?, ?)
		`, shareID, p.SubjectType, p.SubjectName, p.AccessLevel); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) AdoptShare(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE smb_shares
		SET management_mode = 'managed',
			source_file = '/etc/samba/managed_shares.conf',
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteShare(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM smb_shares WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Audit Logs ---

func (s *Store) InsertAuditLog(ctx context.Context, entry *AuditLog) error {
	if entry.Status == "" {
		entry.Status = "ok"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_logs (source, username, client_ip, share_name, action, target_path, status)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, entry.Source, entry.Username, entry.ClientIP, entry.ShareName, entry.Action, entry.TargetPath, entry.Status)
	return err
}

func (s *Store) InsertAuditLogsBatch(ctx context.Context, entries []AuditLog) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO audit_logs (source, username, client_ip, share_name, action, target_path, status)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, entry := range entries {
		status := entry.Status
		if status == "" {
			status = "ok"
		}
		if _, err := stmt.ExecContext(ctx, entry.Source, entry.Username, entry.ClientIP, entry.ShareName, entry.Action, entry.TargetPath, status); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) ListAuditLogs(ctx context.Context, f AuditLogFilter) ([]AuditLog, int, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}

	var conditions []string
	var args []any

	if f.Source != "" {
		conditions = append(conditions, "source = ?")
		args = append(args, f.Source)
	}
	if f.Username != "" {
		conditions = append(conditions, "username = ?")
		args = append(args, f.Username)
	}
	if f.ShareName != "" {
		conditions = append(conditions, "share_name = ?")
		args = append(args, f.ShareName)
	}
	if f.Action != "" {
		conditions = append(conditions, "action = ?")
		args = append(args, f.Action)
	}

	where := ""
	if len(conditions) > 0 {
		where = "WHERE " + strings.Join(conditions, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM audit_logs "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (f.Page - 1) * f.Limit
	queryArgs := append(append([]any{}, args...), f.Limit, offset)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, source, username, client_ip, share_name, action, target_path, status, created_at
		FROM audit_logs `+where+`
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?
	`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	logs := []AuditLog{}
	for rows.Next() {
		var l AuditLog
		if err := rows.Scan(&l.ID, &l.Source, &l.Username, &l.ClientIP, &l.ShareName, &l.Action, &l.TargetPath, &l.Status, &l.CreatedAt); err != nil {
			return nil, 0, err
		}
		logs = append(logs, l)
	}
	return logs, total, rows.Err()
}
