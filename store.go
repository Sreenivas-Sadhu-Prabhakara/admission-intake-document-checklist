package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/admission-intake-document-checklist/internal/admit"
)

// Store keeps the admissions log in memory and on disk in one plain JSON file.
//
// Writes go to a temporary file in the same directory and are then renamed
// over the old one, so a crash, a full disk or a closed laptop leaves the
// previous good file intact rather than half of a new one. Memory changes only
// after the file is saved.
type Store struct {
	mu     sync.RWMutex
	path   string
	ledger *admit.Ledger
}

// OpenStore loads the data file, or starts an empty log if there is not one
// yet. An empty or unreadable file is refused, never opened as a new intake.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, ledger: &admit.Ledger{Events: []admit.Event{}}}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start a new intake", absolute)
	}
	loaded := &admit.Ledger{}
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON (cut off or edited by hand?): put your backup copy in its place: %w", absolute, err)
	}
	if loaded.Events == nil {
		return nil, fmt.Errorf("the data file %s has no \"events\" list: it is not this tool's file, or it is damaged", absolute)
	}
	for i, e := range loaded.Events {
		if e.Seq != i+1 {
			return nil, fmt.Errorf("the data file %s is damaged: entry %d is numbered %d, so entries are missing or out of order", absolute, i+1, e.Seq)
		}
		if e.Kind == admit.KindMarks && (e.OutOf <= 0 || e.Obtained < 0 || e.Obtained > e.OutOf) {
			return nil, fmt.Errorf("the data file %s is damaged: entry %d has a mark of %s out of %s, which the tool never records", absolute, e.Seq, e.Obtained, e.OutOf)
		}
	}
	s.ledger = loaded
	return s, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn against the log under a read lock. fn must not change it.
func (s *Store) Read(fn func(l *admit.Ledger)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.ledger)
}

// Write runs fn against a copy of the log, saves the copy, and only then makes
// it the log. If fn or the save fails, memory and disk both hold what they held.
func (s *Store) Write(fn func(l *admit.Ledger) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.ledger)
	if err != nil {
		return fmt.Errorf("could not copy the log: %w", err)
	}
	next := &admit.Ledger{}
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the log: %w", err)
	}
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.ledger = next
	return nil
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save(ledger *admit.Ledger) error {
	raw, err := json.MarshalIndent(ledger, "", " ")
	if err != nil {
		return fmt.Errorf("could not encode the log: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// Applicants' names, birth dates and phone numbers — often children's.
	// Readable by the account that runs the tool and nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
