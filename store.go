package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/eopt-compliant-sales-invoice-generator/internal/invoice"
)

// Store keeps the invoice book in memory and on disk in one plain JSON file.
//
// There is no database and no server. The file sits wherever the owner points
// -data at, so it can live in a folder that is already being backed up. Writes
// go to a temporary file in the same directory and are then renamed over the
// old one, so a crash, a full disk or a closed laptop leaves the previous good
// file intact rather than half of a new one.
type Store struct {
	mu   sync.RWMutex
	path string
	book *invoice.Book
}

// OpenStore loads the data file, or starts an empty book if there is not one
// yet. It does not create the file until something is saved, so running the
// tool to look at it leaves nothing behind.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, book: invoice.New()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return s, nil
	}
	loaded := invoice.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not a valid invoice book: %w", absolute, err)
	}
	s.book = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the owner always knows which file they are writing to.
func (s *Store) Path() string { return s.path }

// Read runs fn against the book under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(b *invoice.Book)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.book)
}

// Write runs fn against the book under a write lock and saves the file if fn
// succeeds. The domain checks everything before it changes anything, so a
// refused request leaves memory untouched too.
//
// If the save itself fails the change is undone in memory as well: an invoice
// number must never be shown as issued when it is not on disk.
func (s *Store) Write(fn func(b *invoice.Book) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// shortcut: the whole book is copied on every write, fine for the tens of
	// thousands of invoices a small business issues; switch to an append-only
	// log if a book ever grows past that.
	before, err := json.Marshal(s.book)
	if err != nil {
		return fmt.Errorf("could not snapshot the book: %w", err)
	}
	if err := fn(s.book); err != nil {
		return err
	}
	if err := s.save(); err != nil {
		restored := invoice.New()
		if json.Unmarshal(before, restored) == nil {
			s.book = restored
		}
		return err
	}
	return nil
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.book, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the book: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// The book holds somebody's sales and their customers' TINs. It is
	// readable by its owner and nobody else.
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
