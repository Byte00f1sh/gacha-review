package bench

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strconv"
)

const fingerprintBytes = 64 * 1024

func fileFingerprint(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.CopyN(h, f, fingerprintBytes); err != nil && err != io.EOF {
		return "", err
	}
	return strconv.FormatInt(fi.Size(), 10) + ":" + hex.EncodeToString(h.Sum(nil)), nil
}

func randomRev() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "rev"
	}
	return hex.EncodeToString(b[:])
}
