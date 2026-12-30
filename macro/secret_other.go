//go:build !windows

package main

import "os"

func protect(b []byte) ([]byte, error)   { return b, nil }
func unprotect(b []byte) ([]byte, error) { return b, nil }

// openBrowser в проверках просто записывает адрес.
func openBrowser(url string) error {
	if f := os.Getenv("TABBY_BROWSER"); f != "" {
		return os.WriteFile(f, []byte(url), 0o600)
	}
	return nil
}
