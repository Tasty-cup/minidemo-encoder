package gui

import (
	"net/http"
)

func (s *Service) installed(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, scanErr := s.config.ExistingReplays()
	errorText := ""
	if scanErr != nil {
		errorText = scanErr.Error()
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"replays":      s.config.ManagedReplays(),
		"existing":     existing,
		"scan_error":   errorText,
		"legacy_demos": s.config.ManagedInstalls(),
	})
}
