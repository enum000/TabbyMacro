package main

import (
	"bytes"
	"encoding/gob"
	"errors"
	"sync/atomic"
)

// Набор: образцы цифр и нейросеть, без которых макрос ничего не видит. В самой программе его нет,
// его выдаёт сервер после входа. Для проверок и сборки набора программа собирается с меткой kit, см. kit_in.go.

type Kit struct {
	Glyphs, Rows []KitGlyph
	Net          []byte
}

type KitGlyph struct {
	Char byte
	Wide float64
	Grid string
}

type kitReady struct {
	glyphs, rows []sample
	net          []byte
}

var theKit atomic.Pointer[kitReady]

func glyphSamples() []sample {
	if k := theKit.Load(); k != nil {
		return k.glyphs
	}
	return nil
}

func rowSamples() []sample {
	if k := theKit.Load(); k != nil {
		return k.rows
	}
	return nil
}

func tokenWeights() []byte {
	if k := theKit.Load(); k != nil {
		return k.net
	}
	return nil
}

func packKit(glyphs, rows []sample, net []byte) ([]byte, error) {
	k := Kit{Net: net}
	for _, s := range glyphs {
		k.Glyphs = append(k.Glyphs, KitGlyph{s.char, s.wide, s.grid})
	}
	for _, s := range rows {
		k.Rows = append(k.Rows, KitGlyph{s.char, s.wide, s.grid})
	}
	var b bytes.Buffer
	err := gob.NewEncoder(&b).Encode(k)
	return b.Bytes(), err
}

// openKit проверяет набор и даёт его программе.
func openKit(b []byte) error {
	bad := errors.New("набор с сервера повреждён")
	var k Kit
	if gob.NewDecoder(bytes.NewReader(b)).Decode(&k) != nil || len(k.Glyphs) == 0 || len(k.Rows) == 0 {
		return bad
	}
	if _, err := loadNet(k.Net); err != nil {
		return bad
	}
	out := &kitReady{net: k.Net}
	for i, list := range [][]KitGlyph{k.Glyphs, k.Rows} {
		for _, g := range list {
			if len(g.Grid) != glyphW*glyphH {
				return bad
			}
			s := sample{g.Char, g.Wide, g.Grid}
			if i == 0 {
				out.glyphs = append(out.glyphs, s)
			} else {
				out.rows = append(out.rows, s)
			}
		}
	}
	theKit.Store(out)
	theTokens.forget()
	return nil
}

// closeKit забирает набор: макрос снова ничего не видит.
func closeKit() {
	theKit.Store(nil)
	theTokens.forget()
}

// forget выбрасывает нейросеть, в следующий раз она загрузится из набора заново.
func (y *tokenEye) forget() {
	y.busy.Lock() // дождаться, пока нейросеть досмотрит
	defer y.busy.Unlock()
	y.mu.Lock()
	y.net, y.err, y.shot, y.last = nil, nil, nil, nil
	y.mu.Unlock()
}
