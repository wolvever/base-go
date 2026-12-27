package workflow

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-8 * 24 * time.Hour)
	for _, p := range []string{journalPath(dir, "expired"), journalPath(dir, "busy"), filepath.Join(dir, "other.jsonl")} {
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	busy, err := openJournal(dir, "busy", true)
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	fresh, err := openJournal(dir, "fresh", false)
	if err != nil {
		t.Fatal(err)
	}
	fresh.Close()
	Prune(dir, time.Now().Add(-7*24*time.Hour))
	for token, want := range map[string]bool{"expired": false, "busy": true, "fresh": true} {
		if ok, err := Exists(dir, token); err != nil || ok != want {
			t.Errorf("%s exists=%v err=%v", token, ok, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "other.jsonl")); err != nil {
		t.Fatal(err)
	}
}
