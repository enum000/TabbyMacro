//go:build kit

package main

import (
	"testing"

	bss "flozmacro/world"
)

// van ставит на дорогу домой фургон у поля Sunflower. shift — насколько правее, чем в игре. wheel — вместе с передним
// колесом: оно торчит вперёд на полтора студа, и слева от него ниша.
func van(t *testing.T, shift float64, wheel bool) *bss.World {
	w := bssWorld(t)
	for i := range w.Parts {
		p := w.Parts[i]
		if p.Name != "грузовик" {
			continue
		}
		p.Ghost, p.At, p.Size[1] = false, bss.Vec{R: -11 + shift, A: -99.5, H: 8.5}, 17
		w.Parts[i] = p
		if wheel {
			p.Name, p.At, p.Size = "колесо", bss.Vec{R: 1.75 + shift, A: -108, H: 2.5}, [3]float64{5.5, 5, 5}
			w.Parts = append(w.Parts, p)
		}
		break
	}
	if err := w.Build(); err != nil {
		t.Fatal(err)
	}
	return w
}

// До правого края фургона шесть студов. В первый раз макрос заглядывал вбок и проходил, но обход не запоминал. На втором
// круге память дороги говорила «здесь ты уже стоял», он давил в фургон до поворота, отставал от дороги и делал ресет.
func TestWorldVan(t *testing.T) {
	t.Parallel()
	circles(t, van(t, 0, false), 4, "")
}

// Скользя вдоль фургона влево, он съезжал в нишу за колесом. Обратно вправо его не пускало само колесо, и макрос решал, что
// проходить негде.
func TestWorldVanWheel(t *testing.T) {
	for name, shift := range map[string]float64{"у края": 3.5, "у середины": 6} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			circles(t, van(t, shift, true), 4, "")
		})
	}
}
