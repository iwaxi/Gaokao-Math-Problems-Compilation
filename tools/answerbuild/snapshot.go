package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

var snapshotInputs = []struct {
	path     string
	required bool
}{
	{path: "Compilation-answer.tex", required: true},
	{path: "styles.tex", required: true},
	{path: "index", required: true},
	{path: "content", required: true},
	{path: "img", required: true},
	{path: "img_repaint", required: false},
	{path: "source", required: true},
}

func CreateInputSnapshot(repoRoot, destination string) error {
	if err := os.RemoveAll(destination); err != nil {
		return fmt.Errorf("remove old input snapshot: %w", err)
	}
	if err := os.MkdirAll(destination, 0o755); err != nil {
		return fmt.Errorf("create input snapshot: %w", err)
	}
	for _, input := range snapshotInputs {
		source := filepath.Join(repoRoot, input.path)
		if _, err := os.Lstat(source); err != nil {
			if os.IsNotExist(err) && !input.required {
				continue
			}
			return fmt.Errorf("inspect build input %s: %w", input.path, err)
		}
		if err := copyPath(source, filepath.Join(destination, input.path)); err != nil {
			return fmt.Errorf("copy build input %s: %w", input.path, err)
		}
	}
	return nil
}

func FingerprintTree(root string) (string, error) {
	hash := sha256.New()
	if err := addPathToFingerprint(hash, root, root); err != nil {
		return "", fmt.Errorf("fingerprint input tree: %w", err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func FingerprintBuildInputs(root string) (string, error) {
	digest := sha256.New()
	for _, input := range snapshotInputs {
		path := filepath.Join(root, input.path)
		if _, err := os.Lstat(path); err != nil {
			if os.IsNotExist(err) && !input.required {
				continue
			}
			return "", fmt.Errorf("inspect build input %s: %w", input.path, err)
		}
		if err := addPathToFingerprint(digest, root, path); err != nil {
			return "", fmt.Errorf("fingerprint build input %s: %w", input.path, err)
		}
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func addPathToFingerprint(digest hash.Hash, root, start string) error {
	return filepath.WalkDir(start, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(digest, filepath.ToSlash(rel)+"\x00"); err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			_, err = io.WriteString(digest, "symlink\x00"+target+"\x00")
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(digest, file)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}

func copyPath(source, destination string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(source)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		return os.Symlink(target, destination)
	}
	if info.IsDir() {
		if err := os.MkdirAll(destination, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(source)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := copyPath(filepath.Join(source, entry.Name()), filepath.Join(destination, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("unsupported file type %s", source)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
