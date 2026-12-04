package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/local/sambadeck/internal/config"
	"github.com/local/sambadeck/internal/db"
	"github.com/local/sambadeck/internal/sysctl"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type DiskUsage struct {
	Path       string `json:"path"`
	TotalBytes uint64 `json:"total_bytes"`
	UsedBytes  uint64 `json:"used_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
}

type DirectoryEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}

	admin, err := s.store.GetAdminUserByUsername(r.Context(), req.Username)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to verify credentials")
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(req.Password)); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	token := s.sessions.CreateToken(admin.Username)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((24 * time.Hour).Seconds()),
	})

	writeJSON(w, http.StatusOK, map[string]string{
		"username": admin.Username,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"username": currentUsername(r.Context()),
	})
}

func (s *Server) handleSystemOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	sambaVersion := "unknown"
	if out, err := exec.CommandContext(ctx, "smbd", "--version").Output(); err == nil {
		sambaVersion = strings.TrimSpace(string(out))
	}

	smbdStatus := "unknown"
	if out, err := exec.CommandContext(ctx, "systemctl", "is-active", "smbd").Output(); err == nil {
		smbdStatus = strings.TrimSpace(string(out))
	} else if s.exec.DryRun {
		smbdStatus = "dry-run"
	}

	users, err := s.store.ListUsers(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query users")
		return
	}
	shares, err := s.store.ListShares(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query shares")
		return
	}

	managedCount := 0
	unmanagedCount := 0
	for _, sh := range shares {
		if sh.ManagementMode == "managed" {
			managedCount++
		} else {
			unmanagedCount++
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"samba_version":    sambaVersion,
		"smbd_status":      smbdStatus,
		"total_users":      len(users),
		"managed_shares":   managedCount,
		"unmanaged_shares": unmanagedCount,
		"mounts":           listMountDiskUsage("/mnt"),
	})
}

func (s *Server) handleSystemDiscover(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	userCount, err := config.DiscoverAndImportUsers(ctx, s.exec, s.store)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	shareCount, err := config.DiscoverAndImportShares(ctx, s.exec, s.store)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:   "admin_panel",
		Username: currentUsername(ctx),
		ClientIP: r.RemoteAddr,
		Action:   "discover_system",
		Status:   "ok",
	})

	writeJSON(w, http.StatusOK, map[string]int{
		"users_imported":  userCount,
		"shares_imported": shareCount,
	})
}

func (s *Server) handleSystemDirectories(w http.ResponseWriter, r *http.Request) {
	reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if reqPath == "" {
		reqPath = "/mnt"
	}

	if strings.Contains(reqPath, "..") {
		writeError(w, http.StatusBadRequest, "path traversal is not allowed")
		return
	}
	cleanPath := filepath.ToSlash(filepath.Clean(reqPath))
	if err := sysctl.ValidatePath(cleanPath); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	entries, err := os.ReadDir(cleanPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unable to read directory")
		return
	}

	dirs := []DirectoryEntry{}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dirs = append(dirs, DirectoryEntry{
			Name: entry.Name(),
			Path: filepath.ToSlash(filepath.Join(cleanPath, entry.Name())),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"path":        cleanPath,
		"directories": dirs,
	})
}
