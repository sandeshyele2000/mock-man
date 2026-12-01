package runtime

import (
	"io"
	"mockman/internal/engine"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestForwardRequest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/base/items" || r.URL.Query().Get("q") != "yes" || string(raw) != "payload" || r.Header.Get("Authorization") != "Bearer token" || r.Header.Get("X-Mock-Project") != "" {
			t.Errorf("incorrect forwarding: %s %s %s", r.URL, string(raw), r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ok":false}`)
	}))
	defer upstream.Close()
	r := httptest.NewRequest("POST", "/mockman-mock/demo/feature/items?q=yes", strings.NewReader("payload"))
	r.Header.Set("Authorization", "Bearer token")
	r.Header.Set("X-Mock-Project", "demo")
	request := engine.Request{Method: "POST", Path: "/items", Query: url.Values{"q": {"yes"}}, Headers: r.Header, RawBody: []byte("payload")}
	w := httptest.NewRecorder()
	forwardRequest(w, r, request, engine.Scenario{ForwardURL: upstream.URL + "/base", ResponseInterceptorEnabled: true, ResponseInterceptor: "response.body.ok = true;"})
	if w.Code != 200 || w.Body.String() != `{"ok":true}` {
		t.Fatalf("incorrect response: %d %s", w.Code, w.Body.String())
	}
}

func TestURLContext(t *testing.T) {
	r := httptest.NewRequest("GET", "/mockman-mock/project/feature/items", nil)
	r.Header.Set("X-Mock-Project", "ignored")
	project, env, session, err := Context(r)
	if err != nil || project != "project" || env != "development" || session != "default" {
		t.Fatalf("invalid URL context: %s %s %s %v", project, env, session, err)
	}
	for _, path := range []string{"/mockman-mock/project", "/mockman-mock/project/feature", "/mockman-mock/bad!/feature/items"} {
		if _, _, _, err := Context(httptest.NewRequest("GET", path, nil)); err == nil {
			t.Errorf("accepted invalid URL %s", path)
		}
	}
}

func TestSessionQueryContext(t *testing.T) {
	for _, tc := range []struct {
		query, header, expected string
		invalid                 bool
	}{
		{"?mockmanSession=development", "", "development", false},
		{"?q=yes&mockmanSession=isolated", "legacy", "isolated", false},
		{"", "legacy", "legacy", false},
		{"?mockmanSession=", "legacy", "legacy", false},
		{"", "", "default", false},
		{"?mockmanSession=bad%2Fsession", "", "", true},
	} {
		t.Run(tc.query+"/"+tc.header, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/mockman-mock/project/feature/xyz"+tc.query, nil)
			r.Header.Set("X-Mock-Session", tc.header)
			project, env, session, err := Context(r)
			if tc.invalid {
				if err == nil {
					t.Fatal("invalid session accepted")
				}
				return
			}
			if err != nil || project != "project" || env != "development" || session != tc.expected {
				t.Fatalf("unexpected context: %s %s %s %v", project, env, session, err)
			}
		})
	}
}
