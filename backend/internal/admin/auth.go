package admin

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"mockman/internal/runtime"
	"mockman/internal/storage"
	"mockman/migrations"
)

// The limiter is shared by the server handler, rather than recreated per request.
type authAttempt struct {
	count int
	until time.Time
}
type authLimiter struct {
	mu       sync.Mutex
	attempts map[string]authAttempt
	active   chan struct{}
}

func (l *authLimiter) allow(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for key, item := range l.attempts {
		if now.After(item.until) {
			delete(l.attempts, key)
		}
	}
	item := l.attempts[host]
	if item.count >= 30 || len(l.attempts) >= 10000 {
		return false
	}
	if item.count == 0 {
		item.until = now.Add(15 * time.Minute)
	}
	item.count++
	l.attempts[host] = item
	return true
}
func (s Server) withAuthentication() http.Handler {
	limiter := &authLimiter{attempts: make(map[string]authAttempt), active: make(chan struct{}, 4)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/api/health" && r.Method == http.MethodGet {
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		if r.URL.Path == "/api/auth/login" || r.URL.Path == "/api/auth/register" {
			if r.Method != http.MethodPost {
				writeErrorMessage(w, 405, "method not allowed")
				return
			}
			if !limiter.allow(r) {
				w.Header().Set("Retry-After", "900")
				writeErrorMessage(w, 429, "too many attempts; try again later")
				return
			}
			select {
			case limiter.active <- struct{}{}:
				defer func() { <-limiter.active }()
			default:
				writeErrorMessage(w, 429, "server is busy; try again shortly")
				return
			}
			s.authenticate(w, r)
			return
		}
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer {
			writeErrorMessage(w, 401, "please log in")
			return
		}
		account, err := s.Store.SessionAccount(r.Context(), token)
		if errors.Is(err, storage.ErrCredentials) {
			writeErrorMessage(w, 401, "please log in")
			return
		}
		if err != nil {
			s.storageFailure(w, err)
			return
		}
		switch r.URL.Path {
		case "/api/auth/me":
			if r.Method != http.MethodGet {
				writeErrorMessage(w, 405, "method not allowed")
				return
			}
			writeJSON(w, 200, account)
			return
		case "/api/auth/logout":
			if r.Method != http.MethodPost {
				writeErrorMessage(w, 405, "method not allowed")
				return
			}
			if err := s.Store.Logout(r.Context(), token); err != nil {
				s.storageFailure(w, err)
				return
			}
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		err = s.Store.WithWorkspace(r.Context(), account, func(store *storage.Store) error {
			scoped := s
			scoped.Store, scoped.RequireAuth = store, false
			scoped.Runtime = runtime.Handler(store, strings.TrimRight(s.MockOrigin, "/")+"/w/"+account.ID)
			// Rebuild route bindings against the scoped store; the outer security and
			// authentication checks have already run.
			scoped.routes().ServeHTTP(w, r)
			return nil
		})
		if err != nil {
			s.storageFailure(w, err)
		}
	})
}
func (s Server) authenticate(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSONLimit(w, r, &input, 4096); err != nil {
		writeDecodeError(w, err)
		return
	}
	var account storage.Account
	var token string
	var err error
	status := http.StatusOK
	if r.URL.Path == "/api/auth/register" {
		account, token, err = s.Store.Register(r.Context(), input.Email, input.Password, migrations.Schema)
		status = http.StatusCreated
	} else {
		account, token, err = s.Store.Login(r.Context(), input.Email, input.Password)
	}
	switch {
	case errors.Is(err, storage.ErrCredentials):
		writeError(w, 401, err)
	case errors.Is(err, storage.ErrEmailTaken):
		writeError(w, 409, err)
	case errors.Is(err, storage.ErrInvalid):
		writeError(w, 422, err)
	case err != nil:
		s.storageFailure(w, err)
	default:
		writeJSON(w, status, map[string]any{"user": account, "token": token})
	}
}
