package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/local/sambadeck/internal/db"
	"github.com/local/sambadeck/internal/sysctl"
)

//go:embed all:dist
var distFS embed.FS

const sessionCookieName = "sambadeck_session"

type contextKey string

const usernameCtxKey contextKey = "username"

// SessionManager signs and verifies HTTP-only session tokens using HMAC-SHA256.
type SessionManager struct {
	secret []byte
	ttl    time.Duration
}

// NewSessionManager creates a SessionManager with a random 32-byte key if secret is empty.
func NewSessionManager(secret []byte, ttl time.Duration) (*SessionManager, error) {
	if len(secret) == 0 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, err
		}
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &SessionManager{secret: secret, ttl: ttl}, nil
}

func (sm *SessionManager) CreateToken(username string) string {
	exp := time.Now().Add(sm.ttl).Unix()
	payload := username + "|" + strconv.FormatInt(exp, 10)
	encoded := base64.RawURLEncoding.EncodeToString([]byte(payload))

	mac := hmac.New(sha256.New, sm.secret)
	mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig
}

func (sm *SessionManager) VerifyToken(token string) (string, bool) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return "", false
	}
	encoded, sig := parts[0], parts[1]

	mac := hmac.New(sha256.New, sm.secret)
	mac.Write([]byte(encoded))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expectedSig)) {
		return "", false
	}

	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", false
	}
	fields := strings.SplitN(string(raw), "|", 2)
	if len(fields) != 2 {
		return "", false
	}
	exp, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}
	return fields[0], true
}

// Server holds dependencies for the SambaDeck HTTP API and embedded SPA.
type Server struct {
	store    *db.Store
	exec     *sysctl.Executor
	sessions *SessionManager
}

// NewRouter constructs the chi HTTP router with logging, recovery, auth middleware,
// API endpoints, and embedded SPA static serving.
func NewRouter(store *db.Store, exec *sysctl.Executor) (http.Handler, error) {
	sessions, err := NewSessionManager(nil, 24*time.Hour)
	if err != nil {
		return nil, err
	}

	s := &Server{
		store:    store,
		exec:     exec,
		sessions: sessions,
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Post("/api/auth/login", s.handleLogin)
	r.Post("/api/auth/logout", s.handleLogout)

	r.Route("/api", func(apiRouter chi.Router) {
		apiRouter.Use(s.requireAuth)

		apiRouter.Get("/auth/me", s.handleMe)
		apiRouter.Get("/system/overview", s.handleSystemOverview)
		apiRouter.Post("/system/discover", s.handleSystemDiscover)
		apiRouter.Get("/system/directories", s.handleSystemDirectories)

		// Users & Groups (T5.3)
		apiRouter.Get("/users", s.handleListUsers)
		apiRouter.Post("/users", s.handleCreateUser)
		apiRouter.Patch("/users/{id}/password", s.handleResetUserPassword)
		apiRouter.Patch("/users/{id}/status", s.handleToggleUserStatus)
		apiRouter.Delete("/users/{id}", s.handleDeleteUser)

		apiRouter.Get("/groups", s.handleListGroups)
		apiRouter.Post("/groups", s.handleCreateGroup)
		apiRouter.Put("/groups/{id}", s.handleUpdateGroup)
		apiRouter.Delete("/groups/{id}", s.handleDeleteGroup)

		// Shares, Adoption & Recycle Bin (T5.4)
		apiRouter.Get("/shares", s.handleListShares)
		apiRouter.Post("/shares", s.handleCreateShare)
		apiRouter.Put("/shares/{id}", s.handleUpdateShare)
		apiRouter.Delete("/shares/{id}", s.handleDeleteShare)
		apiRouter.Post("/shares/{id}/adopt", s.handleAdoptShare)
		apiRouter.Get("/shares/{id}/recycle", s.handleListRecycle)
		apiRouter.Post("/shares/{id}/recycle/restore", s.handleRestoreRecycle)
		apiRouter.Delete("/shares/{id}/recycle", s.handleEmptyRecycle)

		// Sessions, Audit Logs & SSE Stream (T5.5)
		apiRouter.Get("/sessions", s.handleListSessions)
		apiRouter.Delete("/sessions/{pid}", s.handleKickSession)
		apiRouter.Get("/logs", s.handleListLogs)
		apiRouter.Get("/events/stream", s.handleEventsStream)

		apiRouter.NotFound(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusNotFound, "endpoint not found")
		})
	})

	spaHandler, err := newSPAHandler()
	if err != nil {
		return nil, err
	}
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			writeError(w, http.StatusNotFound, "endpoint not found")
			return
		}
		spaHandler.ServeHTTP(w, r)
	})

	return r, nil
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		username, ok := s.sessions.VerifyToken(cookie.Value)
		if !ok {
			writeError(w, http.StatusUnauthorized, "invalid or expired session")
			return
		}
		ctx := context.WithValue(r.Context(), usernameCtxKey, username)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func currentUsername(ctx context.Context) string {
	if v, ok := ctx.Value(usernameCtxKey).(string); ok {
		return v
	}
	return ""
}

func newSPAHandler() (http.Handler, error) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return nil, err
	}
	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}

		if info, err := fs.Stat(sub, cleanPath); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}

		// SPA fallback to index.html
		indexBytes, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "UI bundle not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexBytes)
	}), nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
