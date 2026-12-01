package admin

import (
	"mockman/internal/storage"
	"net/http"
)

func (s Server) getForwarding(w http.ResponseWriter, r *http.Request) {
	settings, err := s.Store.Forwarding(r.Context())
	if err != nil {
		s.storageFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}
func (s Server) putForwarding(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CommonProjectID *string `json:"commonProjectId"`
		SelectedURL     *string `json:"selectedUrl"`
	}
	if err := decodeJSONLimit(w, r, &input, 4096); err != nil {
		writeDecodeError(w, err)
		return
	}
	if input.SelectedURL != nil && !storage.ValidForwardServer(*input.SelectedURL) {
		writeErrorMessage(w, http.StatusUnprocessableEntity, "enter an absolute HTTP or HTTPS server URL without credentials or a fragment")
		return
	}
	if input.CommonProjectID != nil {
		if err := s.Store.SetCommonProject(r.Context(), *input.CommonProjectID); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err)
			return
		}
	}
	if input.SelectedURL != nil {
		if err := s.Store.SetForwarding(r.Context(), *input.SelectedURL); err != nil {
			s.storageFailure(w, err)
			return
		}
	}
	s.getForwarding(w, r)
}
