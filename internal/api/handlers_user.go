package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os/user"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/local/sambadeck/internal/db"
	"github.com/local/sambadeck/internal/sysctl"
)

type createUserRequest struct {
	Username    string   `json:"username"`
	Password    string   `json:"password"`
	DisplayName string   `json:"display_name"`
	Groups      []string `json:"groups"`
}

type resetPasswordRequest struct {
	Password string `json:"password"`
}

type toggleStatusRequest struct {
	IsActive bool `json:"is_active"`
}

type groupRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Members     []string `json:"members"`
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list users")
		return
	}
	if users == nil {
		users = []db.SmbUser{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if err := sysctl.ValidateName(req.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Username == "root" {
		writeError(w, http.StatusForbidden, "cannot create protected system user")
		return
	}
	if len(req.Password) < 6 {
		writeError(w, http.StatusBadRequest, "password must be at least 6 characters")
		return
	}

	ctx := r.Context()
	if err := s.exec.UserCreate(ctx, req.Username); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.exec.UserPasswd(ctx, req.Username, req.Password); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	linuxUID := lookupLinuxUID(req.Username)
	saved, err := s.store.UpsertUser(ctx, &db.SmbUser{
		Username:    req.Username,
		LinuxUID:    linuxUID,
		DisplayName: strings.TrimSpace(req.DisplayName),
		Origin:      "managed",
		IsProtected: false,
		IsActive:    true,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save user in database")
		return
	}

	for _, grpName := range req.Groups {
		grp, err := s.store.GetGroupByName(ctx, grpName)
		if err != nil {
			continue
		}
		members := append([]string{}, grp.Members...)
		found := false
		for _, m := range members {
			if m == req.Username {
				found = true
				break
			}
		}
		if !found {
			members = append(members, req.Username)
		}
		if err := s.exec.GroupSync(ctx, grp.Name, members); err == nil {
			_ = s.store.SetGroupMembers(ctx, grp.ID, members)
		}
	}

	saved, _ = s.store.GetUserByID(ctx, saved.ID)
	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		Action:     "create_user",
		TargetPath: req.Username,
		Status:     "ok",
	})

	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleResetUserPassword(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}

	var req resetPasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(req.Password) < 6 {
		writeError(w, http.StatusBadRequest, "password must be at least 6 characters")
		return
	}

	ctx := r.Context()
	u, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	if u.IsProtected {
		writeError(w, http.StatusForbidden, "cannot change password of protected system user")
		return
	}

	if err := s.exec.UserPasswd(ctx, u.Username, req.Password); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		Action:     "reset_user_password",
		TargetPath: u.Username,
		Status:     "ok",
	})

	writeJSON(w, http.StatusOK, map[string]string{"status": "password_updated"})
}

func (s *Server) handleToggleUserStatus(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}

	var req toggleStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	ctx := r.Context()
	u, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	if u.IsProtected && !req.IsActive {
		writeError(w, http.StatusForbidden, "cannot disable protected system user")
		return
	}

	if err := s.exec.UserToggle(ctx, u.Username, req.IsActive); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.SetUserActive(ctx, id, req.IsActive); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update user status")
		return
	}

	action := "disable_user"
	if req.IsActive {
		action = "enable_user"
	}
	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		Action:     action,
		TargetPath: u.Username,
		Status:     "ok",
	})

	updated, _ := s.store.GetUserByID(ctx, id)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}

	ctx := r.Context()
	u, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	if u.IsProtected {
		writeError(w, http.StatusForbidden, "cannot delete protected system user")
		return
	}

	withLinux := u.Origin == "managed"
	if err := s.exec.UserDelete(ctx, u.Username, withLinux); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.DeleteUser(ctx, id); err != nil {
		if errors.Is(err, db.ErrProtectedUser) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete user")
		return
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		Action:     "delete_user",
		TargetPath: u.Username,
		Status:     "ok",
	})

	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.store.ListGroups(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list groups")
		return
	}
	if groups == nil {
		groups = []db.SmbGroup{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var req groupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if err := sysctl.ValidateName(req.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	if err := s.exec.GroupSync(ctx, req.Name, req.Members); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	gid := lookupLinuxGID(req.Name)
	saved, err := s.store.UpsertGroup(ctx, &db.SmbGroup{
		Name:        req.Name,
		LinuxGID:    gid,
		Description: strings.TrimSpace(req.Description),
		Origin:      "managed",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save group")
		return
	}
	if err := s.store.SetGroupMembers(ctx, saved.ID, req.Members); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, _ = s.store.GetGroupByID(ctx, saved.ID)
	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		Action:     "create_group",
		TargetPath: req.Name,
		Status:     "ok",
	})

	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid group id")
		return
	}

	var req groupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	ctx := r.Context()
	grp, err := s.store.GetGroupByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "group not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load group")
		return
	}

	if err := s.exec.GroupSync(ctx, grp.Name, req.Members); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.store.UpsertGroup(ctx, &db.SmbGroup{
		Name:        grp.Name,
		LinuxGID:    grp.LinuxGID,
		Description: strings.TrimSpace(req.Description),
		Origin:      grp.Origin,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update group")
		return
	}
	if err := s.store.SetGroupMembers(ctx, id, req.Members); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, _ := s.store.GetGroupByID(ctx, id)
	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		Action:     "update_group",
		TargetPath: grp.Name,
		Status:     "ok",
	})

	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid group id")
		return
	}

	ctx := r.Context()
	grp, err := s.store.GetGroupByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "group not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load group")
		return
	}

	if err := s.store.DeleteGroup(ctx, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete group")
		return
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		Action:     "delete_group",
		TargetPath: grp.Name,
		Status:     "ok",
	})

	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func parseIDParam(r *http.Request, name string) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, name), 10, 64)
}

func lookupLinuxUID(username string) int {
	if u, err := user.Lookup(username); err == nil {
		if uid, err := strconv.Atoi(u.Uid); err == nil {
			return uid
		}
	}
	// Fallback deterministic pseudo-UID for non-Linux dry-run environments
	h := 2000
	for _, c := range username {
		h += int(c)
	}
	return h
}

func lookupLinuxGID(groupName string) int {
	if g, err := user.LookupGroup(groupName); err == nil {
		if gid, err := strconv.Atoi(g.Gid); err == nil {
			return gid
		}
	}
	h := 3000
	for _, c := range groupName {
		h += int(c)
	}
	return h
}
