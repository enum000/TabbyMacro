//go:build !kit

package main

import "embed"

// Запечатанный набор kit_out.box кладёт сюда build.sh. Шаблон находит и сам этот файл, поэтому без набора сборка тоже проходит.
//
//go:embed kit_out.*
var kitOut embed.FS

const devOpen = false

func init() { kitBox, _ = kitOut.ReadFile("kit_out.box") }
