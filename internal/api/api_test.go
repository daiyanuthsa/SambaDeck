package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/local/sambadeck/internal/db"
	"github.com/local/sambadeck/internal/sysctl"
)

func setupTestServer(t *testing.T) (http.Handler, *db.Store, *sysctl.Executor) {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt failed: %v", err)
	}
	if err := store.UpsertAdminUser(context.Background(), "admin", string(hash)); err != nil {
		t.Fatalf("UpsertAdminUser failed: %v", err)
	}

	exec := sysctl.NewExecutor(true)
	router, err := NewRouter(store, exec)
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}
	return router, store, exec
}

func TestAuthFlowAndOverview(t *testing.T) {
	router, _, _ := setupTestServer(t)

	// 1. Unauthenticated /api/auth/me -> 401
	req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when unauthenticated, got %d", rec.Code)
	}

	// 2. Login with valid credentials -> 200 + cookie
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d: %s", rec.Code, rec.Body.String())
	}

	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie on login")
	}

	// 3. Authenticated /api/auth/me -> 200
	req = httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/auth/me, got %d", rec.Code)
	}

	// 4. Authenticated /api/system/overview -> 200
	req = httptest.NewRequest(http.MethodGet, "/api/system/overview", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/system/overview, got %d", rec.Code)
	}
}

func TestDirectoryPathTraversalBlocked(t *testing.T) {
	router, _, _ := setupTestServer(t)

	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	cookie := loginRec.Result().Cookies()[0]

	for _, badPath := range []string{"/mnt/../etc", "/etc/samba", "/root"} {
		req := httptest.NewRequest(http.MethodGet, "/api/system/directories?path="+badPath, nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for path %q, got %d", badPath, rec.Code)
		}
	}
}

func TestSPAFallbackAndAPINotFound(t *testing.T) {
	router, _, _ := setupTestServer(t)

	// Embedded SPA root should return 200 HTML
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /, got %d", rec.Code)
	}

	// Unknown SPA route should fall back to index.html (200)
	req = httptest.NewRequest(http.MethodGet, "/shares", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on SPA fallback /shares, got %d", rec.Code)
	}

	// Unauthenticated /api/ route should return 401
	req = httptest.NewRequest(http.MethodGet, "/api/unknown-endpoint", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /api/unknown-endpoint, got %d", rec.Code)
	}

	// Authenticated unknown /api/ route should return 404
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	cookie := loginRec.Result().Cookies()[0]

	req = httptest.NewRequest(http.MethodGet, "/api/unknown-endpoint", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on authenticated /api/unknown-endpoint, got %d", rec.Code)
	}
}

func loginTestCookie(t *testing.T, router http.Handler) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d", rec.Code)
	}
	return rec.Result().Cookies()[0]
}

func TestUserProtectedDeleteAndCRUD(t *testing.T) {
	router, store, _ := setupTestServer(t)
	cookie := loginTestCookie(t, router)

	// Insert protected system user
	rootUser, err := store.UpsertUser(context.Background(), &db.SmbUser{
		Username:    "root",
		LinuxUID:    0,
		Origin:      "imported",
		IsProtected: true,
		IsActive:    true,
	})
	if err != nil {
		t.Fatalf("UpsertUser root failed: %v", err)
	}

	// Deleting protected user must return 403
	req := httptest.NewRequest(http.MethodDelete, "/api/users/"+strconv.FormatInt(rootUser.ID, 10), nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 deleting protected user, got %d", rec.Code)
	}

	// Create normal user -> 201
	payload, _ := json.Marshal(map[string]any{
		"username":     "budi",
		"password":     "pass1234",
		"display_name": "Budi",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/users", bytes.NewReader(payload))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating user, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestShareAdoptAndRecycleBin(t *testing.T) {
	router, store, exec := setupTestServer(t)
	cookie := loginTestCookie(t, router)

	tmpDir := t.TempDir()
	recycleUserDir := filepath.Join(tmpDir, ".recycle", "budi")
	if err := os.MkdirAll(recycleUserDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	trashedFile := filepath.Join(recycleUserDir, "notes.txt")
	if err := os.WriteFile(trashedFile, []byte("hello"), 0o644); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	sh, err := store.UpsertShare(context.Background(), &db.SmbShare{
		Name:           "STB-28-BigData",
		Path:           tmpDir,
		ManagementMode: "unmanaged",
		SourceFile:     "/etc/samba/smb.conf",
		Browseable:     true,
		EnableRecycle:  true,
	})
	if err != nil {
		t.Fatalf("UpsertShare failed: %v", err)
	}

	// Adopt share -> 200 and mode becomes managed
	req := httptest.NewRequest(http.MethodPost, "/api/shares/"+strconv.FormatInt(sh.ID, 10)+"/adopt", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 adopting share, got %d: %s", rec.Code, rec.Body.String())
	}

	if len(exec.RecordedCalls) < 2 || exec.RecordedCalls[0].Subcommand != "adopt-share" {
		t.Fatalf("expected adopt-share dry-run call, got %+v", exec.RecordedCalls)
	}

	// Restore recycle item -> 200 and file moved back to tmpDir/notes.txt
	restoreBody, _ := json.Marshal(map[string]any{"relative_path": "budi/notes.txt"})
	req = httptest.NewRequest(http.MethodPost, "/api/shares/"+strconv.FormatInt(sh.ID, 10)+"/recycle/restore", bytes.NewReader(restoreBody))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 restoring recycle item, got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "notes.txt")); err != nil {
		t.Fatalf("expected restored file at %s: %v", filepath.Join(tmpDir, "notes.txt"), err)
	}
}

func TestSessionsAndAuditLogs(t *testing.T) {
	router, _, _ := setupTestServer(t)
	cookie := loginTestCookie(t, router)

	req := httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/sessions, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/logs?page=1&limit=10", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/logs, got %d", rec.Code)
	}
}
