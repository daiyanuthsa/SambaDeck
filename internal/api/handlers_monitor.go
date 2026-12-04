package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/local/sambadeck/internal/db"
	"github.com/local/sambadeck/internal/sysctl"
)

type activeSession struct {
	PID             string `json:"pid"`
	Username        string `json:"username"`
	Group           string `json:"group"`
	RemoteMachine   string `json:"remote_machine"`
	Hostname        string `json:"hostname"`
	ProtocolVersion string `json:"protocol_version"`
	Encryption      string `json:"encryption"`
	Signing         string `json:"signing"`
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	sessions, raw, err := s.fetchActiveSessions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions": sessions,
		"raw":      raw,
	})
}

func (s *Server) fetchActiveSessions(ctx context.Context) ([]activeSession, map[string]any, error) {
	out, err := s.exec.StatusJSON(ctx)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(out) == "" {
		return []activeSession{}, map[string]any{}, nil
	}

	var parsed struct {
		Sessions map[string]struct {
			SessionID       string `json:"session_id"`
			ServerID        struct {
				PID string `json:"pid"`
			} `json:"server_id"`
			Username        string `json:"username"`
			Groupname       string `json:"groupname"`
			RemoteMachine   string `json:"remote_machine"`
			Hostname        string `json:"hostname"`
			SessionDialect  string `json:"session_dialect"`
			Encryption      struct {
				Cipher string `json:"cipher"`
			} `json:"encryption"`
			Signing struct {
				Cipher string `json:"cipher"`
			} `json:"signing"`
		} `json:"sessions"`
	}

	var raw map[string]any
	_ = json.Unmarshal([]byte(out), &raw)

	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		return []activeSession{}, raw, nil
	}

	sessions := make([]activeSession, 0, len(parsed.Sessions))
	for _, sess := range parsed.Sessions {
		sessions = append(sessions, activeSession{
			PID:             sess.ServerID.PID,
			Username:        sess.Username,
			Group:           sess.Groupname,
			RemoteMachine:   sess.RemoteMachine,
			Hostname:        sess.Hostname,
			ProtocolVersion: sess.SessionDialect,
			Encryption:      sess.Encryption.Cipher,
			Signing:         sess.Signing.Cipher,
		})
	}
	return sessions, raw, nil
}

func (s *Server) handleKickSession(w http.ResponseWriter, r *http.Request) {
	pidStr := chi.URLParam(r, "pid")
	pid, err := strconv.Atoi(pidStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pid")
		return
	}
	if err := sysctl.ValidatePID(pid); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	if err := s.exec.KickPID(ctx, pid); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.store.InsertAuditLog(ctx, &db.AuditLog{
		Source:     "admin_panel",
		Username:   currentUsername(ctx),
		ClientIP:   r.RemoteAddr,
		Action:     "kick_session",
		TargetPath: pidStr,
		Status:     "ok",
	})

	writeJSON(w, http.StatusOK, map[string]string{"status": "kicked", "pid": pidStr})
}

func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if page < 1 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	filter := db.AuditLogFilter{
		Source:    strings.TrimSpace(q.Get("source")),
		Username:  strings.TrimSpace(q.Get("username")),
		ShareName: strings.TrimSpace(q.Get("share_name")),
		Action:    strings.TrimSpace(q.Get("action")),
		Page:      page,
		Limit:     limit,
	}

	logs, total, err := s.store.ListAuditLogs(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query audit logs")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"logs":  logs,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

func (s *Server) handleEventsStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	sendSnapshot := func() {
		sessions, _, err := s.fetchActiveSessions(r.Context())
		if err != nil {
			sessions = []activeSession{}
		}
		logs, _, err := s.store.ListAuditLogs(r.Context(), db.AuditLogFilter{Page: 1, Limit: 20})
		if err != nil {
			logs = []db.AuditLog{}
		}
		payload, _ := json.Marshal(map[string]any{
			"timestamp": time.Now().UTC().Format(time.RFC3339),
			"sessions":  sessions,
			"logs":      logs,
		})
		fmt.Fprintf(w, "event: update\ndata: %s\n\n", payload)
		flusher.Flush()
	}

	sendSnapshot()

	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			sendSnapshot()
		}
	}
}
