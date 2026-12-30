//go:build kit

package main

import "testing"

// Вход на диске шифрует Windows.
func TestProtect(t *testing.T) {
	b, err := protect([]byte("секрет"))
	if err != nil || string(b) == "секрет" {
		t.Fatal(err)
	}
	if b, err = unprotect(b); err != nil || string(b) != "секрет" {
		t.Fatal(string(b), err)
	}
	if _, err = unprotect([]byte("чужое")); err == nil {
		t.Fatal("прочитал испорченный файл")
	}
}
