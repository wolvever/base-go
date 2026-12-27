package workflow

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"
)

type entry struct {
	Checksum string          `json:"checksum,omitempty"`
	Kind     string          `json:"type"`
	Name     string          `json:"name,omitempty"`
	Version  int             `json:"version,omitempty"`
	Token    string          `json:"clientToken,omitempty"`
	Digest   string          `json:"digest,omitempty"`
	Time     int64           `json:"time,omitempty"`
	Result   json.RawMessage `json:"result,omitempty"`
}

func openJournal(dir, token string, resume bool) (*os.File, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := journalPath(dir, token)
	flag := os.O_RDWR
	if !resume {
		flag |= os.O_CREATE
	}
	f, err := os.OpenFile(path, flag, 0600)
	if err != nil {
		return nil, err
	}
	if err = lock(f); err != nil {
		f.Close()
		return nil, err
	}
	// A concurrent cleaner may have unlinked the file before we acquired its lock.
	info, err := f.Stat()
	if err == nil {
		var current os.FileInfo
		current, err = os.Lstat(path)
		if err == nil && !os.SameFile(info, current) {
			err = ErrBusy
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (w *run) load(start entry, opts Options) (json.RawMessage, error) {
	r := bufio.NewReader(w.file)
	var offset int64
	var done json.RawMessage
	var created int64
	for {
		b, err := r.ReadBytes('\n')
		if err == io.EOF {
			if len(b) > 0 {
				if err = w.file.Truncate(offset); err != nil {
					return nil, err
				}
				if _, err = w.file.Seek(offset, io.SeekStart); err != nil {
					return nil, err
				}
			}
			break
		}
		if err != nil {
			return nil, err
		}
		var e entry
		if done != nil || json.Unmarshal(b, &e) != nil || e.Checksum != w.checksum(e) {
			return nil, ErrHistory
		}
		w.last = e.Checksum
		if offset == 0 {
			if e.Kind != "start" || e.Time == 0 {
				return nil, ErrHistory
			}
			if e.Token != start.Token || e.Name != start.Name || e.Version != start.Version || e.Digest != start.Digest {
				return nil, ErrMismatch
			}
			created = e.Time
		} else if e.Result == nil {
			return nil, ErrHistory
		} else if e.Kind == "complete" {
			done = e.Result
		} else if e.Kind == "step" && e.Name != "" {
			w.steps = append(w.steps, e)
		} else {
			return nil, ErrHistory
		}
		offset += int64(len(b))
	}
	if offset == 0 {
		if opts.Resume {
			return nil, ErrHistory
		}
		return nil, w.append(start)
	}
	if done == nil && time.Since(time.Unix(created, 0)) >= opts.MaxAge {
		return nil, ErrExpired
	}
	return done, nil
}

func (w *run) save(kind, name string, out any) error {
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return w.append(entry{Kind: kind, Name: name, Result: b})
}

// Chaining detects changed or missing records, including otherwise valid JSON.
func (w *run) checksum(e entry) string {
	e.Checksum = ""
	data, _ := json.Marshal(e) // The result was marshalled or decoded before this call.
	h := sha256.New()
	h.Write([]byte(w.last))
	h.Write(data)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (w *run) append(e entry) error {
	e.Checksum = w.checksum(e)
	w.last = e.Checksum
	if err := json.NewEncoder(w.file).Encode(e); err != nil {
		return err
	}
	return w.file.Sync()
}
