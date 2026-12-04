package db

import (
	"context"
	"errors"
	"testing"
)

func TestOpenAndMigrateIdempotent(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	defer store.Close()

	// Running Migrate a second time should be a no-op
	if err := Migrate(store.DB()); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}

	var fk int
	if err := store.DB().QueryRow("PRAGMA foreign_keys;").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d (err=%v)", fk, err)
	}
}

func TestAdminUserCRUD(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.UpsertAdminUser(ctx, "admin", "hash1"); err != nil {
		t.Fatalf("UpsertAdminUser failed: %v", err)
	}
	if err := store.UpsertAdminUser(ctx, "admin", "hash2"); err != nil {
		t.Fatalf("UpsertAdminUser update failed: %v", err)
	}
	u, err := store.GetAdminUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("GetAdminUserByUsername failed: %v", err)
	}
	if u.PasswordHash != "hash2" {
		t.Errorf("expected updated hash 'hash2', got %q", u.PasswordHash)
	}
	cnt, err := store.CountAdminUsers(ctx)
	if err != nil || cnt != 1 {
		t.Errorf("expected CountAdminUsers=1, got %d (err=%v)", cnt, err)
	}
}

func TestUsersGroupsAndProtectedDelete(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	rootUser, err := store.UpsertUser(ctx, &SmbUser{
		Username:    "root",
		LinuxUID:    0,
		Origin:      "imported",
		IsProtected: true,
		IsActive:    true,
	})
	if err != nil {
		t.Fatalf("UpsertUser root failed: %v", err)
	}

	if err := store.DeleteUser(ctx, rootUser.ID); !errors.Is(err, ErrProtectedUser) {
		t.Fatalf("expected ErrProtectedUser when deleting root, got %v", err)
	}

	budi, err := store.UpsertUser(ctx, &SmbUser{
		Username:    "budi",
		LinuxUID:    1001,
		DisplayName: "Budi",
		Origin:      "managed",
		IsActive:    true,
	})
	if err != nil {
		t.Fatalf("UpsertUser budi failed: %v", err)
	}

	grp, err := store.UpsertGroup(ctx, &SmbGroup{
		Name:     "smb_keluarga",
		LinuxGID: 1005,
		Origin:   "managed",
	})
	if err != nil {
		t.Fatalf("UpsertGroup failed: %v", err)
	}

	if err := store.SetGroupMembers(ctx, grp.ID, []string{"budi"}); err != nil {
		t.Fatalf("SetGroupMembers failed: %v", err)
	}

	gotBudi, err := store.GetUserByID(ctx, budi.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if len(gotBudi.Groups) != 1 || gotBudi.Groups[0] != "smb_keluarga" {
		t.Errorf("expected budi in smb_keluarga, got %v", gotBudi.Groups)
	}

	if err := store.DeleteUser(ctx, budi.ID); err != nil {
		t.Fatalf("DeleteUser budi failed: %v", err)
	}
}

func TestSharesAdoptAndPermissions(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	sh, err := store.UpsertShare(ctx, &SmbShare{
		Name:            "STB-28-BigData",
		Path:            "/mnt/hdd/bigdata",
		ManagementMode:  "unmanaged",
		SourceFile:      "/etc/samba/smb.conf",
		RawExtraOptions: "force user = root",
		Browseable:      true,
		HideUnreadable:  true,
		Permissions: []SharePermission{
			{SubjectType: "group", SubjectName: "smb_sysadmin", AccessLevel: "admin"},
		},
	})
	if err != nil {
		t.Fatalf("UpsertShare failed: %v", err)
	}

	managed, err := store.ListManagedShares(ctx)
	if err != nil {
		t.Fatalf("ListManagedShares failed: %v", err)
	}
	if len(managed) != 0 {
		t.Fatalf("expected 0 managed shares before adopt, got %d", len(managed))
	}

	if err := store.AdoptShare(ctx, sh.ID); err != nil {
		t.Fatalf("AdoptShare failed: %v", err)
	}

	managed, err = store.ListManagedShares(ctx)
	if err != nil {
		t.Fatalf("ListManagedShares after adopt failed: %v", err)
	}
	if len(managed) != 1 || len(managed[0].Permissions) != 1 {
		t.Fatalf("expected 1 managed share with 1 permission, got %+v", managed)
	}
}

func TestAuditLogsBatchAndPagination(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	batch := []AuditLog{
		{Source: "samba_vfs", Username: "budi", ClientIP: "100.64.0.2", ShareName: "STB-28-BigData", Action: "mkdir", TargetPath: "docs", Status: "ok"},
		{Source: "samba_vfs", Username: "budi", ClientIP: "100.64.0.2", ShareName: "STB-28-BigData", Action: "write", TargetPath: "docs/a.txt", Status: "ok"},
		{Source: "admin_panel", Username: "admin", Action: "adopt_share", TargetPath: "STB-28-BigData", Status: "ok"},
	}
	if err := store.InsertAuditLogsBatch(ctx, batch); err != nil {
		t.Fatalf("InsertAuditLogsBatch failed: %v", err)
	}

	logs, total, err := store.ListAuditLogs(ctx, AuditLogFilter{Username: "budi", Page: 1, Limit: 1})
	if err != nil {
		t.Fatalf("ListAuditLogs failed: %v", err)
	}
	if total != 2 || len(logs) != 1 {
		t.Fatalf("expected total=2 len=1, got total=%d len=%d", total, len(logs))
	}
}
