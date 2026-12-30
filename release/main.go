// Подпись выпуска: из готового TabbyMacro.exe делает update.txt, по которому макрос обновляется сам.
//
//	go run ./release key файл-ключа                         — новый ключ (один раз), печатает открытую часть для macro/update.go
//	go run ./release sign файл-ключа TabbyMacro.exe [метка]  — пишет update.txt рядом с программой, метка по умолчанию v<версия>
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	err := errors.New("как пользоваться: см. начало release/main.go")
	switch a := os.Args[1:]; {
	case len(a) == 2 && a[0] == "key":
		err = key(a[1])
	case (len(a) == 3 || len(a) == 4) && a[0] == "sign":
		err = sign(a[1], a[2], append(a[3:], "")[0])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func key(path string) error {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // готовый ключ не затирать: старые копии верят только ему
	if err != nil {
		return err
	}
	defer f.Close()
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
	_, err = fmt.Fprintln(f, base64.StdEncoding.EncodeToString(priv.Seed()))
	return err
}

func sign(keyFile, exe, tag string) error {
	b, err := os.ReadFile(keyFile)
	if err != nil {
		return err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("это не ключ подписи")
	}
	priv := ed25519.NewKeyFromSeed(seed)
	src, err := os.ReadFile("macro/main.go")
	if err != nil {
		return err
	}
	m := regexp.MustCompile(`(?m)^\s*version\s*=\s*"([0-9.]+)"`).FindSubmatch(src)
	if m == nil {
		return errors.New("не нашёл версию в macro/main.go")
	}
	version := string(m[1])
	if tag == "" {
		tag = "v" + version
	}
	prog, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	if !bytes.Contains(prog, []byte("/releases")) || !bytes.Contains(prog, []byte(base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))) {
		return errors.New("в программе нет адреса выпусков или у неё другой ключ: собери её с UPDATE_REPO и подпиши тем же ключом")
	}
	sum := sha256.Sum256(prog)
	body, _ := json.MarshalIndent(map[string]any{"app": "Tabby Macro", "version": version, "tag": tag, "file": filepath.Base(exe), "size": len(prog), "sha256": hex.EncodeToString(sum[:])}, "", " ")
	out := filepath.Join(filepath.Dir(exe), "update.txt")
	fmt.Println(out, version, tag)
	return os.WriteFile(out, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, body))+"\n"+string(body)), 0o644)
}
