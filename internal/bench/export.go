package bench

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// This file is the only place that creates files outside the app data
// directory. It creates an empty project folder on 新建项目, and it copies
// bytes into that folder when the user exports. It never moves or rewrites
// a source file. os.Remove runs only for an incomplete file this process
// just created with O_EXCL; a name that already existed is left untouched.

const exportBatchLimit = 8000

type ExportItem struct {
	ID       int64  `json:"id"`
	Filename string `json:"filename"`
	Dest     string `json:"dest,omitempty"`
	Action   string `json:"action"`
	Detail   string `json:"detail,omitempty"`
}

type ExportResult struct {
	ProjectID       int64        `json:"project_id"`
	DestDir         string       `json:"dest_dir"`
	Copied          int          `json:"copied"`
	Renamed         int          `json:"renamed"`
	SkippedSame     int          `json:"skipped_same"`
	SkippedExported int          `json:"skipped_exported"`
	Failed          int          `json:"failed"`
	Items           []ExportItem `json:"items"`
}

var errDestExists = errors.New("dest exists")

func ensureProjectDir(path string) error {
	fi, err := os.Stat(path)
	if err == nil {
		if !fi.IsDir() {
			return ue(400, "这不是文件夹")
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return ue(400, "无法读取这个文件夹")
	}
	parent := filepath.Dir(path)
	pfi, err := os.Stat(parent)
	if err != nil || !pfi.IsDir() {
		return ue(400, "上一级文件夹不存在，没有创建项目目录。")
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		return ue(400, "无法创建项目目录")
	}
	return nil
}

func removeEmptyDir(path string) {
	_ = os.Remove(path)
}

func placeCopy(src, dir, filename string) (action, dest string, err error) {
	base := filepath.Base(filename)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 1; n <= 999; n++ {
		name := base
		if n > 1 {
			name = stem + " (" + itoa(n) + ")" + ext
		}
		dest, err = joinInside(dir, name)
		if err != nil {
			return "", "", ue(400, "文件名无法安全地放进项目目录")
		}
		_, statErr := os.Lstat(dest)
		if statErr == nil {
			same, cmpErr := sameContent(src, dest)
			if cmpErr != nil {
				return "", "", cmpErr
			}
			if same {
				return "skipped_same", dest, nil
			}
			continue
		}
		if !os.IsNotExist(statErr) {
			return "", "", statErr
		}
		if err := copyExclusive(src, dest); err != nil {
			if errors.Is(err, errDestExists) {
				continue
			}
			return "", "", err
		}
		if n == 1 {
			return "copied", dest, nil
		}
		return "renamed", dest, nil
	}
	return "", "", ue(400, "同名文件太多，没有安全的位置可以复制")
}

func joinInside(dir, name string) (string, error) {
	name = filepath.Base(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return "", errors.New("bad name")
	}
	full := filepath.Join(dir, name)
	rel, err := filepath.Rel(dir, full)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("escape")
	}
	return full, nil
}

func sameContent(a, b string) (bool, error) {
	ia, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	if !ia.Mode().IsRegular() || !ib.Mode().IsRegular() || ia.Size() != ib.Size() {
		return false, nil
	}
	ha, err := sha256File(a)
	if err != nil {
		return false, err
	}
	hb, err := sha256File(b)
	if err != nil {
		return false, err
	}
	return ha == hb, nil
}

func sha256File(path string) ([32]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return [32]byte{}, err
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func copyExclusive(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return errDestExists
		}
		return err
	}
	_, copyErr := io.Copy(out, in)
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(dst)
		if copyErr != nil {
			return copyErr
		}
		if syncErr != nil {
			return syncErr
		}
		return closeErr
	}
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
