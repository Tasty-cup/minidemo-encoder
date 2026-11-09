package demomanager

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// RecFileProtection describes only the .rec files in a single replay preset.
// JSON and other parser outputs are unaffected by this setting.
type RecFileProtection struct {
	Total    int `json:"total"`
	ReadOnly int `json:"read_only"`
}

type recFileAccess struct {
	path     string
	mode     os.FileMode
	readOnly bool
}

// listRecFiles validates the existing replay structure before returning any
// paths that could be mutated. WalkDir never follows symlinks.
func listRecFiles(root string) ([]recFileAccess, error) {
	info, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("REC 预设不是普通目录：%s", root)
	}
	var files []recFileAccess
	err = filepath.WalkDir(root, func(path string, item fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		if item.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("REC 目录中包含链接，已停止操作：%s", path)
		}
		if item.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(item.Name()), ".rec") {
			return nil
		}
		if !item.Type().IsRegular() {
			return fmt.Errorf("REC 不是普通文件：%s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 3 || !validReplayRoundDir(parts[0]) ||
			(!strings.EqualFold(parts[1], "CT") && !strings.EqualFold(parts[1], "T")) {
			return fmt.Errorf("REC 路径格式不正确：%s", rel)
		}
		if err := checkRecHeader(path); err != nil {
			return fmt.Errorf("REC 文件头错误 %s：%w", rel, err)
		}
		meta, err := item.Info()
		if err != nil {
			return err
		}
		if len(files) >= 10000 {
			return errors.New("单个回放的 REC 文件超过 10000 个，已停止操作")
		}
		files = append(files, recFileAccess{
			path: path, mode: meta.Mode().Perm(), readOnly: meta.Mode().Perm()&0222 == 0,
		})
		return nil
	})
	return files, err
}

func InspectRecFiles(root string) (RecFileProtection, error) {
	files, err := listRecFiles(root)
	if err != nil {
		return RecFileProtection{}, err
	}
	state := RecFileProtection{Total: len(files)}
	for _, f := range files {
		if f.readOnly {
			state.ReadOnly++
		}
	}
	return state, nil
}

// SetRecFilesReadOnly applies an attribute-only transaction across the supplied
// known replay roots. Preflight everything and roll changes back on a failure.
func SetRecFilesReadOnly(roots []string, readOnly bool) (RecFileProtection, int, error) {
	var files []recFileAccess
	for _, root := range roots {
		batch, err := listRecFiles(root)
		if err != nil {
			return RecFileProtection{}, 0, err
		}
		if len(files)+len(batch) > 50000 {
			return RecFileProtection{}, 0, errors.New("本次 REC 文件超过 50000 个，已停止操作")
		}
		files = append(files, batch...)
	}
	if len(files) == 0 {
		return RecFileProtection{}, 0, errors.New("所选目录中没有可保护的 REC 文件")
	}
	var changed []recFileAccess
	rollback := func(cause error) (RecFileProtection, int, error) {
		var failures []string
		for i := len(changed) - 1; i >= 0; i-- {
			if err := os.Chmod(changed[i].path, changed[i].mode); err != nil {
				failures = append(failures, changed[i].path)
			}
		}
		if len(failures) > 0 {
			return RecFileProtection{}, len(changed), fmt.Errorf("%w；部分文件恢复失败：%s", cause, strings.Join(failures, "、"))
		}
		return RecFileProtection{}, 0, cause
	}
	for _, file := range files {
		if file.readOnly == readOnly {
			continue
		}
		// Re-check the file immediately before modifying an attribute.
		now, err := os.Lstat(file.path)
		if err != nil {
			return rollback(err)
		}
		if !now.Mode().IsRegular() || now.Mode()&os.ModeSymlink != 0 {
			return rollback(fmt.Errorf("REC 文件在操作过程中被替换：%s", file.path))
		}
		mode := now.Mode().Perm()
		if readOnly {
			mode &^= 0222
		} else {
			mode |= 0200
		}
		if err := os.Chmod(file.path, mode); err != nil {
			return rollback(fmt.Errorf("设置 REC 文件属性失败 %s：%w", file.path, err))
		}
		changed = append(changed, file)
		after, err := os.Stat(file.path)
		if err != nil || (after.Mode().Perm()&0222 == 0) != readOnly {
			return rollback(fmt.Errorf("REC 文件属性校验失败：%s：%v", file.path, err))
		}
	}
	result := RecFileProtection{Total: len(files)}
	if readOnly {
		result.ReadOnly = len(files)
	}
	return result, len(changed), nil
}

// removeOwnedReplayTree removes files only under an already verified staging or
// renamed-to-trash directory. Read-only REC files cannot be deleted on Windows
// until the read-only attribute has been cleared.
func removeOwnedReplayTree(dir string) error {
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, os.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 || entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && info.Mode().Perm()&0200 == 0 {
			return os.Chmod(path, info.Mode().Perm()|0200)
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}
