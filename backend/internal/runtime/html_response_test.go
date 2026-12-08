package runtime

import (
	"encoding/json"
	"mockman/internal/engine"
	"net/http/httptest"
	"testing"
)

func TestMockHTMLResponse(t *testing.T) {
	html := "<!doctype html><html><body><form action=\"./callback\"><button>Sign in</button></form></body></html>"
	encoded, err := json.Marshal(html)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, contentType, method string
		status                    int
		body                      json.RawMessage
		want                      string
	}{
		{"html string", "text/html; charset=utf-8", "GET", 200, encoded, html},
		{"JSON string preserved", "application/json", "GET", 200, encoded, string(encoded)},
		{"HTML object preserved", "text/html", "GET", 200, json.RawMessage(`{"ok":true}`), `{"ok":true}`},
		{"HEAD has no body", "text/html", "HEAD", 200, encoded, ""},
		{"204 has no body", "text/html", "GET", 204, encoded, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(test.method, "/mock-saml/identity", nil)
			writeMockResponse(w, r, engine.Plan{Response: engine.Response{
				Status: test.status, Headers: map[string]string{"Content-Type": test.contentType}, Body: test.body,
			}})
			if w.Code != test.status || w.Body.String() != test.want {
				t.Fatalf("got status %d, body %q; want status %d, body %q", w.Code, w.Body.String(), test.status, test.want)
			}
		})
	}
}
