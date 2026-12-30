//go:build kit

package main

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

// Набор поменялся — нужна новая kitVersion, и новый файл надо положить на сервер.
func TestKitVersion(t *testing.T) {
	needNet(t)
	kit, err := packKit(samples, menuSamples, kitNet)
	if err != nil {
		t.Fatal(err)
	}
	const known = "0.15.28 0b4f595cbda9dc4b5dfe5296148a2fd0ac34935ac9a04f9a9617de8c7a36116b"
	if got := fmt.Sprintf("%s %x", kitVersion, sha256.Sum256(kit)); got != known {
		t.Fatalf("набор другой: %s, а был %s", got, known)
	}
}

func hive1(t *testing.T, e *Engine) {
	c := e.Config()
	c.Hive = 1
	if err := e.SetConfig(c); err != nil {
		t.Fatal(err)
	}
}

func world() *sim { s := newSim(); s.walls = true; return s }

func (a *App) gateOpen() bool { return a.e.gate() == nil }
