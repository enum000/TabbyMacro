package world

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestHomeFromAnywhere показывает, доходит ли записанная дорога домой, если фарм кончился в разных местах поля.
// BSS_WORLD=карта BSS_HOME="файл файл" go test -run TestHomeFromAnywhere -v
// Точка — дошла до угла у пушки, x — нет; в скобках — куда привёл этап 3.
func TestHomeFromAnywhere(t *testing.T) {
	if os.Getenv("BSS_HOME") == "" {
		t.Skip("нет дорог")
	}
	w, err := Load(os.Getenv("BSS_WORLD"))
	if err != nil {
		t.Fatal(err)
	}
	corner, _ := w.Place("corner", Corner)
	for _, file := range strings.Fields(os.Getenv("BSS_HOME")) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var r Road
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		field, _ := w.Place("field", r.Name)
		var s strings.Builder
		for da := 30.; da >= -30; da -= 10 {
			s.WriteString("\n")
			for dr := -40.; dr <= 40; dr += 10 {
				b := NewBody(w, field.At.R+dr, field.At.A+da, field.At.H+1)
				b.Yaw = r.Turn
				b.Run(r.Part, r.PartMs, speeds(r.PartHaste), nil)
				b.Run(squeeze(r.Part), 2500, speeds(r.PartHaste), nil)
				from, mark := b.At, "."
				b.Run(r.Events, r.Ms+600, r.Speed(), nil)
				if b.At.Flat(corner.At) > 4 {
					mark = "x"
				}
				fmt.Fprintf(&s, " %s(%4.0f,%4.0f)", mark, from.R, from.A)
			}
		}
		t.Log(r.Name, r.ID, s.String())
	}
}
