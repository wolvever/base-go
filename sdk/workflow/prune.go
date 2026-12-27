package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func journalPath(dir, token string) string {
	return filepath.Join(dir, fmt.Sprintf("%x.jsonl", sha256.Sum256([]byte(token))))
}

// Exists lets clients find journals saved under a previous storage location.
func Exists(dir, token string) (bool, error) {
	_, err := os.Stat(journalPath(dir, token))
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// Prune removes idle journals older than cutoff. Busy or inaccessible files
// are retried on a later pass. The directory must be owned by this client.
func Prune(dir string, cutoff time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, item := range entries {
		name := item.Name()
		if len(name) != 64+len(".jsonl") || name[64:] != ".jsonl" || !item.Type().IsRegular() {
			continue
		}
		if _, err := hex.DecodeString(name[:64]); err != nil {
			continue
		}
		info, err := item.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		pruneFile(filepath.Join(dir, name), cutoff)
	}
}

func pruneFile(path string, cutoff time.Time) {
	f, err := openForPrune(path)
	if err != nil {
		return
	}
	defer f.Close()
	if lock(f) != nil {
		return
	}
	info, err := f.Stat()
	if err != nil || !info.ModTime().Before(cutoff) {
		return
	}
	current, err := os.Lstat(path)
	if err == nil && os.SameFile(info, current) {
		_ = os.Remove(path)
	}
}
