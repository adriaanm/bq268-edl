package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

func requireLoader(loader string) {
	if loader == "" {
		fmt.Fprintln(os.Stderr, "error: --loader is required")
		os.Exit(1)
	}
	if _, err := os.Stat(loader); err != nil {
		fmt.Fprintf(os.Stderr, "error: loader file not found: %s\n", loader)
		os.Exit(1)
	}
}

func requireDir(dir string) {
	if dir == "" {
		fmt.Fprintln(os.Stderr, "error: --in is required")
		os.Exit(1)
	}
	if _, err := os.Stat(dir); err != nil {
		fmt.Fprintf(os.Stderr, "error: directory not found: %s\n", dir)
		os.Exit(1)
	}
}

// sha256File computes the SHA256 of a file and returns it as a lowercase hex string.
func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
