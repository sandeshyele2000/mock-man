package runtime

import (
	"errors"
	"net/http"
	"strings"

	"mockman/internal/storage"
)

// Mock traffic remains public. A workspace ID selects data, never admin access.
// Existing URLs keep using the original workspace after its ownership transfer.
func WorkspaceHandler(store *storage.Store, publicBase string) http.Handler {
	legacy := Handler(store, publicBase)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefixed := strings.HasPrefix(r.URL.Path, "/w/")
		parts := []string{r.Header.Get("X-Mock-Workspace"), strings.TrimPrefix(r.URL.Path, "/")}
		if prefixed {
			parts = strings.SplitN(strings.TrimPrefix(r.URL.Path, "/w/"), "/", 2)
		}
		if !prefixed && parts[0] == "" {
			legacy.ServeHTTP(w, r)
			return
		}
		if len(parts) != 2 {
			fail(w, 404, errors.New("unknown workspace"))
			return
		}
		account, err := store.WorkspaceAccount(r.Context(), parts[0])
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				fail(w, 404, err)
			} else {
				fail(w, 500, errors.New("workspace lookup failed"))
			}
			return
		}
		request := r.Clone(r.Context())
		request.URL.Path = "/" + parts[1]
		if prefixed && r.URL.RawPath != "" {
			prefix := "/w/" + parts[0]
			if !strings.HasPrefix(r.URL.RawPath, prefix+"/") {
				fail(w, 400, errors.New("workspace prefix must not be encoded"))
				return
			}
			request.URL.RawPath = strings.TrimPrefix(r.URL.RawPath, prefix)
		}
		err = store.WithWorkspace(r.Context(), account, func(scoped *storage.Store) error {
			Handler(scoped, strings.TrimRight(publicBase, "/")+"/w/"+account.ID).ServeHTTP(w, request)
			return nil
		})
		if err != nil {
			fail(w, 500, errors.New("workspace unavailable"))
		}
	})
}
