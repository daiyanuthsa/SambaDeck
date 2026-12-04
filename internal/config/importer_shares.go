package config

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/local/sambadeck/internal/db"
	"github.com/local/sambadeck/internal/sysctl"
)

var skippedSections = map[string]bool{
	"global":   true,
	"homes":    true,
	"printers": true,
	"print$":   true,
}

// ParseTestparmOutput parses `testparm -s` output into db.SmbShare structs
// marked with management_mode = 'unmanaged'. Custom directives are preserved
// in RawExtraOptions.
func ParseTestparmOutput(testparmOut string) []db.SmbShare {
	var shares []db.SmbShare
	var current *db.SmbShare
	var extraLines []string
	var permMap map[string]db.SharePermission

	flush := func() {
		if current == nil || current.Path == "" {
			return
		}
		current.RawExtraOptions = strings.Join(extraLines, "\n")
		for _, p := range permMap {
			current.Permissions = append(current.Permissions, p)
		}
		shares = append(shares, *current)
	}

	for _, rawLine := range strings.Split(testparmOut, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}

		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			flush()
			section := strings.TrimSpace(line[1 : len(line)-1])
			if skippedSections[strings.ToLower(section)] {
				current = nil
				extraLines = nil
				permMap = nil
				continue
			}
			current = &db.SmbShare{
				Name:           section,
				ManagementMode: "unmanaged",
				SourceFile:     "/etc/samba/smb.conf",
				Browseable:     true,
				Permissions:    []db.SharePermission{},
			}
			extraLines = nil
			permMap = make(map[string]db.SharePermission)
			continue
		}

		if current == nil {
			continue
		}

		eqIdx := strings.Index(line, "=")
		if eqIdx < 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:eqIdx]))
		val := strings.TrimSpace(line[eqIdx+1:])

		switch key {
		case "path":
			current.Path = val
		case "comment":
			current.Comment = val
		case "browseable", "browsable":
			current.Browseable = parseSambaBool(val)
		case "guest ok", "public":
			current.GuestOK = parseSambaBool(val)
		case "hide unreadable":
			current.HideUnreadable = parseSambaBool(val)
		case "hosts allow":
			current.HostsAllow = val
		case "veto files":
			current.VetoFiles = val
		case "vfs objects":
			for _, obj := range strings.Fields(val) {
				switch obj {
				case "recycle":
					current.EnableRecycle = true
				case "full_audit":
					current.EnableAudit = true
				case "fruit":
					current.EnableMacOSFruit = true
				}
			}
		case "valid users":
			addSubjectsToPermMap(permMap, val, "read", false)
		case "read list":
			addSubjectsToPermMap(permMap, val, "read", true)
		case "write list":
			addSubjectsToPermMap(permMap, val, "write", true)
		case "admin users":
			addSubjectsToPermMap(permMap, val, "admin", true)
		case "invalid users":
			addSubjectsToPermMap(permMap, val, "deny", true)
		case "include":
			// Never copy include directives into share raw_extra_options (avoids recursive include loops)
			continue
		default:
			if strings.HasPrefix(key, "recycle:") || strings.HasPrefix(key, "full_audit:") || strings.HasPrefix(key, "fruit:") {
				continue
			}
			extraLines = append(extraLines, fmt.Sprintf("%s = %s", key, val))
		}
	}

	flush()
	return shares
}

func parseSambaBool(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "yes", "true", "1":
		return true
	default:
		return false
	}
}

func addSubjectsToPermMap(permMap map[string]db.SharePermission, rawList, level string, overwrite bool) {
	// Samba lists can be space- or comma-separated
	cleaned := strings.ReplaceAll(rawList, ",", " ")
	for _, token := range strings.Fields(cleaned) {
		subjectType := "user"
		subjectName := token
		if strings.HasPrefix(token, "@") || strings.HasPrefix(token, "+") {
			subjectType = "group"
			subjectName = strings.TrimLeft(token, "@+")
		}
		if subjectName == "" {
			continue
		}
		mapKey := subjectType + ":" + subjectName
		if _, exists := permMap[mapKey]; exists && !overwrite {
			continue
		}
		permMap[mapKey] = db.SharePermission{
			SubjectType: subjectType,
			SubjectName: subjectName,
			AccessLevel: level,
		}
	}
}

// DiscoverAndImportShares runs `sambadeck-ctl discover-shares` (`testparm -s`)
// and imports undiscovered shares into SQLite as `unmanaged`. Already `managed`
// shares in SQLite are preserved untouched.
func DiscoverAndImportShares(ctx context.Context, exec *sysctl.Executor, store *db.Store) (int, error) {
	out, err := exec.DiscoverShares(ctx)
	if err != nil {
		return 0, fmt.Errorf("discover-shares: %w", err)
	}

	shares := ParseTestparmOutput(out)
	importedCount := 0
	for _, sh := range shares {
		existing, err := store.GetShareByName(ctx, sh.Name)
		if err == nil && existing.ManagementMode == "managed" {
			// Never overwrite an already-adopted managed share during discovery
			continue
		}
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return importedCount, fmt.Errorf("check existing share %q: %w", sh.Name, err)
		}

		if _, err := store.UpsertShare(ctx, &sh); err != nil {
			return importedCount, fmt.Errorf("upsert share %q: %w", sh.Name, err)
		}
		importedCount++
	}

	return importedCount, nil
}
