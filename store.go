package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/craft-order-material-requirement-reorder/internal/bom"
)

// Store keeps the book in memory and in one plain JSON file.
type Store struct {
	mu   sync.RWMutex
	path string
	book *bom.Book
}

// OpenStore loads the data file, or starts empty if there is none. A file it
// cannot read in full stops the program: starting empty over a damaged file
// would look like a clean start and the next save would destroy it.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return &Store{path: absolute, book: bom.New()}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	book, err := decodeBook(raw)
	if err != nil {
		return nil, fmt.Errorf("the data file %s cannot be used, and was left as it is: %w", absolute, err)
	}
	return &Store{path: absolute, book: book}, nil
}

func decodeBook(raw []byte) (*bom.Book, error) {
	book := bom.New()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(book); err != nil {
		return nil, err
	}
	return book, book.Validate()
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn under a read lock. fn must not change the book.
func (s *Store) Read(fn func(b *bom.Book)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.book)
}

// Write runs fn on a copy and keeps the copy only once it is on disk, so a
// refused change or a full disk leaves both memory and file as they were.
func (s *Store) Write(fn func(b *bom.Book) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.book)
	if err != nil {
		return fmt.Errorf("could not copy the book: %w", err)
	}
	draft, err := decodeBook(raw)
	if err != nil {
		return fmt.Errorf("could not copy the book: %w", err)
	}
	if err := fn(draft); err != nil {
		return err
	}
	if err := s.save(draft); err != nil {
		return err
	}
	s.book = draft
	return nil
}

// save writes a temporary file beside the target, flushes it, then renames it.
func (s *Store) save(book *bom.Book) error {
	raw, err := json.MarshalIndent(book, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the book: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*") // created 0600
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	defer os.Remove(tmp.Name()) // harmless once the rename has happened
	_, err = tmp.Write(append(raw, '\n'))
	if err == nil {
		err = tmp.Sync()
	}
	if err := errors.Join(err, tmp.Close()); err != nil {
		return fmt.Errorf("could not write %s: %w", tmp.Name(), err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
