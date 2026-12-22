package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"online_mermaid/internal/auth"
	"online_mermaid/internal/db"
	"online_mermaid/internal/server"
	"online_mermaid/internal/webui"
)

func setupTestServer(t *testing.T) (*httptest.Server, *db.DB, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("", "mermaid-server-test-*")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	dbPath := filepath.Join(dir, "test.db")
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	_ = database.EnsureDefaultDiagram(context.Background())

	hash, _ := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	sessions := auth.NewStore(time.Hour, false)
	authHandler := auth.NewHandler("admin", hash, sessions, auth.NewLoginLimiter(10, time.Minute))

	assets, _ := webui.Dist()
	srv := server.New(server.Config{
		Addr:     "127.0.0.1:0",
		Auth:     authHandler,
		Sessions: sessions,
		DB:       database,
		Assets:   assets,
	})

	ts := httptest.NewServer(srv.Handler())
	cleanup := func() {
		ts.Close()
		database.Close()
		os.RemoveAll(dir)
	}
	return ts, database, cleanup
}

func TestAuthAndDiagramAPIs(t *testing.T) {
	ts, _, cleanup := setupTestServer(t)
	defer cleanup()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	client := ts.Client()
	client.Jar = jar

	// 1. Initial session check (not logged in)
	resp, err := client.Get(ts.URL + "/api/auth/session")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	var sess struct {
		Authenticated bool   `json:"authenticated"`
		Username      string `json:"username"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&sess)
	resp.Body.Close()
	if sess.Authenticated {
		t.Fatalf("expected unauthenticated, got true")
	}

	// 2. Unauthenticated request to /api/diagrams should return 401
	resp, err = client.Get(ts.URL + "/api/diagrams")
	if err != nil {
		t.Fatalf("get diagrams: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	// 3. Login with wrong password
	loginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": "wrong"})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", bytes.NewReader(loginPayload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("login wrong: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", resp.StatusCode)
	}

	// 4. Login with correct password
	loginPayload, _ = json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", bytes.NewReader(loginPayload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("login ok: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 5. Session check (authenticated)
	resp, _ = client.Get(ts.URL + "/api/auth/session")
	_ = json.NewDecoder(resp.Body).Decode(&sess)
	resp.Body.Close()
	if !sess.Authenticated || sess.Username != "admin" {
		t.Fatalf("expected authenticated as admin, got %+v", sess)
	}

	// 6. List diagrams
	resp, err = client.Get(ts.URL + "/api/diagrams")
	if err != nil {
		t.Fatalf("list diagrams: %v", err)
	}
	var listResp struct {
		Items []db.DiagramMeta `json:"items"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listResp)
	resp.Body.Close()
	if len(listResp.Items) != 1 || listResp.Items[0].Title != "graph1" {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// 7. Create new diagram
	createPayload, _ := json.Marshal(map[string]string{"title": "graph2", "code": "flowchart TD\n A-->B"})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/diagrams", bytes.NewReader(createPayload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("create diagram: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 created, got %d", resp.StatusCode)
	}
	var created db.Diagram
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if created.Title != "graph2" {
		t.Fatalf("expected title graph2, got %s", created.Title)
	}

	// 8. Update diagram
	updatePayload, _ := json.Marshal(map[string]string{"title": "自定义名称", "code": "flowchart LR\n X-->Y"})
	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/api/diagrams/"+created.ID, bytes.NewReader(updatePayload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("update diagram: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 ok, got %d", resp.StatusCode)
	}
	var updated db.Diagram
	_ = json.NewDecoder(resp.Body).Decode(&updated)
	resp.Body.Close()
	if updated.Title != "自定义名称" || updated.Code != "flowchart LR\n X-->Y" {
		t.Fatalf("unexpected updated: %+v", updated)
	}

	// 9. Delete diagram
	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/api/diagrams/"+created.ID, nil)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("delete diagram: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 ok on delete, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestSystemUpdateAPI(t *testing.T) {
	// Mock GitHub releases API server
	mockGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v1.0.4",
			"name":         "Release v1.0.4",
			"body":         "- Feature update\n- Bug fix",
			"published_at": time.Now().Format(time.RFC3339),
			"html_url":     "https://github.com/GreyRaphael/online_mermaid/releases/tag/v1.0.4",
			"assets": []map[string]any{
				{
					"name":                 "online-mermaid-v1.0.4-linux-amd64.tar.gz",
					"browser_download_url": "https://example.com/asset.tar.gz",
					"size":                 12345,
				},
			},
		})
	}))
	defer mockGH.Close()

	os.Setenv("ONLINE_MERMAID_UPDATE_PROXY", mockGH.URL+"/%s")
	defer os.Unsetenv("ONLINE_MERMAID_UPDATE_PROXY")

	ts, _, cleanup := setupTestServer(t)
	defer cleanup()

	jar, _ := cookiejar.New(nil)
	client := ts.Client()
	client.Jar = jar

	// 1. Unauthenticated request to /api/system/update/check should return 401
	resp, err := client.Get(ts.URL + "/api/system/update/check")
	if err != nil {
		t.Fatalf("unauth check: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	// 2. Login
	loginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", bytes.NewReader(loginPayload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %v, status: %d", err, resp.StatusCode)
	}
	resp.Body.Close()

	// 3. Authenticated request to /api/system/update/check?refresh=true
	resp, err = client.Get(ts.URL + "/api/system/update/check?refresh=true")
	if err != nil {
		t.Fatalf("check update request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 ok on check update, got %d", resp.StatusCode)
	}

	var checkRes struct {
		CurrentVersion string `json:"current_version"`
		LatestVersion  string `json:"latest_version"`
		HasUpdate      bool   `json:"has_update"`
		ReleaseTitle   string `json:"release_title"`
		ReleaseNotes   string `json:"release_notes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&checkRes); err != nil {
		t.Fatalf("decode check update: %v", err)
	}
	if checkRes.LatestVersion != "v1.0.4" {
		t.Fatalf("expected latest version v1.0.4, got %s", checkRes.LatestVersion)
	}
}

func TestForcedPasswordChangeFlow(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "forced.db")
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	state, err := database.EnsureAdminAuth(ctx, "Admin1984")
	if err != nil {
		t.Fatalf("EnsureAdminAuth: %v", err)
	}
	sessions := auth.NewStore(time.Hour, false)
	authHandler := auth.NewHandler(
		"admin",
		state.PasswordHash,
		sessions,
		auth.NewLoginLimiter(10, time.Minute),
		auth.WithMustChangePassword(state.MustChangePassword),
		auth.WithPasswordSaver(database.SaveAdminPassword),
		auth.WithChangePasswordLimiter(auth.NewLoginLimiter(20, time.Minute)),
	)
	assets, _ := webui.Dist()
	srv := server.New(server.Config{
		Addr:     "127.0.0.1:0",
		Auth:     authHandler,
		Sessions: sessions,
		DB:       database,
		Assets:   assets,
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := ts.Client()
	client.Jar = jar

	// Login with default password
	loginBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "Admin1984"})
	resp, err := client.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	var loginRes struct {
		Authenticated      bool `json:"authenticated"`
		MustChangePassword bool `json:"mustChangePassword"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&loginRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !loginRes.Authenticated || !loginRes.MustChangePassword {
		t.Fatalf("unexpected login response: status=%d body=%+v", resp.StatusCode, loginRes)
	}
	oldCookies := resp.Cookies()

	// Business endpoints must be blocked with 403 password_change_required
	resp, err = client.Get(ts.URL + "/api/diagrams")
	if err != nil {
		t.Fatalf("get diagrams blocked: %v", err)
	}
	var errRes struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&errRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || errRes.Code != "password_change_required" {
		t.Fatalf("expected 403 password_change_required, got status=%d code=%q", resp.StatusCode, errRes.Code)
	}

	// Wrong current password rejected
	badChange, _ := json.Marshal(map[string]string{"currentPassword": "wrong", "newPassword": "NewPassword2026"})
	resp, err = client.Post(ts.URL+"/api/auth/change-password", "application/json", bytes.NewReader(badChange))
	if err != nil {
		t.Fatalf("bad change password: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong currentPassword, got %d", resp.StatusCode)
	}

	// Valid password change succeeds and rotates session
	goodChange, _ := json.Marshal(map[string]string{"currentPassword": "Admin1984", "newPassword": "NewPassword2026"})
	resp, err = client.Post(ts.URL+"/api/auth/change-password", "application/json", bytes.NewReader(goodChange))
	if err != nil {
		t.Fatalf("good change password: %v", err)
	}
	var changeRes struct {
		Authenticated      bool `json:"authenticated"`
		MustChangePassword bool `json:"mustChangePassword"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&changeRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !changeRes.Authenticated || changeRes.MustChangePassword {
		t.Fatalf("unexpected change response: status=%d body=%+v", resp.StatusCode, changeRes)
	}

	// Old session cookie must be invalidated
	oldReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/diagrams", nil)
	for _, c := range oldCookies {
		oldReq.AddCookie(c)
	}
	oldResp, err := http.DefaultClient.Do(oldReq)
	if err != nil {
		t.Fatalf("old cookie request: %v", err)
	}
	oldResp.Body.Close()
	if oldResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected old cookie to return 401, got %d", oldResp.StatusCode)
	}

	// New session cookie can now access business endpoints
	resp, err = client.Get(ts.URL + "/api/diagrams")
	if err != nil {
		t.Fatalf("get diagrams after change: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 after password change, got %d", resp.StatusCode)
	}

	// Persisted DB state reflects updated hash and mustChangePassword=false
	reloaded, err := database.EnsureAdminAuth(ctx, "Admin1984")
	if err != nil {
		t.Fatalf("reload EnsureAdminAuth: %v", err)
	}
	if reloaded.MustChangePassword {
		t.Fatal("expected persisted mustChangePassword=false")
	}
	if err := bcrypt.CompareHashAndPassword(reloaded.PasswordHash, []byte("NewPassword2026")); err != nil {
		t.Fatalf("persisted hash does not match NewPassword2026: %v", err)
	}
}
