package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (s *Service) pickDecoder(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if s.Busy() {
		writeError(w, http.StatusConflict, "当前有任务执行")
		return
	}
	path, err := chooseDecoder()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if path != "" {
		if !strings.EqualFold(filepath.Base(path), "csgove.exe") {
			writeError(w, http.StatusBadRequest, "请选择 csgove.exe")
			return
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			writeError(w, http.StatusBadRequest, "解码器文件不可用")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}
