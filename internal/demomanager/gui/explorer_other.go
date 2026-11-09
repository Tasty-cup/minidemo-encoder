//go:build !windows

package gui

import "errors"

func openExplorer(path string, selectFile bool) error {
	return errors.New("资源管理器快捷操作仅支持 Windows 版本")
}
