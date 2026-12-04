package audit

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/local/sambadeck/internal/db"
)

func TestParseAuditLine(t *testing.T) {
	cases := []struct {
		name     string
		line     string
		wantOK   bool
		wantUser string
		wantAct  string
		wantPath string
	}{
		{
			name:     "syslog with smbd_audit prefix",
			line:     "<173>Dec  4 21:41:32 aml-s9xx-box smbd_audit: budi|100.64.0.2|STB-28-BigData|mkdir|ok|docs/project",
			wantOK:   true,
			wantUser: "budi",
			wantAct:  "mkdir",
			wantPath: "docs/project",
		},
		{
			name:     "raw pipe format",
			line:     "alice|192.168.1.50|SSD-Lokal-Storage|rename|ok|old.txt|new.txt",
			wantOK:   true,
			wantUser: "alice",
			wantAct:  "rename",
			wantPath: "old.txt|new.txt",
		},
		{
			name:   "invalid line",
			line:   "not|enough|fields",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseAuditLine(tc.line)
			if ok != tc.wantOK {
				t.Fatalf("expected ok=%v, got %v", tc.wantOK, ok)
			}
			if !ok {
				return
			}
			if got.Username != tc.wantUser || got.Action != tc.wantAct || got.TargetPath != tc.wantPath {
				t.Fatalf("unexpected parsed audit log: %+v", got)
			}
		})
	}
}

func TestCollectorUDPBatchInsert(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer store.Close()

	// Bind on ephemeral port 127.0.0.1:0 by finding an available address first
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket failed: %v", err)
	}
	addr := pc.LocalAddr().String()
	_ = pc.Close()

	collector := &Collector{
		addr:          addr,
		store:         store,
		batchSize:     2,
		flushInterval: 50 * time.Millisecond,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- collector.Start(ctx)
	}()

	// Wait briefly for UDP listener to bind
	time.Sleep(50 * time.Millisecond)

	conn, err := net.Dial("udp", addr)
	if err != nil {
		t.Fatalf("net.Dial udp failed: %v", err)
	}
	_, _ = conn.Write([]byte("<173>Dec  4 21:41:32 stb smbd_audit: budi|100.64.0.2|STB-28-BigData|write|ok|file1.txt\n"))
	_, _ = conn.Write([]byte("<173>Dec  4 21:41:33 stb smbd_audit: budi|100.64.0.2|STB-28-BigData|unlink|ok|file2.txt\n"))
	_ = conn.Close()

	// Allow flushLoop to commit batch
	time.Sleep(150 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("collector.Start returned error: %v", err)
	}

	logs, total, err := store.ListAuditLogs(context.Background(), db.AuditLogFilter{Source: "samba_vfs"})
	if err != nil {
		t.Fatalf("ListAuditLogs failed: %v", err)
	}
	if total != 2 || len(logs) != 2 {
		t.Fatalf("expected 2 audit logs, got total=%d len=%d", total, len(logs))
	}
}
