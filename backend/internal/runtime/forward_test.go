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

func TestResponseInterceptorPreservesCookies(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "session=abc; Path=/")
		w.Header().Add("Set-Cookie", "csrf=def; Path=/")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()
	for _, code := range []string{"return response;", "response.body.ok = false; return response;"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/mockman-mock/p/f/auth", nil)
		forwardRequest(w, r, engine.Request{Method: "GET", Path: "/auth", Headers: r.Header}, engine.Scenario{ForwardURL: upstream.URL, ResponseInterceptorEnabled: true, ResponseInterceptor: code})
		if w.Code != 200 || len(w.Result().Cookies()) != 2 {
			t.Fatalf("cookies lost: status=%d cookies=%v", w.Code, w.Header().Values("Set-Cookie"))
		}
	}
}
func TestResponseInterceptorPreservesEmptyResponses(t *testing.T) {
	for _, tc := range []struct {
		method string
		status int
	}{{"GET", 204}, {"GET", 304}, {"HEAD", 200}} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status) }))
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, "/mockman-mock/p/f/items", nil)
		forwardRequest(w, r, engine.Request{Method: tc.method, Path: "/items", Headers: r.Header}, engine.Scenario{ForwardURL: upstream.URL, ResponseInterceptorEnabled: true, ResponseInterceptor: "return response;"})
		upstream.Close()
		if w.Code != tc.status || w.Body.Len() != 0 {
			t.Errorf("%s %d became %d: %s", tc.method, tc.status, w.Code, w.Body)
		}
	}
}
func TestForwardRequestPreservesEncodedPath(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.URL.EscapedPath())) }))
	defer upstream.Close()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/mockman-mock/p/f/files/a%2Fb", nil)
	forwardRequest(w, r, engine.Request{Method: "GET", Path: "/files/a/b", RawPath: "/files/a%2Fb", Headers: r.Header}, engine.Scenario{ForwardURL: upstream.URL})
	if w.Body.String() != "/files/a%2Fb" {
		t.Fatalf("encoded path changed: %s", w.Body)
	}
}
func TestPublicRequestContext(t *testing.T) {
	r := httptest.NewRequest("GET", "http://backend:9091/mockman-mock/p/f/sso/auth?q=1", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "untrusted.example")
	ctx := originalRequestContext(r, "https://public.example/proxy/", "p", "f", "/sso/auth", "session")
	if ctx.MockmanURI != "https://public.example/proxy/mockman-mock/p/f/" || ctx.OriginalURL != "https://public.example/proxy/mockman-mock/p/f/sso/auth?q=1" {
		t.Fatalf("wrong public context: %+v", ctx)
	}
	local := originalRequestContext(r, "", "p", "f", "/sso/auth", "session")
	if local.MockmanURI != "http://backend:9091/mockman-mock/p/f/" {
		t.Fatalf("untrusted headers used: %+v", local)
	}
}
