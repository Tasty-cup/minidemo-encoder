package gui

import (
	"net/http"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// replayPlan returns only read-only, validated targets for a selected library
// Demo. It cannot be used to inspect arbitrary paths outside the library.
func (s *Service) replayPlan(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	if r.URL.Query().Get("path") == "" {
		writeError(w, http.StatusBadRequest, "请先选择 Demo")
		return
	}
	mode := parser.PlaybackMode(r.URL.Query().Get("mode"))
	if mode == "" {
		mode = parser.ModeAll
	}
	if mode != parser.ModeAll && mode != parser.ModeFull && mode != parser.ModePreGame {
		writeError(w, http.StatusBadRequest, "无效回放模式")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, err := s.chosenItem("library", r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	plan, err := s.config.PlanReplay(item.Path, mode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
