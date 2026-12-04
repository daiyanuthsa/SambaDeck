package sysctl

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

const DefaultCtlPath = "/usr/local/bin/sambadeck-ctl"

var (
	nameRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	pathRegex = regexp.MustCompile(`^/[a-zA-Z0-9_./-]+$`)

	allowedSubcommands = map[string]bool{
		"discover-users":  true,
		"discover-shares": true,
		"adopt-share":     true,
		"user-create":     true,
		"user-passwd":     true,
		"user-toggle":     true,
		"user-delete":     true,
		"group-sync":      true,
		"prep-dir":        true,
		"apply-config":    true,
		"status-json":     true,
		"kick-pid":        true,
	}

	protectedPathPrefixes = []string{
		"/bin", "/boot", "/dev", "/etc", "/lib", "/lib64",
		"/proc", "/root", "/run", "/sbin", "/sys", "/usr",
	}
)

// RecordedCall captures a command that would have been executed in DryRun mode.
type RecordedCall struct {
	Subcommand string
	Args       []string
	HasStdin   bool
}

// Executor runs privileged OS/Samba operations via `sudo /usr/local/bin/sambadeck-ctl`
// using exec.CommandContext without invoking a shell.
type Executor struct {
	CtlPath       string
	DryRun        bool
	RecordedCalls []RecordedCall
}

// NewExecutor creates an Executor with the default control wrapper path.
func NewExecutor(dryRun bool) *Executor {
	return &Executor{
		CtlPath: DefaultCtlPath,
		DryRun:  dryRun,
	}
}

func (e *Executor) ctlPath() string {
	if e.CtlPath == "" {
		return DefaultCtlPath
	}
	return e.CtlPath
}

// ValidateName ensures user, group, and share names match ^[a-zA-Z0-9_-]+$.
func ValidateName(val string) error {
	if val == "" {
		return errors.New("identifier cannot be empty")
	}
	if !nameRegex.MatchString(val) {
		return fmt.Errorf("invalid identifier %q: must match ^[a-zA-Z0-9_-]+$", val)
	}
	return nil
}

// ValidatePath ensures a directory path is absolute, traversal-free, and not a protected OS path.
func ValidatePath(p string) error {
	if p == "" {
		return errors.New("path cannot be empty")
	}
	if !pathRegex.MatchString(p) {
		return fmt.Errorf("invalid path %q", p)
	}
	if strings.Contains(p, "..") {
		return fmt.Errorf("path traversal is not allowed in %q", p)
	}
	if p == "/" {
		return errors.New("refusing to operate on root path /")
	}
	for _, prefix := range protectedPathPrefixes {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return fmt.Errorf("refusing to operate on protected system path %q", p)
		}
	}
	return nil
}

// ValidatePID ensures the target PID is a valid user-space process ID (> 1).
func ValidatePID(pid int) error {
	if pid <= 1 {
		return fmt.Errorf("invalid PID %d: must be > 1", pid)
	}
	return nil
}

func sanitizeArg(arg string) error {
	if strings.ContainsAny(arg, "\x00\r\n") {
		return fmt.Errorf("argument contains forbidden control characters")
	}
	return nil
}

// Run executes a sambadeck-ctl subcommand without stdin.
func (e *Executor) Run(ctx context.Context, subcmd string, args ...string) (string, error) {
	return e.RunWithStdin(ctx, "", subcmd, args...)
}

// RunWithStdin executes a sambadeck-ctl subcommand with optional stdin input.
func (e *Executor) RunWithStdin(ctx context.Context, stdin string, subcmd string, args ...string) (string, error) {
	if !allowedSubcommands[subcmd] {
		return "", fmt.Errorf("unknown or disallowed subcommand %q", subcmd)
	}
	for _, arg := range args {
		if err := sanitizeArg(arg); err != nil {
			return "", err
		}
	}

	if e.DryRun {
		argsCopy := make([]string, len(args))
		copy(argsCopy, args)
		e.RecordedCalls = append(e.RecordedCalls, RecordedCall{
			Subcommand: subcmd,
			Args:       argsCopy,
			HasStdin:   stdin != "",
		})
		return "", nil
	}

	cmdArgs := make([]string, 0, 2+len(args))
	cmdArgs = append(cmdArgs, e.ctlPath(), subcmd)
	cmdArgs = append(cmdArgs, args...)

	cmd := exec.CommandContext(ctx, "sudo", cmdArgs...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return stdout.String(), fmt.Errorf("sambadeck-ctl %s failed: %w: %s", subcmd, err, errMsg)
		}
		return stdout.String(), fmt.Errorf("sambadeck-ctl %s failed: %w", subcmd, err)
	}

	return stdout.String(), nil
}

// DiscoverUsers runs `discover-users` (`pdbedit -L -v`).
func (e *Executor) DiscoverUsers(ctx context.Context) (string, error) {
	return e.Run(ctx, "discover-users")
}

// DiscoverShares runs `discover-shares` (`testparm -s`).
func (e *Executor) DiscoverShares(ctx context.Context) (string, error) {
	return e.Run(ctx, "discover-shares")
}

// AdoptShare comments out an existing share in smb.conf and ensures managed_shares.conf is included.
func (e *Executor) AdoptShare(ctx context.Context, share string) error {
	if err := ValidateName(share); err != nil {
		return err
	}
	_, err := e.Run(ctx, "adopt-share", share)
	return err
}

// UserCreate creates a nologin Linux user if it does not already exist.
func (e *Executor) UserCreate(ctx context.Context, username string) error {
	if err := ValidateName(username); err != nil {
		return err
	}
	_, err := e.Run(ctx, "user-create", username)
	return err
}

// UserPasswd sets/updates a Samba user's password via stdin and enables the account.
func (e *Executor) UserPasswd(ctx context.Context, username, password string) error {
	if err := ValidateName(username); err != nil {
		return err
	}
	if password == "" {
		return errors.New("password cannot be empty")
	}
	if strings.ContainsAny(password, "\x00\r\n") {
		return errors.New("password contains forbidden control characters")
	}
	_, err := e.RunWithStdin(ctx, password+"\n", "user-passwd", username)
	return err
}

// UserToggle enables or disables a Samba user account.
func (e *Executor) UserToggle(ctx context.Context, username string, enable bool) error {
	if err := ValidateName(username); err != nil {
		return err
	}
	state := "disable"
	if enable {
		state = "enable"
	}
	_, err := e.Run(ctx, "user-toggle", username, state)
	return err
}

// UserDelete removes a user from Samba (and optionally removes the nologin Linux user).
func (e *Executor) UserDelete(ctx context.Context, username string, withLinux bool) error {
	if err := ValidateName(username); err != nil {
		return err
	}
	if withLinux {
		_, err := e.Run(ctx, "user-delete", username, "--with-linux")
		return err
	}
	_, err := e.Run(ctx, "user-delete", username)
	return err
}

// GroupSync ensures a Linux group exists and synchronizes its member list.
func (e *Executor) GroupSync(ctx context.Context, group string, members []string) error {
	if err := ValidateName(group); err != nil {
		return err
	}
	for _, m := range members {
		if err := ValidateName(m); err != nil {
			return fmt.Errorf("invalid group member %q: %w", m, err)
		}
	}
	_, err := e.Run(ctx, "group-sync", group, strings.Join(members, ","))
	return err
}

// PrepDir prepares a share directory using "safe" (mkdir -p) or "acl" (setfacl) mode.
func (e *Executor) PrepDir(ctx context.Context, path, group, mode string) error {
	if err := ValidatePath(path); err != nil {
		return err
	}
	if group != "" {
		if err := ValidateName(group); err != nil {
			return err
		}
	}
	if mode != "safe" && mode != "acl" {
		return fmt.Errorf("invalid prep-dir mode %q: expected 'safe' or 'acl'", mode)
	}
	_, err := e.Run(ctx, "prep-dir", path, group, mode)
	return err
}

// ApplyConfig validates a staged config file, replaces managed_shares.conf, and reloads Samba.
func (e *Executor) ApplyConfig(ctx context.Context, tempFile string) error {
	if tempFile == "" {
		return errors.New("temp config file path cannot be empty")
	}
	_, err := e.Run(ctx, "apply-config", tempFile)
	return err
}

// StatusJSON returns the raw JSON output of `smbstatus -j`.
func (e *Executor) StatusJSON(ctx context.Context) (string, error) {
	return e.Run(ctx, "status-json")
}

// KickPID terminates an active smbd session process by PID.
func (e *Executor) KickPID(ctx context.Context, pid int) error {
	if err := ValidatePID(pid); err != nil {
		return err
	}
	_, err := e.Run(ctx, "kick-pid", strconv.Itoa(pid))
	return err
}
