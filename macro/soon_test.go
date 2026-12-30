//go:build kit

package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"
)

// listSim — список, который после колеса сдвигается не сразу и едет не рывком.
type listSim struct {
	*sim
	wake  time.Duration // через сколько игра замечает колесо
	glide time.Duration // сколько едет
	at    int
	from  int
	to    int
	begun time.Time
}

func (l *listSim) roll(by int) { l.from, l.to, l.begun = l.at, min(l.to+by, 1000), l.now }

func (l *listSim) shot() (*image.RGBA, error) {
	if d := l.now.Sub(l.begun) - l.wake; d >= l.glide {
		l.at = l.to
	} else if d > 0 {
		l.at = l.from + int(float64(l.to-l.from)*d.Seconds()/l.glide.Seconds())
	}
	l.step(20 * time.Millisecond) // столько снимается экран
	img := image.NewRGBA(image.Rect(0, 0, 20, 100))
	for y := range 100 {
		draw.Draw(img, image.Rect(0, y, 20, y+1), image.NewUniform(color.Gray{uint8((y + l.at) * 7 % 251)}), image.Point{}, draw.Src)
	}
	return img, nil
}

func TestSlid(t *testing.T) {
	same := func(a, b *image.RGBA) bool { return a != nil && string(a.Pix) == string(b.Pix) }
	const most = 260 * time.Millisecond
	for name, c := range map[string]struct {
		wake, glide, most time.Duration
	}{
		"сразу":       {5 * time.Millisecond, 0, 110 * time.Millisecond},
		"едет плавно": {30 * time.Millisecond, 100 * time.Millisecond, 220 * time.Millisecond},
		"игра думает": {150 * time.Millisecond, 0, 260 * time.Millisecond},
	} {
		l := &listSim{sim: newSim(), wake: c.wake, glide: c.glide}
		e := newEngine(l.sim, Store{t.TempDir()})
		old, _ := l.shot()
		l.roll(300)
		from := l.now
		img, err := e.slid(old, l.shot, same, most)
		if err != nil {
			t.Fatal(err)
		}
		if took := l.now.Sub(from); took > c.most+50*time.Millisecond || l.at != 300 || same(old, img) {
			t.Errorf("%s: ждал %v, список на %d", name, took, l.at)
		}
		// край списка: ждёт столько же, сколько раньше
		from = l.now
		if img2, _ := e.slid(img, l.shot, same, most); !same(img, img2) || l.now.Sub(from) < most {
			t.Errorf("%s: край увидел за %v", name, l.now.Sub(from))
		}
	}
}

// После ресета макрос идёт дальше, как только персонаж появился, но подсказке, которая висела и до ресета, не верит.
func TestComeBack(t *testing.T) {
	for name, c := range map[string]struct {
		x, z        float64
		dead        time.Duration
		least, most time.Duration
	}{
		"с поля":         {60, 90, 3300 * time.Millisecond, 3700 * time.Millisecond, 4500 * time.Millisecond},
		"от своего улья": {0, 0, 3300 * time.Millisecond, 8 * time.Second, 8200 * time.Millisecond},
		"долго":          {60, 90, 9 * time.Second, 8 * time.Second, 8200 * time.Millisecond},
	} {
		s := newSim()
		e := newEngine(s, Store{t.TempDir()})
		text, _ := e.signNow() // текст своего улья макрос знает
		e.learnSign(text)
		s.x, s.z = c.x, c.z
		was := e.hiveHint() != noHint
		if was != (c.x == 0) {
			t.Fatal(name, "подсказка улья:", was)
		}
		from := s.now
		s.dead = s.now.Add(c.dead)
		if err := e.comeBack(was, 8*time.Second); err != nil {
			t.Fatal(err)
		}
		if took := s.now.Sub(from); took < c.least || took > c.most {
			t.Errorf("%s: ждал %v", name, took)
		}
		if !s.dead.IsZero() != (name == "долго") {
			t.Errorf("%s: персонаж ещё не появился", name)
		}
	}
}
