package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/local/sambadeck/internal/api"
	"github.com/local/sambadeck/internal/audit"
	"github.com/local/sambadeck/internal/config"
	"github.com/local/sambadeck/internal/db"
	"github.com/local/sambadeck/internal/sysctl"
)

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func usage() {
	fmt.Fprintf(os.Stderr, `SambaDeck — Non-Destructive Samba Management CLI

Usage:
  sambadeck <command> [flags]

Commands:
  serve         Start the SambaDeck Web UI & REST API server
  import        Discover and import existing Samba users and shares into SQLite
  doctor        Check system dependencies, sudoers, and Samba include configuration
  admin-reset   Create or reset an admin panel user password

Run 'sambadeck <command> -h' for command-specific flags.
`)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	subcmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch subcmd {
	case "serve":
		err = runServe(args)
	case "import":
		err = runImport(args)
	case "doctor":
		err = runDoctor(args)
	case "admin-reset":
		err = runAdminReset(args)
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", subcmd)
		usage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", envOrDefault("SAMBADECK_ADDR", "0.0.0.0:8095"), "HTTP listen address")
	auditAddr := fs.String("audit-addr", envOrDefault("SAMBADECK_AUDIT_ADDR", audit.DefaultAuditAddr), "UDP syslog audit listen address")
	dbPath := fs.String("db", envOrDefault("SAMBADECK_DB", db.DefaultDBPath), "SQLite database path")
	dryRun := fs.Bool("dry-run", false, "Run OS wrapper calls in dry-run mode")
	if err := fs.Parse(args); err != nil {
		return err
	}

	store, err := db.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer store.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	adminCount, err := store.CountAdminUsers(ctx)
	if err == nil && adminCount == 0 {
		fmt.Fprintln(os.Stderr, "WARNING: No admin users configured. Run 'sambadeck admin-reset' to create one.")
	}

	collector := audit.NewCollector(*auditAddr, store)
	go func() {
		if err := collector.Start(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "WARNING: audit syslog listener stopped: %v\n", err)
		}
	}()

	executor := sysctl.NewExecutor(*dryRun)
	handler, err := api.NewRouter(store, executor)
	if err != nil {
		return fmt.Errorf("init router: %w", err)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		fmt.Printf("SambaDeck listening on http://%s (db=%s, dry-run=%v)\n", *addr, *dbPath, *dryRun)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

func runImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	dbPath := fs.String("db", envOrDefault("SAMBADECK_DB", db.DefaultDBPath), "SQLite database path")
	dryRun := fs.Bool("dry-run", false, "Run OS wrapper calls in dry-run mode")
	if err := fs.Parse(args); err != nil {
		return err
	}

	store, err := db.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer store.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	executor := sysctl.NewExecutor(*dryRun)

	userCount, err := config.DiscoverAndImportUsers(ctx, executor, store)
	if err != nil {
		return fmt.Errorf("import users: %w", err)
	}
	shareCount, err := config.DiscoverAndImportShares(ctx, executor, store)
	if err != nil {
		return fmt.Errorf("import shares: %w", err)
	}

	fmt.Printf("Discovery complete: imported/synced %d user(s) and %d unmanaged share(s).\n", userCount, shareCount)
	return nil
}

func runDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	fmt.Println("SambaDeck System Doctor")
	fmt.Println("-----------------------")

	hasFailure := false
	checkBin := func(name string) {
		p, err := exec.LookPath(name)
		if err != nil {
			fmt.Printf("[FAIL] binary %-14s not found in PATH\n", name)
			hasFailure = true
			return
		}
		fmt.Printf("[OK]   binary %-14s -> %s\n", name, p)
	}

	for _, bin := range []string{"smbd", "pdbedit", "testparm", "smbstatus", "smbcontrol"} {
		checkBin(bin)
	}

	if info, err := os.Stat(sysctl.DefaultCtlPath); err != nil {
		fmt.Printf("[FAIL] wrapper %-13s not found (%v)\n", sysctl.DefaultCtlPath, err)
		hasFailure = true
	} else if info.Mode().Perm()&0o111 == 0 {
		fmt.Printf("[WARN] wrapper %-13s is not executable\n", sysctl.DefaultCtlPath)
	} else {
		fmt.Printf("[OK]   wrapper %-13s is installed and executable\n", sysctl.DefaultCtlPath)
	}

	if _, err := os.Stat("/etc/sudoers.d/sambadeck"); err != nil {
		fmt.Printf("[WARN] sudoers file /etc/sudoers.d/sambadeck not found (%v)\n", err)
	} else {
		fmt.Println("[OK]   sudoers file /etc/sudoers.d/sambadeck present")
	}

	smbConfBytes, err := os.ReadFile("/etc/samba/smb.conf")
	if err != nil {
		fmt.Printf("[FAIL] cannot read /etc/samba/smb.conf: %v\n", err)
		hasFailure = true
	} else if strings.Contains(string(smbConfBytes), "/etc/samba/managed_shares.conf") {
		fmt.Println("[OK]   /etc/samba/smb.conf includes /etc/samba/managed_shares.conf")
	} else {
		fmt.Println("[WARN] /etc/samba/smb.conf does not yet include /etc/samba/managed_shares.conf (will be added on first adopt/apply)")
	}

	if hasFailure {
		return fmt.Errorf("one or more required system components are missing")
	}
	fmt.Println("All required checks passed.")
	return nil
}

func runAdminReset(args []string) error {
	fs := flag.NewFlagSet("admin-reset", flag.ExitOnError)
	dbPath := fs.String("db", envOrDefault("SAMBADECK_DB", db.DefaultDBPath), "SQLite database path")
	username := fs.String("username", "admin", "Admin username to create or reset")
	password := fs.String("password", "", "New admin password (reads from stdin if omitted)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if err := sysctl.ValidateName(*username); err != nil {
		return fmt.Errorf("invalid username: %w", err)
	}

	pw := *password
	if pw == "" {
		fmt.Printf("Enter new password for admin user %q: ", *username)
		reader := bufio.NewReader(os.Stdin)
		line, err := reader.ReadString('\n')
		if err != nil && len(line) == 0 {
			return fmt.Errorf("read password: %w", err)
		}
		pw = strings.TrimRight(line, "\r\n")
	}
	if len(pw) < 6 {
		return fmt.Errorf("password must be at least 6 characters")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	store, err := db.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer store.Close()

	if err := store.UpsertAdminUser(context.Background(), *username, string(hash)); err != nil {
		return fmt.Errorf("save admin user: %w", err)
	}

	fmt.Printf("Admin user %q password has been set.\n", *username)
	return nil
}
