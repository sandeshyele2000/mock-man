package engine

import (
	"net/http"
	"net/url"
	"testing"
)

func TestInterceptors(t *testing.T) {
	request := Request{Method: "POST", Path: "/items", Headers: http.Header{}, Query: url.Values{}, Body: map[string]any{"name": "old"}}
	changed, err := InterceptRequest("request.body.name = 'new'; request.headers['X-Test'] = ['yes'];", request)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Body.(map[string]any)["name"] != "new" || changed.Headers.Get("X-Test") != "yes" {
		t.Fatalf("request not intercepted: %+v", changed)
	}
	response, err := InterceptResponse("response.status = 201; response.body.ok = true;", changed, Response{Status: 200, Body: []byte(`{"ok":false}`), Headers: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != 201 || string(response.Body) != `{"ok":true}` {
		t.Fatalf("response not intercepted: %+v", response)
	}
	if _, err = InterceptRequest("while(true){}", request); err == nil {
		t.Fatal("unbounded interceptor accepted")
	}
}

func TestInterceptorResponseLookupAndReturn(t *testing.T) {
	saved := Response{ID: "saved", Name: "Saved", Status: 202, Headers: map[string]string{"X-Saved": "yes"}, Body: []byte(`{"count":1}`), DelayMS: 4}
	result, err := InterceptResponse("const saved = getResponseById('saved'); saved.body.count++; saved.headers['X-Edited'] = 'yes'; return saved;", Request{}, Response{Status: 200, Body: []byte(`{}`), Headers: map[string]string{}}, saved)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != 202 || result.DelayMS != 4 || result.Headers["X-Edited"] != "yes" || string(result.Body) != `{"count":2}` {
		t.Fatalf("incomplete returned response: %+v", result)
	}
	if string(saved.Body) != `{"count":1}` || saved.Headers["X-Edited"] != "" {
		t.Fatal("lookup mutated saved response")
	}
	if _, err := InterceptResponse("return getResponseById('missing');", Request{}, result, saved); err == nil {
		t.Fatal("unknown response accepted")
	}
	request, err := InterceptRequest("const saved = getResponseById('saved'); return {...request, body:saved.body};", Request{Method: "POST"}, saved)
	if err != nil || string(request.RawBody) != `{"count":1}` {
		t.Fatalf("request lookup failed: %+v %v", request, err)
	}
}

func TestCustomBehaviorFullResponse(t *testing.T) {
	saved := Response{ID: "saved", Name: "Saved", Status: 200, Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"count":1}`), DelayMS: 2}
	match := Match{Endpoint: Endpoint{Responses: []Response{saved}}, Scenario: Scenario{ID: "custom", ResponseIDs: []string{"saved"}, Code: "const response = getResponseById('saved'); response.body.count = 9; response.status = 201; return response;"}}
	plan, err := ResolveJavaScript(match, 1, Request{}, "default", "development")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Response.Status != 201 || plan.Response.DelayMS != 2 || string(plan.Response.Body) != `{"count":9}` {
		t.Fatalf("incomplete custom response: %+v", plan.Response)
	}
	match.Scenario.Code = "return {response:getResponseById('saved')};"
	if _, err = ResolveJavaScript(match, 1, Request{}, "default", "development"); err != nil {
		t.Fatal(err)
	}
	match.Scenario.Code = "return {responseId:'saved'};"
	if _, err = ResolveJavaScript(match, 1, Request{}, "default", "development"); err != nil {
		t.Fatal(err)
	}
}

func TestRequestContextIsImmutable(t *testing.T) {
	ctx := &RequestContext{ProjectID: "projectA", FeatureID: "featureB", MockmanURI: "http://mock.test/mockman-mock/projectA/featureB/", APIPath: "/sso/auth", Session: "isolated"}
	request := Request{Context: ctx}
	response := Response{Status: 200, Headers: map[string]string{}, Body: []byte(`{"login_uri":"original"}`)}
	result, err := InterceptResponse("return {...response, body:{...response.body, login_uri:requestContext.mockmanUri}};", request, response)
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Body) != `{"login_uri":"http://mock.test/mockman-mock/projectA/featureB/"}` {
		t.Fatalf("wrong context: %s", result.Body)
	}
	if _, err = InterceptResponse("requestContext.projectId = 'other';", request, response); err == nil {
		t.Fatal("mutable requestContext")
	}
	if ctx.ProjectID != "projectA" {
		t.Fatal("original context changed")
	}
	match := Match{Endpoint: Endpoint{}, Scenario: Scenario{ID: "js", Code: "return {status:200, headers:{}, body:{project:requestContext.projectId}};"}}
	plan, err := ResolveJavaScript(match, 1, request, "isolated", "development")
	if err != nil || string(plan.Response.Body) != `{"project":"projectA"}` {
		t.Fatalf("custom behavior context: %s %v", plan.Response.Body, err)
	}
}

func TestRequestInterceptorEncodedPath(t *testing.T) {
	original := Request{Method: "GET", Path: "/files/a/b", RawPath: "/files/a%2Fb"}
	preserved, err := InterceptRequest("return request;", original)
	if err != nil || preserved.RawPath != original.RawPath {
		t.Fatalf("raw path lost: %+v %v", preserved, err)
	}
	changed, err := InterceptRequest("request.path = '/other'; return request;", original)
	if err != nil || changed.RawPath != "" || changed.Path != "/other" {
		t.Fatalf("stale raw path retained: %+v %v", changed, err)
	}
}
