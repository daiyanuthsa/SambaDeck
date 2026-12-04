package sysctl

import (
	"context"
	"testing"
)

func TestValidateName(t *testing.T) {
	valid := []string{"alice", "smb_sysadmin", "STB-28-BigData", "user123"}
	for _, v := range valid {
		if err := ValidateName(v); err != nil {
			t.Errorf("expected %q to be valid, got error: %v", v, err)
		}
	}

	invalid := []string{"", "alice;rm -rf /", "user name", "../etc", "alice\nroot", "a$b"}
	for _, v := range invalid {
		if err := ValidateName(v); err == nil {
			t.Errorf("expected %q to be rejected, but got nil", v)
		}
	}
}

func TestValidatePath(t *testing.T) {
	valid := []string{"/mnt/hdd/bigdata", "/mnt/ssd/docker-sys", "/srv/shares/media_01"}
	for _, p := range valid {
		if err := ValidatePath(p); err != nil {
			t.Errorf("expected path %q to be valid, got error: %v", p, err)
		}
	}

	invalid := []string{"", "relative/path", "/", "/etc/samba", "/usr/local", "/mnt/../etc/passwd", "/mnt/bad;cmd"}
	for _, p := range invalid {
		if err := ValidatePath(p); err == nil {
			t.Errorf("expected path %q to be rejected, but got nil", p)
		}
	}
}

func TestExecutorDryRun(t *testing.T) {
	exec := NewExecutor(true)
	ctx := context.Background()

	if err := exec.AdoptShare(ctx, "STB-28-BigData"); err != nil {
		t.Fatalf("AdoptShare failed: %v", err)
	}
	if err := exec.UserCreate(ctx, "budi"); err != nil {
		t.Fatalf("UserCreate failed: %v", err)
	}
	if err := exec.UserPasswd(ctx, "budi", "secret123"); err != nil {
		t.Fatalf("UserPasswd failed: %v", err)
	}
	if err := exec.GroupSync(ctx, "smb_keluarga", []string{"budi", "siti"}); err != nil {
		t.Fatalf("GroupSync failed: %v", err)
	}
	if err := exec.PrepDir(ctx, "/mnt/hdd/bigdata", "smb_keluarga", "acl"); err != nil {
		t.Fatalf("PrepDir failed: %v", err)
	}
	if err := exec.KickPID(ctx, 12345); err != nil {
		t.Fatalf("KickPID failed: %v", err)
	}

	if len(exec.RecordedCalls) != 6 {
		t.Fatalf("expected 6 recorded calls, got %d", len(exec.RecordedCalls))
	}
	if exec.RecordedCalls[2].Subcommand != "user-passwd" || !exec.RecordedCalls[2].HasStdin {
		t.Errorf("expected user-passwd to record HasStdin=true, got %+v", exec.RecordedCalls[2])
	}
}

func TestExecutorRejectsDisallowedSubcommand(t *testing.T) {
	exec := NewExecutor(true)
	_, err := exec.Run(context.Background(), "rm-rf")
	if err == nil {
		t.Fatal("expected disallowed subcommand to return an error")
	}
}
