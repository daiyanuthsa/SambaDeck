package audit

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/local/sambadeck/internal/db"
)

const DefaultAuditAddr = "127.0.0.1:5514"

// Collector listens for local UDP syslog messages from rsyslog (Samba full_audit)
// and writes parsed entries to SQLite in batches to minimize eMMC/SD Card I/O.
type Collector struct {
	addr          string
	store         *db.Store
	batchSize     int
	flushInterval time.Duration
}

// NewCollector creates a Collector with sensible defaults for STB storage.
func NewCollector(addr string, store *db.Store) *Collector {
	if addr == "" {
		addr = DefaultAuditAddr
	}
	return &Collector{
		addr:          addr,
		store:         store,
		batchSize:     25,
		flushInterval: 2 * time.Second,
	}
}

// ParseAuditLine parses a Samba full_audit syslog line into a db.AuditLog.
// Expected payload format: username|client_ip|share_name|action|status|target_path
func ParseAuditLine(line string) (db.AuditLog, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return db.AuditLog{}, false
	}

	payload := line
	if idx := strings.Index(payload, "smbd_audit:"); idx >= 0 {
		payload = strings.TrimSpace(payload[idx+len("smbd_audit:"):])
	} else if firstPipe := strings.Index(payload, "|"); firstPipe >= 0 {
		if colonIdx := strings.LastIndex(payload[:firstPipe], ": "); colonIdx >= 0 {
			payload = strings.TrimSpace(payload[colonIdx+2:])
		}
	}

	parts := strings.SplitN(payload, "|", 6)
	if len(parts) < 5 {
		return db.AuditLog{}, false
	}

	username := strings.TrimSpace(parts[0])
	action := strings.TrimSpace(parts[3])
	if username == "" || action == "" {
		return db.AuditLog{}, false
	}

	targetPath := ""
	if len(parts) == 6 {
		targetPath = strings.TrimSpace(parts[5])
	}

	status := strings.TrimSpace(parts[4])
	if status == "" {
		status = "ok"
	}

	return db.AuditLog{
		Source:     "samba_vfs",
		Username:   username,
		ClientIP:   strings.TrimSpace(parts[1]),
		ShareName:  strings.TrimSpace(parts[2]),
		Action:     action,
		Status:     status,
		TargetPath: targetPath,
	}, true
}

// Start binds the UDP listener and runs until ctx is canceled.
func (c *Collector) Start(ctx context.Context) error {
	pc, err := net.ListenPacket("udp", c.addr)
	if err != nil {
		return fmt.Errorf("listen udp %s: %w", c.addr, err)
	}

	ch := make(chan db.AuditLog, 512)
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		c.flushLoop(ctx, ch)
	}()

	go func() {
		<-ctx.Done()
		_ = pc.Close()
	}()

	buf := make([]byte, 4096)
	for {
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			continue
		}
		for _, line := range strings.Split(string(buf[:n]), "\n") {
			if entry, ok := ParseAuditLine(line); ok {
				select {
				case ch <- entry:
				default:
					// Drop if buffer is saturated to avoid blocking UDP reads
				}
			}
		}
	}

	close(ch)
	wg.Wait()
	return nil
}

func (c *Collector) flushLoop(ctx context.Context, ch <-chan db.AuditLog) {
	ticker := time.NewTicker(c.flushInterval)
	defer ticker.Stop()

	batch := make([]db.AuditLog, 0, c.batchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = c.store.InsertAuditLogsBatch(writeCtx, batch)
		cancel()
		batch = batch[:0]
	}

	for {
		select {
		case entry, ok := <-ch:
			if !ok {
				flush()
				return
			}
			batch = append(batch, entry)
			if len(batch) >= c.batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-ctx.Done():
			// Drain remaining items before returning
			for entry := range ch {
				batch = append(batch, entry)
				if len(batch) >= c.batchSize {
					flush()
				}
			}
			flush()
			return
		}
	}
}
