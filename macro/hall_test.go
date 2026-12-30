//go:build kit

package main

import (
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"
)

var hallPix = map[string][]uint8{}

// hallShot — кадр настоящей игры из чёрного ящика. Он втрое меньше экрана, а макрос смотрит на полный: растянуть.
func hallShot(t *testing.T, name string) *ground {
	t.Helper()
	f, err := os.Open("testdata/hall/" + name + ".jpg")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	size := m.Bounds().Size()
	img := image.NewRGBA(image.Rect(0, 0, size.X*3, size.Y*3))
	for y := range size.Y * 3 {
		for x := range size.X * 3 {
			fx, fy := min(max(float64(x)/3-.33, 0), float64(size.X-2)), min(max(float64(y)/3-.33, 0), float64(size.Y-2))
			var c [3]float64
			for _, p := range [4]image.Point{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
				q := image.Pt(int(fx)+p.X, int(fy)+p.Y)
				w := (1 - math.Abs(fx-float64(q.X))) * (1 - math.Abs(fy-float64(q.Y)))
				r, g, b, _ := m.At(q.X, q.Y).RGBA()
				c[0], c[1], c[2] = c[0]+w*float64(r>>8), c[1]+w*float64(g>>8), c[2]+w*float64(b>>8)
			}
			copy(img.Pix[img.PixOffset(x, y):], []uint8{uint8(c[0]), uint8(c[1]), uint8(c[2]), 255})
		}
	}
	hallPix[name] = img.Pix
	l := lens{img.Rect.Size(), camPitch}
	return &ground{l, img.SubImage(groundBox(l)).(*image.RGBA)}
}

// В синем коридоре у Rose пол одного цвета, и 27 декабря макрос решил, что стоит, хотя шёл: начал метаться и прыгать.
// А у красной стены на Rose он правда упёрся.
func TestHall(t *testing.T) {
	for name, stands := range map[string]bool{"day": false, "night": false, "rose": true} {
		a, b := hallShot(t, name+"1"), hallShot(t, name+"2")
		for _, k := range [][2]float64{{0, 1}, {1, 0}, {-1, 0}} {
			d, sure := shifted(a, b, k[0], k[1], 6)
			if got := sure && d < 1.5 && !a.blank(b, k[0], k[1], 6); got != stands {
				t.Errorf("%s, %v: стоит=%v, сдвиг %.1f %v", name, k, got, d, sure)
			}
			u, v, sure := gone(a, b, k[0], k[1], 6)
			if got := sure && math.Hypot(u, v) < 1; got != stands {
				t.Errorf("%s, %v: по земле стоит=%v, %.1f %.1f", name, k, got, u, v)
			}
		}
	}
}

// Записанная дорога с Pine Tree к пушке: спуск с полом без рисунка, а за ним стена на Rose, в которую и надо упереться.
// На спуске макрос обходил пустоту, поэтому приходил к стене слишком рано, принимал её за препятствие и прыгал.
func TestRoseWall(t *testing.T) {
	t.Parallel()
	const contact = 18130
	for haste := range 3 {
		t.Run(fmt.Sprint("Haste ", haste), func(t *testing.T) {
			t.Parallel()
			var r *Route
			for _, q := range realRoads(t) {
				if q.ID == "1798315281435" {
					r = q
				}
			}
			at, _ := track(r)
			wall, end := at[contact], at[len(at)-1]
			end[1] -= at[18965][1] - wall[1]
			s := newSim()
			s.wild = true
			e := newEngine(s, Store{t.TempDir()})
			jumpy(200*time.Millisecond)(s, rand.New(rand.NewPCG(uint64(haste), 7)))
			if haste > 0 {
				s.haste = func(time.Duration) int { return haste }
			}
			for pass := range 3 {
				s.x, s.z, s.from = 5000, 5000, s.now
				s.boxes = []rock{{5000 + wall[0] - 80, 5000 + wall[1], 5000 + wall[0] + 80, 5000 + wall[1] + 6, true}}
				s.plain = func(_, z float64) bool { return z > 5000+at[10000][1] && z < 5000+at[13000][1] }
				hops, wide, stood, was := 0, 0.0, 0.0, false
				last := s.now
				s.spy = func() {
					if on := s.down[KeySpace]; on != was {
						if was = on; on {
							hops++
						}
					}
					if s.z > 5000+wall[1]-4 && s.z < 5000+wall[1]+1 && math.Abs(s.x-5000-wall[0]) < 15 && s.down[KeyW] {
						wide, stood = max(wide, math.Abs(s.x-5000-wall[0])), stood+s.now.Sub(last).Seconds()
					}
					last = s.now
				}
				e.pace()
				err := e.play(r)
				if err == nil {
					e.proven()
				}
				off := math.Hypot(s.x-5000-end[0], s.z-5000-end[1])
				t.Logf("проход %d: мимо на %.1f, прыжков %d, в сторону %.1f, у стены %.1f с, упоры %v", pass+1, off, hops, wide, stood, e.known()[r.ID])
				if err != nil || hops > 0 || off > 6 || pass > 0 && (stood > 1.8 || wide > 2) {
					t.Errorf("проход %d: %v %v", pass+1, err, e.State().Log)
				}
			}
			if !slices.ContainsFunc(e.known()[r.ID].Walls, func(w Wall) bool { return w.Leg == 4 && w.Ms > contact-800 && w.Ms < contact+800 }) {
				t.Errorf("стена не запомнилась: %v", e.known()[r.ID])
			}
		})
	}
}

// reel — запись настоящей игры: на экране тот кадр, до которого дошло время. Остальное, как в обычной симуляции.
type reel struct {
	*sim
	size  image.Point
	shots []*image.RGBA
	each  time.Duration
	begin time.Time
}

func (r *reel) Window() (image.Point, bool) { return r.size, true }

func (r *reel) Capture(in image.Rectangle) (*image.RGBA, error) {
	i := min(int(r.now.Sub(r.begin)/r.each), len(r.shots)-1)
	return r.shots[i].SubImage(in).(*image.RGBA), nil
}

// hallWhole — весь кадр, растянутый до размера экрана.
func hallWhole(t *testing.T, name string) *image.RGBA {
	t.Helper()
	size := hallShot(t, name).eye.size
	return &image.RGBA{Pix: hallPix[name], Stride: size.X * 4, Rect: image.Rectangle{Max: size}}
}

// 27 декабря, 12:46: в синем коридоре персонаж шёл, а макрос решил, что он упёрся, прыгнул и сбил счёт пути. У красной
// стенки на Rose он правда стоял. Взгляды здесь те же, что в игре, и решает тот же код.
func TestHallWalk(t *testing.T) {
	for _, c := range []struct {
		name   string
		shots  []string
		stands bool
	}{
		{"синий коридор", []string{"blue1", "blue2", "blue3"}, false},
		{"коридор днём", []string{"day1", "day2"}, false},
		{"коридор ночью", []string{"night1", "night2"}, false},
		{"у стенки ночью", []string{"wall1", "wall2", "wall1", "wall2", "wall1", "wall2"}, true},
		{"у стенки", []string{"rose1", "rose2", "rose1", "rose2", "rose1", "rose2"}, true},
	} {
		for _, each := range []time.Duration{170 * time.Millisecond, 230 * time.Millisecond, 350 * time.Millisecond} {
			g := &reel{sim: newSim(), each: each}
			for _, n := range c.shots {
				g.shots = append(g.shots, hallWhole(t, n))
			}
			g.size, g.begin = g.shots[0].Rect.Size(), g.now
			e := newEngine(g, Store{t.TempDir()})
			e.speed = 30
			f, most := e.feeler(), 0
			for i := range c.shots {
				g.sim.now = g.begin.Add(time.Duration(i)*each + time.Millisecond)
				most = max(most, f.feel([]Key{KeyW}, float64(i)*float64(each.Milliseconds())))
			}
			if c.stands != (most >= feelStill) || !c.stands && most > 0 {
				t.Errorf("%s, взгляд раз в %v: стоит взглядов подряд %d", c.name, each, most)
			}
		}
	}
}
