package bench

import (
	"errors"
	"log"
	"os"
	"syscall"
)

func explainPath(p string, err error) error {
	if err == nil {
		return nil
	}
	log.Printf("path %s: %v", p, err)
	return ue(400, pathMessage(p, err))
}

var errNotDir = errors.New("not a directory")

func pathMessage(p string, err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errNotDir) {
		return "这不是文件夹"
	}
	if symlinkProblem(p, err) {
		return "这个路径里的快捷方式无法解析"
	}
	if os.IsNotExist(err) {
		return "找不到这个文件夹"
	}
	if os.IsPermission(err) {
		return "没有权限打开这个文件夹"
	}
	return "读取这个文件夹时出错"
}

func symlinkProblem(p string, err error) bool {
	if errors.Is(err, syscall.ELOOP) {
		return true
	}
	fi, lerr := os.Lstat(p)
	if lerr != nil {
		return false
	}
	return fi.Mode()&os.ModeSymlink != 0
}
