package storage_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"mockman/internal/admin"
	"mockman/internal/engine"
	mockruntime "mockman/internal/runtime"
	"mockman/internal/storage"
)

func accountStore(t *testing.T) *storage.Store {
	t.Helper()
	s := testStore(t)
	if err := s.InitAccounts(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		var accounts []storage.Account
		if err := s.DB.Find(&accounts).Error; err != nil {
			t.Error(err)
			return
		}
		for _, account := range accounts {
			if strings.HasPrefix(account.WorkspaceSchema, "mockman_ws_") {
				if err := s.DB.Exec(`DROP SCHEMA "` + account.WorkspaceSchema + `" CASCADE`).Error; err != nil {
					t.Error(err)
				}
			}
		}
	})
	return s
}
func authRequest(h http.Handler, method, path, token string, input any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(input)
	r := httptest.NewRequest(method, "http://admin.test"+path, strings.NewReader(string(raw)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Mockman-Admin", "1")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

type authResult struct {
	User  storage.Account `json:"user"`
	Token string          `json:"token"`
}

func registerAccount(t *testing.T, h http.Handler, email string) authResult {
	t.Helper()
	w := authRequest(h, "POST", "/api/auth/register", "", map[string]string{"email": email, "password": "A good password 123!"})
	requireStatus(t, w, 201)
	var result authResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Token) != 64 || result.User.ID == "" {
		t.Fatal("missing session or user")
	}
	if strings.Contains(w.Body.String(), "password") || strings.Contains(w.Body.String(), "workspaceSchema") {
		t.Fatal("private fields leaked")
	}
	return result
}
func TestAccountSessionsAndWorkspaceIsolation(t *testing.T) {
	s := accountStore(t)
	h := admin.Server{Store: s, RequireAuth: true, Origin: "http://admin.test", MockOrigin: "http://mock.test"}.Handler()
	requireStatus(t, authRequest(h, "GET", "/api/config", "", nil), 401)
	requireStatus(t, authRequest(h, "GET", "/api/health", "", nil), 200)
	requireStatus(t, authRequest(h, "POST", "/api/auth/register", "", map[string]string{"email": "invalid", "password": "A good password 123!"}), 422)
	requireStatus(t, authRequest(h, "POST", "/api/auth/register", "", map[string]string{"email": "short@example.com", "password": "short"}), 422)
	alice := registerAccount(t, h, " Alice@Example.com ")
	bob := registerAccount(t, h, "bob@example.com")
	if alice.User.Email != "alice@example.com" {
		t.Fatal("email not normalized")
	}
	requireStatus(t, authRequest(h, "POST", "/api/auth/register", "", map[string]string{"email": "ALICE@example.com", "password": "A good password 123!"}), 409)
	requireStatus(t, authRequest(h, "POST", "/api/auth/login", "", map[string]string{"email": "alice@example.com", "password": "wrong"}), 401)
	requireStatus(t, authRequest(h, "POST", "/api/auth/login", "", map[string]string{"email": "unknown@example.com", "password": "wrong"}), 401)

	// Registration starts empty, despite the existing original workspace data.
	for _, token := range []string{alice.Token, bob.Token} {
		w := authRequest(h, "GET", "/api/config", token, nil)
		requireStatus(t, w, 200)
		var c engine.Config
		_ = json.Unmarshal(w.Body.Bytes(), &c)
		if len(c.Projects) != 0 || c.Version != 1 {
			t.Fatalf("new workspace leaked data: %s", w.Body.String())
		}
	}
	seed := storage.Sample()
	seed.Projects[0].Features[0].Endpoints[0].Scenarios[0].Behavior = "always"
	seed.Projects[0].Features[0].Endpoints[0].Scenarios[0].ResponseIDs = []string{"success"}
	requireStatus(t, authRequest(h, "PUT", "/api/config", alice.Token, seed), 200)
	requireStatus(t, authRequest(h, "GET", "/api/projects/demo", bob.Token, nil), 404)
	requireStatus(t, authRequest(h, "PUT", "/api/projects/demo", bob.Token, map[string]any{"version": 1, "value": seed.Projects[0]}), 404)
	// Identical project IDs are valid in separate workspaces.
	requireStatus(t, authRequest(h, "PUT", "/api/config", bob.Token, seed), 200)
	requireStatus(t, authRequest(h, "PUT", "/api/forwarding", alice.Token, map[string]string{"selectedUrl": "https://alice.example.com"}), 200)
	w := authRequest(h, "GET", "/api/forwarding", bob.Token, nil)
	requireStatus(t, w, 200)
	if strings.Contains(w.Body.String(), "alice.example.com") {
		t.Fatal("forwarding leaked")
	}

	// Persistent session records survive construction of a new HTTP handler.
	h = admin.Server{Store: s, RequireAuth: true, Origin: "http://admin.test", MockOrigin: "http://mock.test"}.Handler()
	requireStatus(t, authRequest(h, "GET", "/api/auth/me", alice.Token, nil), 200)
	login := authRequest(h, "POST", "/api/auth/login", "", map[string]string{"email": "ALICE@example.com", "password": "A good password 123!"})
	requireStatus(t, login, 200)
	var second authResult
	_ = json.Unmarshal(login.Body.Bytes(), &second)
	requireStatus(t, authRequest(h, "POST", "/api/auth/logout", alice.Token, map[string]any{}), 200)
	requireStatus(t, authRequest(h, "GET", "/api/config", alice.Token, nil), 401)
	requireStatus(t, authRequest(h, "GET", "/api/config", second.Token, nil), 200)
	var count int64
	if err := s.DB.Table("account_sessions").Where("token_hash IN ?", []string{alice.Token, second.Token}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("raw tokens stored")
	}

	// The mock listener selects the account's workspace without requiring login.
	mock := mockruntime.WorkspaceHandler(s, "http://mock.test")
	request := httptest.NewRequest("POST", "http://mock.test/w/"+bob.User.ID+"/mockman-mock/demo/agreements/v1/agreements/acceptances", strings.NewReader(`{}`))
	response := httptest.NewRecorder()
	mock.ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("public workspace mock failed: %d %s", response.Code, response.Body.String())
	}
	// Logs from Bob's request do not appear in Alice's workspace.
	w = authRequest(h, "GET", "/api/logs?project=demo&environment=development", second.Token, nil)
	requireStatus(t, w, 200)
	var logs []storage.Log
	_ = json.Unmarshal(w.Body.Bytes(), &logs)
	if len(logs) != 0 {
		t.Fatal("logs leaked between accounts")
	}
	// The pooled connection's search_path was restored after scoped requests.
	original, err := s.Config(context.Background())
	if err != nil || len(original.Projects) != 1 {
		t.Fatalf("root search_path changed: %v", err)
	}
}

func TestExistingWorkspaceAssignmentScript(t *testing.T) {
	if _, err := exec.LookPath("psql"); err != nil {
		t.Skip("psql required")
	}
	s := accountStore(t)
	h := admin.Server{Store: s, RequireAuth: true, Origin: "http://admin.test"}.Handler()
	target := registerAccount(t, h, "mockman@getvymo.com")
	databaseURL, err := withSearchPath(os.Getenv("TEST_DATABASE_URL"), s.AccountSchema)
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("../../../scripts/assign-existing-workspace.sql")
	if err != nil {
		t.Fatal(err)
	}
	run := func(email string) error {
		cmd := exec.Command("psql", databaseURL, "-v", "account_email="+email, "-f", script)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, output)
		}
		return nil
	}
	if err := run("missing@example.com"); err == nil {
		t.Fatal("missing account accepted")
	}
	// Refuse replacement if the account has already created projects.
	requireStatus(t, authRequest(h, "PUT", "/api/config", target.Token, storage.Sample()), 200)
	if err := run("mockman@getvymo.com"); err == nil {
		t.Fatal("non-empty workspace overwritten")
	}
	requireStatus(t, authRequest(h, "PUT", "/api/config", target.Token, engine.Config{Version: 2, Projects: []engine.Project{}}), 200)
	if err := run("mockman@getvymo.com"); err != nil {
		t.Fatal(err)
	}
	if err := run("mockman@getvymo.com"); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	w := authRequest(h, "GET", "/api/config", target.Token, nil)
	requireStatus(t, w, 200)
	var c engine.Config
	_ = json.Unmarshal(w.Body.Bytes(), &c)
	if len(c.Projects) != 1 || c.Projects[0].ID != "demo" {
		t.Fatal("existing data not assigned")
	}
	other := registerAccount(t, h, "other@example.com")
	if err := run("other@example.com"); err == nil {
		t.Fatal("existing owner replaced")
	}
	requireStatus(t, authRequest(h, "GET", "/api/projects/demo", other.Token, nil), 404)
	// Clean up the empty schema retained by the transfer script.
	if err := s.DB.Exec(`DROP SCHEMA "mockman_ws_` + target.User.ID + `" CASCADE`).Error; err != nil {
		t.Fatal(err)
	}
}
