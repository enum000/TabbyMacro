package main

import (
	"image"
	"math/rand/v2"
	"testing"
)

// Сбор токенов снимает то всё окно, то только поле. Та же земля, вырезанная из таких снимков, должна сравниваться сама с
// собой: раньше точки брались не те, а иногда макрос падал.
func TestHeldCrops(t *testing.T) {
	eye := lens{image.Pt(1280, 720), camPitch}
	all := image.NewRGBA(image.Rectangle{Max: eye.size})
	rnd := rand.New(rand.NewPCG(1, 2))
	for y := 0; y < eye.size.Y; y += 6 {
		for x := 0; x < eye.size.X; x += 6 {
			c := byte(rnd.IntN(256))
			for i := range 36 {
				o := all.PixOffset(min(x+i%6, eye.size.X-1), min(y+i/6, eye.size.Y-1))
				all.Pix[o], all.Pix[o+1], all.Pix[o+2], all.Pix[o+3] = c, c/2, 255-c, 255
			}
		}
	}
	copied := func(r image.Rectangle) *image.RGBA { // как отдаёт Windows: только эта часть окна
		img := image.NewRGBA(r)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			copy(img.Pix[img.PixOffset(r.Min.X, y):], all.Pix[all.PixOffset(r.Min.X, y):][:4*r.Dx()])
		}
		return img
	}
	box := groundBox(eye)
	field := box.Union(image.Rect(100, 300, 1100, 700))
	shots := map[string]*image.RGBA{
		"окно":  all.SubImage(box).(*image.RGBA),
		"поле":  copied(field).SubImage(box).(*image.RGBA),
		"кусок": copied(box),
	}
	for a, x := range shots {
		for b, y := range shots {
			part, n := (&ground{eye, x}).stays(&ground{eye, y}, 0, 1, 0)
			if n < 100 || part < 1 {
				t.Errorf("%s и %s: на месте %.2f из %d краёв, а снимок один и тот же", a, b, part, n)
			}
		}
	}
}
