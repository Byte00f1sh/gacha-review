package bench

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

func (a *App) Reveal(id int64) error {
	img, err := a.DB.GetImage(id)
	if err != nil {
		return err
	}
	resolved, err := a.resolvePath(img)
	if err != nil {
		return ue(400, "原文件不在，没法定位。")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", "/select,", resolved)
	case "darwin":
		cmd = exec.Command("open", "-R", resolved)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(resolved))
	}
	if err := cmd.Start(); err != nil {
		return ue(400, "没法打开文件管理器。")
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
