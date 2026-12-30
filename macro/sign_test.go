//go:build kit

package main

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"testing"
	"time"
)

// Подсказки с кадров игры: три бывают у улья, а две у горшка на Pine Tree. Полоска одинаковая, поэтому различать надо по тексту.
func TestSigns(t *testing.T) {
	t.Parallel()
	e := newEngine(newSim(), Store{t.TempDir()})
	for name, own := range map[string]bool{"make": true, "make-balloon": true, "stop": true, "empty": true, "planter": false, "planter-balloon": false} {
		img := load(t, "signs/"+name+".png")
		if hintKind(img) == noHint {
			t.Errorf("%s: подсказки не видно", name)
		}
		s := signOf(img)
		if s == nil {
			t.Errorf("%s: текст не виден", name)
		} else if got := e.ownSign(s); got != own {
			t.Errorf("%s: у своего улья %v, а должно быть %v", name, got, own)
		}
	}
}

// Подсказка обмена с другим игроком: ни улей, ни пушка, и E рядом с ней нажимать нельзя.
func TestTrade(t *testing.T) {
	t.Parallel()
	img := load(t, "signs/trade.png")
	if !hasHint(img) || !isTrade(img) || hintKind(img) != noHint {
		t.Error("обмен не узнал:", hasHint(img), isTrade(img), hintKind(img))
	}
	// имя короче или длиннее: слова стоят в другом месте
	for _, d := range []image.Point{{-9, 0}, {8, 12}, {5, 14}} {
		if !isTrade(slid(img, d)) {
			t.Error("не узнал со сдвигом", d)
		}
	}
	for _, name := range []string{"make", "make-balloon", "stop", "empty", "planter", "planter-balloon"} {
		if isTrade(load(t, "signs/"+name+".png")) {
			t.Errorf("%s принял за обмен", name)
		}
	}
}

func slid(img *image.RGBA, d image.Point) *image.RGBA {
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min.Sub(d), draw.Src)
	return out
}

// Подсказка обмена выезжает не сразу. Пока она в пути, обмен в ней не узнать, но и за свой улей её принимать нельзя.
func TestTradeSliding(t *testing.T) {
	t.Parallel()
	e := newEngine(newSim(), Store{t.TempDir()})
	img := load(t, "signs/trade.png")
	for dy := -img.Bounds().Dy(); dy <= img.Bounds().Dy(); dy++ {
		s := slid(img, image.Pt(0, dy))
		if hintKind(s) != noHint && e.ownSign(signOf(s)) {
			t.Error("принял за свой улей со сдвигом", dy)
		}
	}
}

func BenchmarkTrade(b *testing.B) {
	f, _ := os.Open("testdata/signs/make.png")
	pic, _ := png.Decode(f)
	img := image.NewRGBA(pic.Bounds())
	draw.Draw(img, img.Bounds(), pic, image.Point{}, draw.Src)
	for b.Loop() {
		isTrade(img)
	}
}

// Рядом с горшком на поле висит такая же подсказка, а на поле была пауза. Персонаж не погиб, и фармить надо дальше.
func TestPlanterPause(t *testing.T) {
	t.Parallel()
	s := newSim()
	s.x, s.z, s.sellSec, s.instant = 60, 90, 20, true
	e := newEngine(s, Store{t.TempDir()})
	cfg := e.cfg
	cfg.PerField = map[string]FieldSet{"Rose": {Min: 1}}
	cfg.Sprinkler, cfg.Tokens, cfg.BagFull, cfg.Balloon = 0, false, 100, "never"
	e.cfg = cfg
	start, left := s.now, false
	s.pot = s.now.Add(time.Hour)
	s.spy = func() {
		if !left && s.now.Sub(start) > 20*time.Second {
			left = true
			away(s, 6*time.Second)
		}
	}
	if err := e.farm(cfg, "Rose"); err != nil {
		t.Error(err)
	}
	if on := s.now.Sub(start); on < 60*time.Second {
		t.Errorf("ушёл с поля через %v", on)
	}
}

// Открытый магазин тоже показывает красную подсказку, как улей, который делает мёд.
func TestShopSign(t *testing.T) {
	for name, want := range map[string]bool{"shop": true, "stop": false, "make": false, "make-balloon": false} {
		s := signOf(pngAt(t, "testdata/signs/"+name+".png"))
		if got := s != nil && s.like(shopSign()) >= signSame; got != want {
			t.Error(name, got)
		}
	}
}
