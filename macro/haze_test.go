//go:build kit

package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"strings"
	"testing"
)

// over кладёт пелену на готовую картинку.
func (h haze) over(img *image.RGBA) {
	for i := 0; i < len(img.Pix); i += 4 {
		for k := range 3 {
			img.Pix[i+k] = uint8(max(0, min(255, h.g*float32(img.Pix[i+k])+h.o[k])))
		}
	}
}

// Экран становится оранжевым на десять секунд, как от Honeystorm. 27 декабря в игре макрос перестал узнавать землю и восемь
// секунд осматривался, хотя стоял на дороге.
func TestHaze(t *testing.T) {
	t.Parallel()
	for _, r := range realRoads(t) {
		if r.Hive > 0 || !r.Back || r.Ms < 12000 {
			continue
		}
		q := *r
		r := &q
		r.Watched = true
		pts := newTrailRoad(r, 28, nil).pts
		end := pts[len(pts)-1].spotXY
		for _, g := range []float64{.4, .6} {
			for _, from := range []float64{.2, .5} {
				t.Run(fmt.Sprintf("%s %s %.1f %.1f", r.Name, r.ID, g, from), func(t *testing.T) {
					t.Parallel()
					s, e := taught(t, r)
					began := s.now
					s.veil = func() haze {
						at := s.now.Sub(began).Seconds() - from*float64(r.Ms)/1000
						thick := (1 - g) * max(0, min(1, at/1.5, (10-at)/1.5)) // накатывает и сходит плавно
						if thick == 0 {
							return haze{}
						}
						return haze{float32(1 - thick), [3]float32{float32(thick * 180), float32(thick * 165), float32(thick * 87)}}
					}
					err := e.play(r)
					off := math.Hypot(s.x-5000-end.x, s.z-5000-end.y)
					took := s.now.Sub(began).Seconds() - float64(r.Ms)/1000
					b, _ := os.ReadFile(e.store.dir + "/журнал.txt")
					looked := strings.Contains(string(b), "осматриваюсь")
					t.Logf("мимо на %.1f, дольше записи на %.1f с, осматривался %v", off, took, looked)
					if err != nil || off > 5 || looked || took > 2 {
						t.Errorf("%v\n%s", err, b)
					}
				})
			}
		}
	}
}

// Кадры из игры за те самые секунды, 27 декабря в 16:20. Память о дороге снята в тот же вечер без пелены.
func TestHazeReal(t *testing.T) {
	oldRoads(t)
	e := remembering(t, "1798409923345")
	r, err := e.store.route("1798409923345")
	if err != nil {
		t.Fatal(err)
	}
	tr := e.recall(r.ID)
	road := newTrailRoad(r, 29, nil)
	for _, ms := range []float64{4062, 12588, 13413, 14619, 16808, 17888} {
		p := loadPlate(t, fmt.Sprintf("../home/пелена-%.0f", ms))
		_, me, _ := road.where(ms)
		own, wrong, was := 0.0, 0, 0
		for _, m := range tr.marks {
			_, at, _ := road.where(m.ms)
			switch far := at.far(me); {
			case m.good == 0 || m.yaw != 0:
			case far < markFar+3:
				if m.p.seek(p, me.sub(at), markReach).ok() {
					was++
				}
				if f, _ := m.p.through(p, me.sub(at), markReach); f.ok() {
					own = max(own, f.like)
				}
			case far > 40:
				if f, _ := m.p.through(p, spotXY{}, markReach); f.place() {
					wrong++
				}
			}
		}
		t.Logf("%.0f мс: узнал на %.2f, без этого узнал бы %d, чужих %d", ms, own, was, wrong)
		if own < plateSure || wrong > 0 {
			t.Errorf("%.0f мс: узнал на %.2f, чужих за своё %d", ms, own, wrong)
		}
	}
}
