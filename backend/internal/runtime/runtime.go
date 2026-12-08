// Created by Sandesh
package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mockman/internal/engine"
	"mockman/internal/storage"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

const MaxRequestBytes = 1 << 20

func Context(r *http.Request) (project, env, session string, err error) {
	if strings.HasPrefix(r.URL.Path, "/mockman-mock/") {
		parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/mockman-mock/"), "/", 3)
		if len(parts) != 3 || !engine.ValidID(parts[0]) || !engine.ValidID(parts[1]) {
			return "", "", "", errors.New("invalid mock URL")
		}
		r = r.Clone(r.Context())
		r.Header.Set("X-Mock-Project", parts[0])
		r.Header.Set("X-Mock-Feature", parts[1])
	}
	project = r.Header.Get("X-Mock-Project")
	if project == "" {
		project = "demo"
	}
	env = r.Header.Get("X-Mock-Environment")
	if env == "" {
		env = "development"
	}
	session = r.URL.Query().Get("mockmanSession")
	if session == "" {
		session = r.Header.Get("X-Mock-Session")
	}
	if session == "" {
		session = "default"
	}
	for _, s := range []string{project, env, session} {
		if !engine.ValidID(s) {
			err = errors.New("context identifiers must match [a-zA-Z0-9][a-zA-Z0-9_-]{0,63}")
			return
		}
	}
	if s := r.Header.Get("X-Mock-Scenario"); s != "" && !engine.ValidID(s) {
		err = errors.New("invalid scenario identifier")
	}
	if feature := r.Header.Get("X-Mock-Feature"); feature != "" && !engine.ValidID(feature) {
		err = errors.New("invalid feature identifier")
	}
	return
}
func Wait(ctx context.Context, ms int) bool {
	if ms == 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
func Handler(store *storage.Store, publicBases ...string) http.Handler {
	publicBase := ""
	if len(publicBases) > 0 {
		publicBase = strings.TrimRight(publicBases[0], "/")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveMockRequest(w, r, store, publicBase) })
}

func serveMockRequest(w http.ResponseWriter, r *http.Request, store *storage.Store, publicBase string) {
	project, environment, session, err := Context(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	body, raw, err := readRequestBody(w, r)
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	path, rawPath, feature := r.URL.Path, r.URL.EscapedPath(), r.Header.Get("X-Mock-Feature")
	if strings.HasPrefix(path, "/mockman-mock/") {
		parts := strings.SplitN(strings.TrimPrefix(path, "/mockman-mock/"), "/", 3)
		feature, path = parts[1], "/"+parts[2]
		// Consume the routing prefix by decoded bytes, retaining escapes in
		// the API path even if routing separators themselves were encoded.
		prefixBytes := len(r.URL.Path) - len(path) + 1
		offset := 0
		for consumed := 0; consumed < prefixBytes; consumed++ {
			if rawPath[offset] == '%' {
				offset += 3
			} else {
				offset++
			}
		}
		rawPath = "/" + rawPath[offset:]
	}
	query := r.URL.Query()
	query.Del("mockmanSession")
	request := engine.Request{URLRouting: strings.HasPrefix(r.URL.Path, "/mockman-mock/"), Method: r.Method, Path: path, RawPath: rawPath, Scenario: r.Header.Get("X-Mock-Scenario"), Feature: feature, Query: query, Headers: r.Header, Body: body, RawBody: raw}
	request.Context = originalRequestContext(r, publicBase, project, feature, path, session)
	plan, err := allocateResponse(r.Context(), store, project, environment, session, request)
	if err != nil {
		if request.URLRouting && (errors.Is(err, engine.ErrNoMatch) || errors.Is(err, storage.ErrContext)) {
			settings, loadErr := store.Forwarding(r.Context())
			if loadErr != nil {
				writeMatchFailure(w, loadErr)
				return
			}
			if settings.SelectedURL != "" {
				forwardRequest(w, r, request, engine.Scenario{ForwardURL: settings.SelectedURL})
				return
			}
		}
		writeMatchFailure(w, err)
		return
	}
	scenario := plan.Match.Scenario
	if plan.InterceptedRequest != nil {
		request = *plan.InterceptedRequest
	} else if scenario.RequestInterceptorEnabled {
		request, err = engine.InterceptRequest(scenario.RequestInterceptor, request, plan.Match.Endpoint.Responses...)
		if err != nil {
			fail(w, 502, err)
			return
		}
	}
	if scenario.MockingDisabled {
		if scenario.ForwardURL == "" || plan.Common {
			settings, err := store.Forwarding(r.Context())
			if err != nil {
				writeMatchFailure(w, err)
				return
			}
			scenario.ForwardURL = settings.SelectedURL
		}
		if scenario.ForwardURL == "" {
			fail(w, http.StatusBadGateway, errors.New("select an upstream forwarding server"))
			return
		}
		forwardRequest(w, r, request, scenario, plan.Match.Endpoint.Responses...)
		return
	}

	if scenario.ResponseInterceptorEnabled {
		plan.Response, err = engine.InterceptResponse(scenario.ResponseInterceptor, request, plan.Response, plan.Match.Endpoint.Responses...)
		if err != nil {
			fail(w, 502, err)
			return
		}
	}
	writeMockResponse(w, r, plan)
}

func readRequestBody(w http.ResponseWriter, r *http.Request) (any, []byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, nil, errors.New("request body exceeds 1 MiB")
	}
	if len(raw) == 0 {
		return nil, raw, nil
	}
	var body any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&body); err != nil || !json.Valid(raw) {
		return nil, raw, nil
	}
	return body, raw, nil
}

func allocateResponse(parent context.Context, store *storage.Store, project, environment, session string, request engine.Request) (engine.Plan, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	return store.Match(ctx, project, environment, session, request)
}

func writeMatchFailure(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, engine.ErrNoMatch) || errors.Is(err, storage.ErrContext) {
		status = http.StatusNotFound
	} else if errors.Is(err, engine.ErrAmbiguousFeature) || errors.Is(err, engine.ErrAmbiguousRoute) {
		status = http.StatusConflict
	} else if errors.Is(err, storage.ErrCapacity) {
		status = http.StatusServiceUnavailable
	} else if errors.Is(err, engine.ErrFlowExecution) {
		status = http.StatusBadGateway
		slog.Error("mock flow execution failed", "error", err)
		err = errors.New("mock flow execution failed")
	} else if errors.Is(err, engine.ErrScriptExecution) {
		status = http.StatusBadGateway
		slog.Error("mock JavaScript scenario failed", "error", err)
		err = errors.New("mock JavaScript scenario failed")
	} else {
		slog.Error("mock allocation failed", "error", err)
		err = errors.New("mock storage unavailable")
	}
	fail(w, status, err)
}

func writeMockResponse(w http.ResponseWriter, r *http.Request, plan engine.Plan) {
	if !Wait(r.Context(), plan.Response.DelayMS) {
		return
	}
	for name, value := range plan.Response.Headers {
		w.Header().Set(name, value)
	}
	w.WriteHeader(plan.Response.Status)
	if responseHasBody(r.Method, plan.Response.Status) {
		body := plan.Response.Body
		mediaType, _, _ := mime.ParseMediaType(w.Header().Get("Content-Type"))
		if mediaType == "text/html" {
			var html string
			if json.Unmarshal(body, &html) == nil {
				body = []byte(html)
			}
		}
		_, _ = w.Write(body)
	}
}

func responseHasBody(method string, status int) bool {
	return method != "HEAD" && status != http.StatusNoContent && status != http.StatusResetContent && status != http.StatusNotModified
}

func fail(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func forwardRequest(w http.ResponseWriter, r *http.Request, request engine.Request, scenario engine.Scenario, responses ...engine.Response) {
	target, parseErr := url.Parse(scenario.ForwardURL)
	if parseErr != nil || target.Host == "" {
		fail(w, 502, errors.New("invalid forwarding destination"))
		return
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	forwarded := r.Clone(ctx)
	forwarded.URL.Path, forwarded.URL.RawPath, forwarded.URL.RawQuery = request.Path, request.RawPath, request.Query.Encode()
	forwarded.Method, forwarded.Header = request.Method, request.Headers.Clone()
	forwarded.Host = target.Host
	forwarded.Body = io.NopCloser(bytes.NewReader(request.RawBody))
	forwarded.ContentLength = int64(len(request.RawBody))
	for key := range forwarded.Header {
		if strings.HasPrefix(strings.ToLower(key), "x-mock-") {
			forwarded.Header.Del(key)
		}
	}
	if scenario.ResponseInterceptorEnabled {
		// Let Transport negotiate/decode gzip so scripts receive JSON, not bytes.
		forwarded.Header.Del("Accept-Encoding")
		proxy.ModifyResponse = func(upstream *http.Response) error {
			raw, err := io.ReadAll(io.LimitReader(upstream.Body, MaxRequestBytes+1))
			upstream.Body.Close()
			if err != nil {
				return err
			}
			if len(raw) > MaxRequestBytes {
				return fmt.Errorf("upstream response exceeds 1 MiB")
			}
			headers := map[string]string{}
			for key := range upstream.Header {
				switch http.CanonicalHeaderKey(key) {
				case "Content-Length", "Transfer-Encoding", "Connection", "Trailer", "Upgrade", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization":
					continue
				}
				headers[key] = upstream.Header.Get(key)
			}
			result, err := engine.InterceptResponse(scenario.ResponseInterceptor, request, engine.Response{Status: upstream.StatusCode, Headers: headers, Body: raw}, responses...)
			if err != nil {
				return err
			}
			upstream.StatusCode = result.Status
			originalHeaders := upstream.Header
			upstream.Header = make(http.Header)
			for key, value := range result.Headers {
				// A scalar script header represents the first value. Preserve
				// untouched multi-value headers, notably Set-Cookie.
				if originalHeaders.Get(key) == value && len(originalHeaders.Values(key)) > 0 {
					upstream.Header[http.CanonicalHeaderKey(key)] = append([]string(nil), originalHeaders.Values(key)...)
				} else {
					upstream.Header.Set(key, value)
				}
			}
			if !responseHasBody(request.Method, result.Status) {
				result.Body = nil
			}
			upstream.Header.Del("Content-Length")
			upstream.ContentLength = int64(len(result.Body))
			upstream.Body = io.NopCloser(bytes.NewReader(result.Body))
			return nil
		}
	}
	proxy.ServeHTTP(w, forwarded)
	return
}

// publicBase is configured by the operator, not inferred from untrusted
// forwarded headers. It includes any external prefix stripped by the proxy.
func originalRequestContext(r *http.Request, publicBase, project, feature, path, session string) *engine.RequestContext {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	origin := scheme + "://" + r.Host
	base := strings.TrimRight(publicBase, "/")
	if base == "" {
		base = origin
	}
	return &engine.RequestContext{
		ProjectID: project, FeatureID: feature, Session: session, APIPath: path,
		OriginalURL: base + r.URL.RequestURI(),
		MockmanURI:  base + "/mockman-mock/" + project + "/" + feature + "/",
	}
}
