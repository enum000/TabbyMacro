package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

// frozen — игра, которая замерла с серым окном Roblox посередине.
type frozen struct {
	*sim
	c color.RGBA
}

func (s frozen) Capture(r image.Rectangle) (*image.RGBA, error) {
	img := image.NewRGBA(r)
	draw.Draw(img, r, image.NewUniform(s.c), image.Point{}, draw.Src)
	return img, nil
}

func TestScene(t *testing.T) {
	for c, want := range map[color.RGBA]string{
		{57, 59, 61, 255}:  "После ресета: движется 0%, серого окна 100%, рюкзак нет",
		{40, 140, 60, 255}: "После ресета: движется 0%, серого окна 0%, рюкзак нет",
	} {
		e := newEngine(frozen{newSim(), c}, Store{t.TempDir()})
		if got := e.scene(); got != want {
			t.Errorf("%q, а надо %q", got, want)
		}
	}
}
