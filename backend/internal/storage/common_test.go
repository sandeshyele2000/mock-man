package storage_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"mockman/internal/engine"
	mockruntime "mockman/internal/runtime"
)

func TestCommonRulesAndCallerContext(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	cfg, err := s.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := engine.Endpoint{ID: "auth", Name: "Auth", Method: "GET", Path: "/sso/auth", Enabled: true,
		Responses: []engine.Response{{ID: "auth-response", Name: "Auth", Status: 200, Headers: map[string]string{}, Body: json.RawMessage(`{"login_uri":"specific"}`)}},
		Scenarios: []engine.Scenario{{ID: "auth-scenario", Name: "Auth", Behavior: "always", ResponseIDs: []string{"auth-response"}, Exhaustion: "repeat", Conditions: []engine.Condition{}}},
		Active:    map[string]string{"development": "auth-scenario"}}
	cfg.Projects[0].Features[0].Endpoints = append(cfg.Projects[0].Features[0].Endpoints, endpoint)
	common := engine.Project{ID: "common", Name: "Common", Environments: []string{"development"}, Features: []engine.Feature{{ID: "shared-auth", Name: "Shared auth", Endpoints: []engine.Endpoint{endpoint}}}}
	// The common rule is independent of the caller's saved rule.
	encoded, _ := json.Marshal(common)
	common = engine.Project{}
	if err = json.Unmarshal(encoded, &common); err != nil {
		t.Fatal(err)
	}
	shared := &common.Features[0].Endpoints[0].Scenarios[0]
	common.Features[0].Endpoints[0].Responses = []engine.Response{}
	shared.ResponseIDs = []string{}
	shared.MockingDisabled = true
	shared.ResponseInterceptorEnabled = true
	shared.ResponseInterceptor = "response.body.login_uri = requestContext.mockmanUri; response.body.context = requestContext; return response;"
	cfg.Projects = append(cfg.Projects, common)
	if _, err = s.Save(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err = s.SetCommonProject(ctx, "common"); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sso/auth" || r.URL.Query().Get("q") != "yes" || r.URL.Query().Has("mockmanSession") {
			t.Errorf("incorrect upstream path: %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"login_uri":"upstream","kept":true}`))
	}))
	defer upstream.Close()
	if err = s.DB.Exec("UPDATE forwarding_settings SET selected_url = ?", upstream.URL).Error; err != nil {
		t.Fatal(err)
	}
	handler := mockruntime.Handler(s)
	var wg sync.WaitGroup
	for _, route := range []struct{ project, feature, session string }{{"projectA", "featureB", "one"}, {"demo", "agreements", "two"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			base := "http://mock.test/mockman-mock/" + route.project + "/" + route.feature + "/"
			original := base + "sso/auth?q=yes&mockmanSession=" + route.session
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", original, nil))
			var body struct {
				LoginURI string                `json:"login_uri"`
				Kept     bool                  `json:"kept"`
				Context  engine.RequestContext `json:"context"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Errorf("response decode: %s", w.Body)
				return
			}
			if w.Code != 200 || body.LoginURI != base || !body.Kept || body.Context.ProjectID != route.project || body.Context.FeatureID != route.feature || body.Context.OriginalURL != original || body.Context.Session != route.session || body.Context.APIPath != "/sso/auth" {
				t.Errorf("incorrect caller context: %d %+v", w.Code, body)
			}
		}()
	}
	wg.Wait()
	// Disabling a common endpoint restores the caller's configured scenario.
	cfg, err = s.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfg.Projects {
		if cfg.Projects[i].ID == "common" {
			cfg.Projects[i].Features[0].Endpoints[0].Enabled = false
		}
	}
	if _, err = s.Save(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	checkSpecific := func() {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "http://mock.test/mockman-mock/demo/agreements/sso/auth?q=yes", nil))
		if w.Code != 200 || w.Body.String() != `{"login_uri":"specific"}` {
			t.Fatalf("specific rule not restored: %d %s", w.Code, w.Body)
		}
	}
	checkSpecific()
	// Feature toggles also disable common rules without touching endpoint switches.
	cfg, err = s.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfg.Projects {
		if cfg.Projects[i].ID == "common" {
			cfg.Projects[i].Features[0].Endpoints[0].Enabled = true
			cfg.Projects[i].Features[0].MockingDisabled = true
		}
	}
	if _, err = s.Save(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	checkSpecific()
	// Updating fallback must preserve the selected common project.
	if err = s.SetForwarding(ctx, ""); err != nil {
		t.Fatal(err)
	}
	settings, err := s.Forwarding(ctx)
	if err != nil || settings.CommonProjectID != "common" {
		t.Fatalf("common project lost: %+v %v", settings, err)
	}
}
