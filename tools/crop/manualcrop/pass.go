package main

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type trimPassEntry struct {
	Hash     string
	PassedAt string
}

type TrimPassStore struct {
	mu      sync.RWMutex
	path    string
	entries map[string]trimPassEntry
}

func NewTrimPassStore(path string) (*TrimPassStore, error) {
	store := &TrimPassStore{path: path, entries: make(map[string]trimPassEntry)}
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.Comma = '\t'
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	index := headerIndex(header)
	for {
		row, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
		value := func(name string) string {
			column, ok := index[name]
			if !ok || column >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[column])
		}
		pathValue, hash := value("path"), value("hash")
		if validImageRelativePath(pathValue) && hash != "" {
			store.entries[pathValue] = trimPassEntry{Hash: hash, PassedAt: value("passed_at")}
		}
	}
	return store, nil
}

func (store *TrimPassStore) Passed(path, hash string) bool {
	store.mu.RLock()
	defer store.mu.RUnlock()
	entry, ok := store.entries[path]
	return ok && hash != "" && entry.Hash == hash
}

func (store *TrimPassStore) Set(path, hash string, passed bool) error {
	if !validImageRelativePath(path) || hash == "" || strings.ContainsAny(hash, "\t\r\n") {
		return fmt.Errorf("invalid trim pass entry")
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	previous, hadPrevious := store.entries[path]
	if passed {
		store.entries[path] = trimPassEntry{Hash: hash, PassedAt: time.Now().Format(time.RFC3339)}
	} else {
		delete(store.entries, path)
	}
	if err := store.writeLocked(); err != nil {
		if hadPrevious {
			store.entries[path] = previous
		} else {
			delete(store.entries, path)
		}
		return err
	}
	return nil
}

func (store *TrimPassStore) writeLocked() error {
	directory := filepath.Dir(store.path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(directory, ".trim-passes-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	remove := true
	defer func() {
		if remove {
			_ = os.Remove(temporaryPath)
		}
	}()
	writer := bufio.NewWriter(temporary)
	if _, err := writer.WriteString("path\thash\tpassed_at\n"); err != nil {
		temporary.Close()
		return err
	}
	paths := make([]string, 0, len(store.entries))
	for path := range store.entries {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		entry := store.entries[path]
		if _, err := fmt.Fprintf(writer, "%s\t%s\t%s\n", path, entry.Hash, entry.PassedAt); err != nil {
			temporary.Close()
			return err
		}
	}
	if err := writer.Flush(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, store.path); err != nil {
		return err
	}
	remove = false
	return nil
}
