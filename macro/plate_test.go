//go:build kit

package main

import (
	"image/png"
	"math/rand/v2"
	"os"
	"testing"
)

func loadPlate(t *testing.T, name string) *plate {
	f, err := os.Open("testdata/plates/" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	p := new(plate)
	for i := range plateN * plateN {
		r, g, b, a := img.At(i%plateN, i/plateN).RGBA()
		if a == 0 {
			continue
		}
		p.c[0][i], p.c[1][i], p.c[2][i], p.ok[i] = uint8(r>>8), uint8(g>>8), uint8(b>>8), true
		p.many++
	}
	return p
}

// Отпечатки с настоящих снимков, сделанных на разных серверах: угол у пушки должен узнаваться, чужое место — нет.
func TestPlates(t *testing.T) {
	load := func(name string) *plate { return loadPlate(t, name) }
	names := []string{"угол1", "угол2", "угол3", "улей1", "улей2", "листва1", "листва2"} // угол2 снят вечером
	place := []int{1, 1, 1, 2, 2, 3, 4}
	for i, a := range names {
		for j, b := range names {
			f := load(a).seek(load(b), spotXY{}, 10)
			switch same := place[i] == place[j]; {
			case same && place[i] == 2 && i != j: // ульи закрыты шарами разного размера, узнать их можно, но не обязательно
			case f.ok() != same || same && f.at.far(spotXY{}) > 2.5:
				t.Errorf("%s и %s: похожи на %.2f, рядом %.1f %.1f, узнал %v", a, b, f.like, f.at.x, f.at.y, f.ok())
			}
			if f := load(a).spun(3).seek(load(b), spotXY{}, 5); min(place[i], place[j]) < 3 && place[i] != place[j] && f.ok() {
				t.Errorf("%s и %s узнались с камерой в другую сторону: %.2f", a, b, f.like)
			}
		}
	}
}

// Вечером, ночью и под пчёлами земля та же самая.
func TestPlatesWorse(t *testing.T) {
	names := []string{"угол1", "угол3", "листва1", "листва2"}
	place := []int{1, 1, 2, 3}
	rnd := rand.New(rand.NewPCG(3, 5))
	for _, c := range []struct {
		name  string
		light [3]float32
		bees  int
	}{{"вечер", [3]float32{.6, .55, .45}, 0}, {"ночь", [3]float32{.2, .22, .3}, 0}, {"пчёлы", [3]float32{1, 1, 1}, 25}} {
		for i, a := range names[:2] {
			for j, b := range names {
				p := loadPlate(t, b)
				for k := range p.c {
					for n := range p.c[k] {
						p.c[k][n] = uint8(float32(p.c[k][n]) * c.light[k])
					}
				}
				for range c.bees {
					x, y := rnd.IntN(plateN-3), rnd.IntN(plateN-3)
					for n := range 9 {
						for k := range p.c {
							p.c[k][(y+n/3)*plateN+x+n%3] = uint8(rnd.IntN(256))
						}
					}
				}
				f := loadPlate(t, a).seek(p, spotXY{}, 6)
				if same := place[i] == place[j]; f.ok() != same || same && f.at.far(spotXY{}) > 2.5 {
					t.Errorf("%s, %s и %s: похожи на %.2f, рядом %.1f %.1f, узнал %v", c.name, a, b, f.like, f.at.x, f.at.y, f.ok())
				}
			}
		}
	}
}

// Пчёлы каждый проход в других местах: за несколько проходов из памяти они пропадают, а земля остаётся.
func TestPlateLearns(t *testing.T) {
	clean := loadPlate(t, "угол3")
	rnd := rand.New(rand.NewPCG(7, 1))
	bees := func() *plate {
		p := loadPlate(t, "угол3")
		for range 25 {
			x, y := rnd.IntN(plateN-4), rnd.IntN(plateN-4)
			c := [3]uint8{uint8(rnd.IntN(256)), uint8(rnd.IntN(256)), uint8(rnd.IntN(256))}
			for n := range 16 {
				for k := range p.c {
					p.c[k][(y+n/4)*plateN+x+n%4] = c[k]
				}
			}
		}
		return p
	}
	wrong := func(p *plate) (n int) {
		for i, ok := range p.ok {
			for k := range p.c {
				if ok && clean.ok[i] && abs(int(p.c[k][i])-int(clean.c[k][i])) > 40 {
					n++
					break
				}
			}
		}
		return
	}
	p := bees()
	first := wrong(p)
	for range 7 {
		q := bees()
		f := p.seek(q, spotXY{}, 6)
		if !f.ok() {
			t.Fatalf("под пчёлами не узнал: %.2f", f.like)
		}
		p = p.learn(q, f.at)
	}
	if left := wrong(p); left > first/4 {
		t.Errorf("чужих точек было %d, осталось %d", first, left)
	}
	other := loadPlate(t, "угол1")
	if q := other.learn(loadPlate(t, "улей1"), spotXY{}); q != other {
		t.Error("запомнил чужое место")
	}
}
