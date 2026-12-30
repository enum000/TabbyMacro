package world

import (
	"encoding/json"
	"os"
	"testing"
)

// TestTrack пишет, где персонаж на каждой миллисекунде записи: BSS_TRACK="запись.json" BSS_OUT=файл.
func TestTrack(t *testing.T) {
	if os.Getenv("BSS_TRACK") == "" {
		t.Skip()
	}
	w, err := Load(os.Getenv("BSS_WORLD"))
	if err != nil {
		t.Fatal(err)
	}
	var r Road
	b, _ := os.ReadFile(os.Getenv("BSS_TRACK"))
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	out := map[string][][4]float64{}
	see := func(k string, base float64) func(int, *Body) {
		return func(ms int, b *Body) {
			if ms%50 == 0 {
				out[k] = append(out[k], [4]float64{b.At.R, b.At.A, b.At.H, float64(b.Yaw)})
			}
		}
	}
	f, _ := w.Place("field", r.Name)
	c, _ := w.Place("corner", Corner)
	if r.Back {
		b := NewBody(w, f.At.R, f.At.A, f.At.H+1)
		b.Yaw = r.Turn
		b.Run(r.Part, r.PartMs, speeds(r.PartHaste), see("part", 0))
		b.Run(squeeze(r.Part), 2500, speeds(r.PartHaste), nil)
		b.Run(r.Events, r.Ms+600, r.Speed(), see("road", 0))
	} else {
		b := NewBody(w, c.At.R, c.At.A, c.At.H+1)
		b.Run(r.Events, r.Ms+600, r.Speed(), see("road", 0))
	}
	b, _ = json.Marshal(out)
	os.WriteFile(os.Getenv("BSS_OUT"), b, 0644)
}
