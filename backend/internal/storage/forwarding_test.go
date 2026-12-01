package storage_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mockman/internal/admin"
	mockruntime "mockman/internal/runtime"
	"mockman/internal/storage"
)

func TestForwardingCatalog(t *testing.T) {
	servers := storage.ForwardServers()
	seen := map[string]bool{}
	for _, server := range servers {
		u, err := url.Parse(server.URL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || server.Name == "" || seen[server.URL] {
			t.Fatalf("invalid server: %+v", server)
		}
		seen[server.URL] = true
	}
	for _, value := range []string{"", "https://unlisted.example.com", "http://localhost:8080/base"} {
		if !storage.ValidForwardServer(value) {
			t.Errorf("valid destination rejected: %q", value)
		}
	}
	for _, value := range []string{"javascript:alert(1)", "/relative", "https://", "https://user:pass@example.com", "https://example.com/#fragment", " https://example.com"} {
		if storage.ValidForwardServer(value) {
			t.Errorf("invalid destination accepted: %q", value)
		}
	}
}

func TestForwardingSettingsAndFallback(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	initial, err := s.Forwarding(ctx)
	if err != nil || initial.SelectedURL != "" {
		t.Fatalf("unexpected initial settings: %+v %v", initial, err)
	}
	target := "https://upstream.example.com"
	if err = s.SetForwarding(ctx, target); err != nil {
		t.Fatal(err)
	}
	reloaded := &storage.Store{DB: s.DB}
	saved, err := reloaded.Forwarding(ctx)
	if err != nil || saved.SelectedURL != target {
		t.Fatalf("selection not persisted: %+v %v", saved, err)
	}
	h := admin.Server{Store: s, Origin: "http://example.com"}.Handler()
	bad := httptest.NewRequest("PUT", "/api/forwarding", strings.NewReader(`{"selectedUrl":"javascript:alert(1)"}`))
	bad.Header.Set("Content-Type", "application/json")
	bad.Header.Set("X-Mockman-Admin", "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, bad)
	if w.Code != 422 {
		t.Fatalf("invalid destination accepted: %d %s", w.Code, w.Body.String())
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/base/unknown" || r.URL.Query().Get("q") != "yes" || r.URL.Query().Has("mockmanSession") || string(raw) != "payload" || r.Header.Get("Authorization") != "Bearer test" {
			t.Errorf("forwarded incorrectly: %s %s %s", r.Method, r.URL, raw)
		}
		w.Header().Set("X-Upstream", "yes")
		w.WriteHeader(202)
		io.WriteString(w, "upstream response")
	}))
	defer upstream.Close()
	// Custom destinations use the same persisted setting as catalog suggestions.
	if err = s.SetForwarding(ctx, upstream.URL+"/base"); err != nil {
		t.Fatal(err)
	}
	runtime := mockruntime.Handler(s)
	for _, path := range []string{"/mockman-mock/missing/feature/unknown", "/mockman-mock/demo/missing/unknown", "/mockman-mock/demo/agreements/unknown"} {
		request := httptest.NewRequest("POST", path+"?q=yes&mockmanSession=isolated", strings.NewReader("payload"))
		request.Header.Set("Authorization", "Bearer test")
		w := httptest.NewRecorder()
		runtime.ServeHTTP(w, request)
		if w.Code != 202 || w.Body.String() != "upstream response" || w.Header().Get("X-Upstream") != "yes" {
			t.Fatalf("fallback failed: %s %d %s", path, w.Code, w.Body.String())
		}
	}
	if err = s.SetForwarding(ctx, ""); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	runtime.ServeHTTP(w, httptest.NewRequest("GET", "/mockman-mock/missing/feature/unknown", nil))
	if w.Code != 404 {
		t.Fatalf("disabled fallback should return 404, got %d", w.Code)
	}
}

func TestFallbackPreservesEncodedPath(t *testing.T) {
	s := testStore(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.URL.RequestURI())) }))
	defer upstream.Close()
	if err := s.SetForwarding(context.Background(), upstream.URL); err != nil {
		t.Fatal(err)
	}
	handler := mockruntime.Handler(s)
	for _, path := range []string{"/mockman-mock/missing/feature/files/a%2Fb", "/mockman-mock%2Fmissing%2Ffeature%2Ffiles/a%2Fb"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "http://mock.test"+path+"?x=a%2Bb&mockmanSession=isolated", nil))
		if w.Code != 200 || w.Body.String() != "/files/a%2Fb?x=a%2Bb" {
			t.Fatalf("encoded URL changed: %d %s", w.Code, w.Body)
		}
	}
}
