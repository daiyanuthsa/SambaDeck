package config

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/local/sambadeck/internal/db"
	"github.com/local/sambadeck/internal/sysctl"
)

// DiscoveredUser represents a Samba user parsed from pdbedit and Linux passwd/group files.
type DiscoveredUser struct {
	Username    string
	LinuxUID    int
	PrimaryGID  int
	DisplayName string
	IsActive    bool
	IsProtected bool
	Groups      []string
}

// DiscoveredGroup represents a Linux group parsed from /etc/group.
type DiscoveredGroup struct {
	Name     string
	LinuxGID int
	Members  []string
}

var protectedUsernames = map[string]bool{
	"root":      true,
	"nobody":    true,
	"www-data":  true,
	"sambadeck": true,
	"daemon":    true,
	"bin":       true,
	"sys":       true,
	"sync":      true,
}

type passwdEntry struct {
	UID int
	GID int
}

// ParsePasswd parses /etc/passwd formatted content into a map of username -> passwdEntry.
func ParsePasswd(content string) map[string]passwdEntry {
	result := make(map[string]passwdEntry)
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) < 4 {
			continue
		}
		uid, err1 := strconv.Atoi(parts[2])
		gid, err2 := strconv.Atoi(parts[3])
		if err1 != nil || err2 != nil {
			continue
		}
		result[parts[0]] = passwdEntry{UID: uid, GID: gid}
	}
	return result
}

// ParseGroups parses /etc/group formatted content into DiscoveredGroup slices.
func ParseGroups(content string) []DiscoveredGroup {
	var groups []DiscoveredGroup
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) < 4 {
			continue
		}
		gid, err := strconv.Atoi(parts[2])
		if err != nil {
			continue
		}
		var members []string
		if parts[3] != "" {
			for _, m := range strings.Split(parts[3], ",") {
				m = strings.TrimSpace(m)
				if m != "" {
					members = append(members, m)
				}
			}
		}
		groups = append(groups, DiscoveredGroup{
			Name:     parts[0],
			LinuxGID: gid,
			Members:  members,
		})
	}
	return groups
}

// ParsePdbeditOutput parses the output of `pdbedit -L -v` and enriches it with
// Linux UID/GID and group memberships from passwdContent and groupContent.
func ParsePdbeditOutput(pdbeditOut, passwdContent, groupContent string) ([]DiscoveredUser, []DiscoveredGroup) {
	passwdMap := ParsePasswd(passwdContent)
	allGroups := ParseGroups(groupContent)

	gidToGroup := make(map[int]string, len(allGroups))
	userToGroups := make(map[string][]string)
	for _, g := range allGroups {
		gidToGroup[g.LinuxGID] = g.Name
		for _, m := range g.Members {
			userToGroups[m] = append(userToGroups[m], g.Name)
		}
	}

	var users []DiscoveredUser
	blocks := strings.Split(pdbeditOut, "---------------")
	for _, block := range blocks {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}

		var username, displayName, flags string
		for _, line := range strings.Split(block, "\n") {
			idx := strings.Index(line, ":")
			if idx < 0 {
				continue
			}
			key := strings.TrimSpace(line[:idx])
			val := strings.TrimSpace(line[idx+1:])
			switch key {
			case "Unix username":
				username = val
			case "Full Name":
				displayName = val
			case "Account Flags":
				flags = val
			}
		}
		if username == "" {
			continue
		}

		uid := -1
		gid := -1
		if pw, ok := passwdMap[username]; ok {
			uid = pw.UID
			gid = pw.GID
		}

		isProtected := protectedUsernames[username] || (uid >= 0 && uid < 1000)
		isActive := !strings.Contains(flags, "D")

		groupSet := make(map[string]bool)
		var groups []string
		if primaryName, ok := gidToGroup[gid]; ok && primaryName != "" {
			groupSet[primaryName] = true
			groups = append(groups, primaryName)
		}
		for _, g := range userToGroups[username] {
			if !groupSet[g] {
				groupSet[g] = true
				groups = append(groups, g)
			}
		}

		users = append(users, DiscoveredUser{
			Username:    username,
			LinuxUID:    uid,
			PrimaryGID:  gid,
			DisplayName: displayName,
			IsActive:    isActive,
			IsProtected: isProtected,
			Groups:      groups,
		})
	}

	return users, allGroups
}

// DiscoverAndImportUsers runs `sambadeck-ctl discover-users`, reads /etc/passwd
// and /etc/group, and upserts discovered Samba users & their groups into SQLite
// with origin = 'imported' without modifying existing Samba passwords.
func DiscoverAndImportUsers(ctx context.Context, exec *sysctl.Executor, store *db.Store) (int, error) {
	pdbeditOut, err := exec.DiscoverUsers(ctx)
	if err != nil {
		return 0, fmt.Errorf("discover-users: %w", err)
	}

	passwdBytes, _ := os.ReadFile("/etc/passwd")
	groupBytes, _ := os.ReadFile("/etc/group")

	users, allGroups := ParsePdbeditOutput(pdbeditOut, string(passwdBytes), string(groupBytes))

	smbUserSet := make(map[string]bool, len(users))
	importedCount := 0
	for _, u := range users {
		smbUserSet[u.Username] = true
		_, err := store.UpsertUser(ctx, &db.SmbUser{
			Username:    u.Username,
			LinuxUID:    u.LinuxUID,
			DisplayName: u.DisplayName,
			Origin:      "imported",
			IsProtected: u.IsProtected,
			IsActive:    u.IsActive,
		})
		if err != nil {
			return importedCount, fmt.Errorf("upsert user %q: %w", u.Username, err)
		}
		importedCount++
	}

	// Upsert groups that have at least one discovered Samba user (or smb_* prefix)
	// and sync their Samba user memberships.
	for _, g := range allGroups {
		var smbMembers []string
		for _, m := range g.Members {
			if smbUserSet[m] {
				smbMembers = append(smbMembers, m)
			}
		}
		if len(smbMembers) == 0 && !strings.HasPrefix(g.Name, "smb_") {
			continue
		}
		savedGrp, err := store.UpsertGroup(ctx, &db.SmbGroup{
			Name:     g.Name,
			LinuxGID: g.LinuxGID,
			Origin:   "imported",
		})
		if err != nil {
			return importedCount, fmt.Errorf("upsert group %q: %w", g.Name, err)
		}
		if err := store.SetGroupMembers(ctx, savedGrp.ID, smbMembers); err != nil {
			return importedCount, fmt.Errorf("sync group members %q: %w", g.Name, err)
		}
	}

	return importedCount, nil
}
