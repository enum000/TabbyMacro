//go:build kit

package main

import (
	"embed"
	"fmt"
	"os"
)

// Файла нейросети tokens.net в открытом коде нет: без него сборка работает, но токены на экране не находит.
// Шаблон берёт его, если он лежит рядом, а tokens.go нужен, чтобы шаблон никогда не был пустым.
//
//go:embed tokens.*
var kitFiles embed.FS

var kitNet, _ = kitFiles.ReadFile("tokens.net")

// devOpen: такая сборка без адреса сервера открывается сразу, без входа. Людям её не отдаём.
const devOpen = true

// С меткой kit набор лежит внутри: так работают проверки, а «TABBY_KIT=файл» записывает его для сервера.
func init() {
	if len(kitNet) == 0 {
		theKit.Store(&kitReady{glyphs: samples, rows: menuSamples})
		if os.Getenv("TABBY_KIT") != "" {
			fmt.Fprintln(os.Stderr, "macro/tokens.net not found")
			os.Exit(1)
		}
		return
	}
	b, err := packKit(samples, menuSamples, kitNet)
	if err == nil {
		err = openKit(b)
	}
	if err != nil {
		panic(err)
	}
	if out := os.Getenv("TABBY_KIT"); out != "" {
		if key, err := os.ReadFile(os.Getenv("TABBY_KIT_KEY")); err == nil { // запечатанный, он поедет внутри программы
			if b, err = sealKit(b, key); err != nil {
				panic(err)
			}
		}
		if err := os.WriteFile(out, b, 0o600); err != nil {
			panic(err)
		}
		fmt.Println("Набор записан:", out)
		os.Exit(0)
	}
}
