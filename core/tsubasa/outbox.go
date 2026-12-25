// SPDX-License-Identifier: MPL-2.0
package tsubasa

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

type Batch struct {
	ID      string    `json:"batch_id"`
	Traffic []Traffic `json:"traffic"`
}
type Outbox struct {
	mu      sync.Mutex
	path    string
	pending []Batch
}

func NewOutbox(path string) (*Outbox, error) {
	if path == "" || !filepath.IsAbs(path) {
		return nil, errors.New("absolute traffic state path required")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if fi.Mode().Perm()&0077 != 0 {
		return nil, errors.New("traffic state directory must be private (0700)")
	}
	o := &Outbox{path: path}
	if fi, e := os.Lstat(path); e == nil && (fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm()&0077 != 0) {
		return nil, errors.New("unsafe traffic state file")
	}
	b, err := os.ReadFile(path)
	if err == nil {
		var p []Batch
		if json.Unmarshal(b, &p) != nil {
			return nil, errors.New("invalid pending traffic batch")
		}
		for _, batch := range p {
			if batch.ID == "" || len(batch.Traffic) == 0 {
				return nil, errors.New("invalid pending batch")
			}
		}
		o.pending = p
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return o, nil
}
func syncDir(dir string) error {
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func (o *Outbox) persist(p []Batch) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(o.path), ".tsubasa-batch-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(name, o.path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(o.path))
}

// Flush moves bytes to durable storage before they are removed from memory,
// sends the same batch ID until precisely acknowledged, and never discards
// an unconfirmed batch. A crash may lose bytes not yet snapshotted.
func (o *Outbox) Flush(r *Runtime, send func(Batch) error) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	// First snapshot even if an earlier batch could not be delivered.
	t := r.Snapshot()
	if len(t) > 0 {
		sort.Slice(t, func(i, j int) bool { return t[i].UID < t[j].UID })
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			return err
		}
		batch := Batch{ID: hex.EncodeToString(b[:]), Traffic: t}
		pending := append(append([]Batch(nil), o.pending...), batch)
		if err := o.persist(pending); err != nil {
			return fmt.Errorf("persist traffic: %w", err)
		}
		o.pending = pending
		r.Ack(t)
	}
	for len(o.pending) > 0 {
		if err := send(o.pending[0]); err != nil {
			return err
		}
		remaining := o.pending[1:]
		if err := o.persist(remaining); err != nil {
			return err
		}
		o.pending = remaining
	}
	return nil
}
