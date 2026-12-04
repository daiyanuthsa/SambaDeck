package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/local/sambadeck/internal/config"
	"github.com/local/sambadeck/internal/db"
	"github.com/local/sambadeck/internal/sysctl"
)

type shareRequest struct {
	Name             string               `json:"name"`
	Path             string               `json:"path"`
	Comment          string               `json:"comment"`
	Browseable       bool                 `json:"browseable"`
	GuestOK          bool                 `json:"guest_ok"`
	HideUnreadable   bool                 `json:"hide_unreadable"`
	EnableRecycle    bool                 `json:"enable_recycle"`
	EnableAudit      bool                 `json:"enable_audit"`
	EnableMacOSFruit bool                 `json:"enable_macos_fruit"`
	HostsAllow       string               `json:"hosts_allow"`
	VetoFiles        string               `json:"veto_files"`
	RawExtraOptions  string               `json:"raw_extra_options"`
	Permissions      []db.SharePermission `json:"permissions"`
	PrepMode         string               `json:"prep_mode"`
	PrepGroup        string               `json:"prep_group"`
}

type recycleEntry struct {
	RelativePath string    `json:"relative_path"`
	Name         string    `json:"name"`
	SizeBytes    int64     `json:"size_bytes"`
	ModifiedAt   time.Time `json:"modified_at"`
}

type restoreRecycleRequest struct {
	RelativePath string `json:"relative_path"`
	Overwrite    bool   `json:"overwrite"`
}

func (s *Server) handleListShares(w http.ResponseWriter, r *http.Request) {
	shares, err := s.store.ListShares(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list shares")
		return
	}
	if shares == nil {
		shares = []db.SmbShare{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": shares})
}

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request) {
	var req shareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Path = filepath.ToSlash(filepath.Clean(strings.TrimSpace(req.Path)))
	if err := sysctl.ValidateName(req.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := sysctl.ValidatePath(req.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validatePermissions(req.Permissions); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	prepMode := req.PrepMode
	if prepMode == "" {
		prepMode = "safe"
	}

	ctx := r.Context()
	if err := s.exec.PrepDir(ctx, req.Path, req.PrepGroup, prepMode); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	perms := req.Permissions
	if perms == nil {
		perms = []db.SharePermission{}
	}

	saved, err := s.store.UpsertShare(ctx, &db.SmbShare{
		Name:             req.Name,
		Path:             req.Path,
		Comment:          req.Comment,
		ManagementMode:   "managed",
		SourceFile:       "/etc/samba/managed_shares.conf",
		RawExtraOptions:  req.RawExtraOptions,
		Browseable:       req.Browseable,
		GuestOK:          req.GuestOK,
		HideUnreadable:   req.HideUnreadable,
		EnableRecycle:    req.EnableRecycle,
		EnableAudit:      req.EnableAudit,
		EnableMacOSFruit: req.EnableMacOSFruit,
		HostsAllow:       req.HostsAllow,
		VetoFiles:        req.VetoFiles,
		Permissions:      perms,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save share")
		return
	}

	if err := config.ApplyManagedShares(ctx, s.exec, s.store); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		ShareName:  saved.Name,
		Action:     "create_share",
		TargetPath: saved.Path,
		Status:     "ok",
	})

	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleUpdateShare(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid share id")
		return
	}

	var req shareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	ctx := r.Context()
	existing, err := s.store.GetShareByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "share not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load share")
		return
	}
	if existing.ManagementMode != "managed" {
		writeError(w, http.StatusConflict, "unmanaged share must be adopted before editing")
		return
	}

	targetPath := existing.Path
	if strings.TrimSpace(req.Path) != "" {
		targetPath = filepath.ToSlash(filepath.Clean(strings.TrimSpace(req.Path)))
		if err := sysctl.ValidatePath(targetPath); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := validatePermissions(req.Permissions); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	perms := req.Permissions
	if perms == nil {
		perms = []db.SharePermission{}
	}

	saved, err := s.store.UpsertShare(ctx, &db.SmbShare{
		Name:             existing.Name,
		Path:             targetPath,
		Comment:          req.Comment,
		ManagementMode:   "managed",
		SourceFile:       "/etc/samba/managed_shares.conf",
		RawExtraOptions:  req.RawExtraOptions,
		Browseable:       req.Browseable,
		GuestOK:          req.GuestOK,
		HideUnreadable:   req.HideUnreadable,
		EnableRecycle:    req.EnableRecycle,
		EnableAudit:      req.EnableAudit,
		EnableMacOSFruit: req.EnableMacOSFruit,
		HostsAllow:       req.HostsAllow,
		VetoFiles:        req.VetoFiles,
		Permissions:      perms,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update share")
		return
	}

	if err := config.ApplyManagedShares(ctx, s.exec, s.store); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		ShareName:  saved.Name,
		Action:     "update_share",
		TargetPath: saved.Path,
		Status:     "ok",
	})

	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteShare(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid share id")
		return
	}

	ctx := r.Context()
	existing, err := s.store.GetShareByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "share not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load share")
		return
	}

	// Non-destructive rule: NEVER delete physical directory on disk.
	if err := s.store.DeleteShare(ctx, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete share")
		return
	}

	if existing.ManagementMode == "managed" {
		if err := config.ApplyManagedShares(ctx, s.exec, s.store); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		ShareName:  existing.Name,
		Action:     "delete_share",
		TargetPath: existing.Path,
		Status:     "ok",
	})

	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleAdoptShare(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid share id")
		return
	}

	ctx := r.Context()
	existing, err := s.store.GetShareByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "share not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load share")
		return
	}

	if existing.ManagementMode == "managed" {
		writeJSON(w, http.StatusOK, existing)
		return
	}

	if err := s.exec.AdoptShare(ctx, existing.Name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.AdoptShare(ctx, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update share mode")
		return
	}
	if err := config.ApplyManagedShares(ctx, s.exec, s.store); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		ShareName:  existing.Name,
		Action:     "adopt_share",
		TargetPath: existing.Path,
		Status:     "ok",
	})

	adopted, _ := s.store.GetShareByID(ctx, id)
	writeJSON(w, http.StatusOK, adopted)
}

func (s *Server) handleListRecycle(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid share id")
		return
	}

	sh, err := s.store.GetShareByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "share not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load share")
		return
	}

	recycleRoot := filepath.Join(sh.Path, ".recycle")
	entries := []recycleEntry{}
	if _, err := os.Stat(recycleRoot); err == nil {
		_ = filepath.WalkDir(recycleRoot, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(recycleRoot, p)
			if err != nil {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			entries = append(entries, recycleEntry{
				RelativePath: filepath.ToSlash(rel),
				Name:         d.Name(),
				SizeBytes:    info.Size(),
				ModifiedAt:   info.ModTime(),
			})
			return nil
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"items": entries})
}

func (s *Server) handleRestoreRecycle(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid share id")
		return
	}

	var req restoreRecycleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	ctx := r.Context()
	sh, err := s.store.GetShareByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "share not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load share")
		return
	}

	recycleRoot := filepath.Join(sh.Path, ".recycle")
	srcPath, cleanRel, err := safeJoinUnder(recycleRoot, req.RelativePath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if _, err := os.Stat(srcPath); err != nil {
		writeError(w, http.StatusNotFound, "recycle item not found")
		return
	}

	// Strip leading username directory if recycle:repository = .recycle/%U
	destRel := cleanRel
	if parts := strings.SplitN(filepath.ToSlash(cleanRel), "/", 2); len(parts) == 2 {
		destRel = parts[1]
	}
	destPath, _, err := safeJoinUnder(sh.Path, destRel)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if !req.Overwrite {
		if _, err := os.Stat(destPath); err == nil {
			writeError(w, http.StatusConflict, "destination file already exists")
			return
		}
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create destination directory")
		return
	}
	if err := os.Rename(srcPath, destPath); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to restore file")
		return
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		ShareName:  sh.Name,
		Action:     "restore_recycle",
		TargetPath: destRel,
		Status:     "ok",
	})

	writeJSON(w, http.StatusOK, map[string]string{"status": "restored", "path": filepath.ToSlash(destRel)})
}

func (s *Server) handleEmptyRecycle(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid share id")
		return
	}

	ctx := r.Context()
	sh, err := s.store.GetShareByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "share not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load share")
		return
	}

	recycleRoot := filepath.Join(sh.Path, ".recycle")
	relParam := strings.TrimSpace(r.URL.Query().Get("relative_path"))

	if relParam != "" {
		target, _, err := safeJoinUnder(recycleRoot, relParam)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := os.Remove(target); err != nil {
			writeError(w, http.StatusNotFound, "recycle item not found")
			return
		}
	} else if _, err := os.Stat(recycleRoot); err == nil {
		entries, err := os.ReadDir(recycleRoot)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read recycle bin")
			return
		}
		for _, entry := range entries {
			_ = os.RemoveAll(filepath.Join(recycleRoot, entry.Name()))
		}
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		ShareName:  sh.Name,
		Action:     "empty_recycle",
		TargetPath: relParam,
		Status:     "ok",
	})

	writeJSON(w, http.StatusOK, map[string]string{"status": "emptied"})
}

func validatePermissions(perms []db.SharePermission) error {
	for _, p := range perms {
		if p.SubjectType != "user" && p.SubjectType != "group" {
			return errors.New("permission subject_type must be 'user' or 'group'")
		}
		if err := sysctl.ValidateName(p.SubjectName); err != nil {
			return err
		}
		switch p.AccessLevel {
		case "read", "write", "admin", "deny":
		default:
			return errors.New("permission access_level must be read, write, admin, or deny")
		}
	}
	return nil
}

func safeJoinUnder(baseDir, rel string) (string, string, error) {
	if rel == "" || strings.Contains(rel, "..") {
		return "", "", errors.New("invalid relative path")
	}
	cleanRel := filepath.Clean(filepath.FromSlash(strings.TrimPrefix(rel, "/")))
	if cleanRel == "." || strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
		return "", "", errors.New("invalid relative path")
	}
	joined := filepath.Join(baseDir, cleanRel)
	absBase, err1 := filepath.Abs(baseDir)
	absJoined, err2 := filepath.Abs(joined)
	if err1 != nil || err2 != nil || !strings.HasPrefix(absJoined, absBase+string(filepath.Separator)) {
		return "", "", errors.New("path escapes base directory")
	}
	return joined, filepath.ToSlash(cleanRel), nil
}
