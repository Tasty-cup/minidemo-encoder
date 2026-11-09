//go:build !windows

package gui

import "errors"

func chooseDecoder() (string, error) {
	return "", errors.New("当前系统请直接输入 csgove 路径")
}
