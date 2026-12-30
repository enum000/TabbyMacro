//go:build kit

package main

import (
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"os/exec"
	"testing"
)

// Настоящая запись игры: VIDEO=путь go test -tags kit -run TestVideo. Проверяет, верно ли макрос понимает по земле,
// куда идёт персонаж, и не принимает ли обычную ходьбу наискосок за скольжение вдоль забора.
func TestVideo(t *testing.T) {
	path := os.Getenv("VIDEO")
	if path == "" {
		t.Skip("нужна VIDEO")
	}
	const w, h = 1536, 1080
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", path, "-vf", "fps=20/3,crop=1536:1080:192:0", "-pix_fmt", "rgba", "-f", "rawvideo", "-")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	eye := lens{image.Pt(w, h), camPitch}
	box := groundBox(eye)
	var old *ground
	buf := make([]byte, w*h*4)
	type tally struct{ all, wrong, seen int }
	var diag, slip, still, move, exact tally
	for n := 0; ; n++ {
		if _, err := io.ReadFull(out, buf); err != nil {
			break
		}
		img := image.NewRGBA(box)
		for y := box.Min.Y; y < box.Max.Y; y++ {
			copy(img.Pix[img.PixOffset(box.Min.X, y):], buf[(y*w+box.Min.X)*4:(y*w+box.Max.X)*4])
		}
		now := &ground{eye, img}
		if old == nil {
			old = now
			continue
		}
		// куда он на самом деле сдвинулся: лучший из всех сдвигов до 10 студов
		from, best, bx, by := old.dots(0, 0), 0.0, 0.0, 0.0
		zero := sameGround(from, now.dots(0, 0))
		try := func(x, y float64) {
			if v := sameGround(from, now.dots(-x, -y)); v > best {
				best, bx, by = v, x, y
			}
		}
		for x := -10.0; x <= 10; x += 1 {
			for y := -10.0; y <= 10; y += 1 {
				try(x, y)
			}
		}
		for _, d := range []float64{.5, .25} {
			x, y := bx, by
			for i := -1.0; i <= 1; i++ {
				for j := -1.0; j <= 1; j++ {
					try(x+i*d, y+j*d)
				}
			}
		}
		far := math.Hypot(bx, by)
		kind := ""
		if best > .6 {
			if far > 1.6 { // идёт: ни при каких клавишах нельзя решить, что стоит
				move.all++
				for a := 0.0; a < 8; a++ {
					sin, cos := math.Sincos(a * math.Pi / 4)
					if d, sure := shifted(old, now, sin, cos, max(far, 4.3)); sure && d < far/4 && !old.blank(now, sin, cos, max(far, 4.3)) {
						move.wrong++
						if math.Abs(bx*sin+by*cos) > far*.6 { // и клавиши те самые
							move.seen++
						}
					}
				}
			}
			f := &feeler{}
			if far < .6 || far > 2 { // gone меряет верно и в ту сторону, куда идёт, и когда упёрся
				for _, k := range [][2]float64{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					if far > 2 && bx*k[0]+by*k[1] < far*.8 {
						continue
					}
					exact.all++
					u, v, sure := gone(old, now, k[0], k[1], 4.5)
					x, y := k[0]*u+k[1]*v, k[1]*u-k[0]*v
					if !sure {
						exact.seen++
					} else if math.Hypot(x-bx, y-by) > 1 {
						exact.wrong++
					}
				}
			}
			switch lean := min(math.Abs(bx), math.Abs(by)) / max(far, .1); {
			case far < .6:
				kind = "стоит"
				still.all++
				for _, k := range [][2]float64{{1, 0}, {0, 1}, {math.Sqrt2 / 2, math.Sqrt2 / 2}} {
					if d, sure := shifted(old, now, k[0], k[1], 4.3); !sure || d > 4.3/4 {
						still.wrong++
						kind += " НЕ ВИДИТ"
						break
					}
				}
			case far > 2.5 && lean > .6: // наискосок
				kind = "наискосок"
				diag.all++
				dx, dy := math.Copysign(math.Sqrt2/2, bx), math.Copysign(math.Sqrt2/2, by)
				f.dx, f.dy = dx, dy
				d, sure := shifted(old, now, dx, dy, far)
				if !sure || skewed(old, now, dx, dy, d, far) {
					diag.seen++
					if f.skate(old, now, far, 0); f.skid.n > 0 {
						diag.wrong++
						kind += " ЛОЖНОЕ СКОЛЬЖЕНИЕ"
					}
				}
			case far > 2 && lean < .15: // прямо: так же выглядит скольжение вдоль забора, когда нажаты две клавиши
				kind = "прямо"
				for _, s := range []float64{-1, 1} {
					dx, dy := bx, by
					if math.Abs(bx) > math.Abs(by) {
						dy = s * far
					} else {
						dx = s * far
					}
					dx, dy = math.Copysign(math.Sqrt2/2, dx), math.Copysign(math.Sqrt2/2, dy)
					want := far * math.Sqrt2
					f.dx, f.dy, f.skid = dx, dy, skid{}
					slip.all++
					d, sure := shifted(old, now, dx, dy, want)
					if !sure || skewed(old, now, dx, dy, d, want) {
						slip.seen++
						f.skate(old, now, want, 0)
					}
					if f.skid.n == 0 {
						slip.wrong++
						kind += " не заметил"
					}
				}
			}
		}
		if os.Getenv("SK") != "" {
			fmt.Printf("%6.2f с  сдвиг %5.1f %5.1f  похоже %.2f, на месте %.2f  %s\n", float64(n)*.15, bx, by, best, zero, kind)
		}
		old = now
	}
	cmd.Wait()
	if n := move.all + still.all; n < 100 || move.wrong*50 > move.all || still.wrong*20 > still.all || diag.wrong*10 > diag.all || slip.wrong*20 > slip.all || exact.wrong*20 > exact.all {
		t.Errorf("земля читается хуже, чем раньше")
	}
	t.Logf("идёт: %d, решил, что стоит, при каких-то из восьми клавиш %d, при тех самых %d", move.all, move.wrong, move.seen)
	t.Logf("сдвиг: %d, не понял %d, ошибся больше чем на студ %d", exact.all, exact.seen, exact.wrong)
	t.Logf("стоит: %d, не увидел %d", still.all, still.wrong)
	t.Logf("наискосок: %d, заподозрил %d, ошибся %d", diag.all, diag.seen, diag.wrong)
	t.Logf("скольжение: %d, заподозрил %d, не заметил %d", slip.all, slip.seen, slip.wrong)
}

// На той же записи: узнаётся ли земля с одного взгляда на следующий, и сходятся ли три взгляда подряд между собой.
func TestVideoPlates(t *testing.T) {
	path := os.Getenv("VIDEO")
	if path == "" {
		t.Skip("нужна VIDEO")
	}
	const w, h = 1536, 1080
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", path, "-vf", "fps=20/3,crop=1536:1080:192:0", "-pix_fmt", "rgba", "-f", "rawvideo", "-")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var list []*plate
	for buf := make([]byte, w*h*4); ; {
		if _, err := io.ReadFull(out, buf); err != nil {
			break
		}
		img := &image.RGBA{Pix: buf, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		list = append(list, (&ground{lens{image.Pt(w, h), camPitch}, img}).plate())
	}
	seen, trios, near, far := 0, 0, 0, 0
	for i := 2; i < len(list); i++ {
		a, b, c := list[i-2].seek(list[i-1], spotXY{}, 6), list[i-1].seek(list[i], spotXY{}, 6), list[i-2].seek(list[i], spotXY{}, 11)
		if b.ok() {
			seen++
		}
		if a.ok() && b.ok() && c.ok() && a.sx && a.sy && b.sx && b.sy && c.sx && c.sy {
			trios++
			if d := a.at.add(b.at).far(c.at); d > 3 {
				far++
			} else if d > 1 {
				near++
			}
		}
	}
	t.Logf("взглядов %d, узнал %d; троек %d, разошлись на 1-3 студа %d, больше %d", len(list), seen, trios, near, far)
	if seen*100 < len(list)*85 || (near+far)*100 > trios*8 {
		t.Error("узнаёт хуже, чем раньше")
	}
}
