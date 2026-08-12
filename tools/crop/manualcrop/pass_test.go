package main

import (
	"path/filepath"
	"testing"
)

func TestTrimPassStorePersistsAndInvalidatesWhenHashChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trim-passes.tsv")
	store, err := NewTrimPassStore(path)
	if err != nil {
		t.Fatal(err)
	}
	imagePath := "img/2024/paper/q1.png"
	if err := store.Set(imagePath, "hash-a", true); err != nil {
		t.Fatal(err)
	}
	if !store.Passed(imagePath, "hash-a") {
		t.Fatal("same hash should be passed")
	}
	if store.Passed(imagePath, "hash-b") {
		t.Fatal("changed image hash must invalidate pass")
	}
	reloaded, err := NewTrimPassStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Passed(imagePath, "hash-a") {
		t.Fatal("pass did not persist")
	}
	if err := reloaded.Set(imagePath, "hash-a", false); err != nil {
		t.Fatal(err)
	}
	if reloaded.Passed(imagePath, "hash-a") {
		t.Fatal("revoked pass still active")
	}
}
