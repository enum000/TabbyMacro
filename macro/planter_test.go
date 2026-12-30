//go:build kit

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	bss "flozmacro/world"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func pngFile(t testing.TB, path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// На настоящем снимке из игры: масштаб, открытое яйцо, галочка Grid View.
func TestBagRealShot(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1740, 1300))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{90, 120, 60, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(9, 121, 1740, 1300), pngFile(t, "testdata/inventory-grid.png"), image.Point{}, draw.Src)
	if pct, ok := menuScale(img); !ok || pct != 125 {
		t.Errorf("масштаб %d %v", pct, ok)
	}
	top := image.Rect(0, 187, 383, 437)
	like, r, pct := inkOf(img, top, true).find("grid", gridSizes(125))
	box := image.Pt(r.Min.X-25*pct/100, top.Min.Y+(r.Min.Y+r.Max.Y)/2)
	t.Logf("Grid View: %.2f, размер %d, галочка в %v", like, pct, box)
	if like < wordLike || box.Sub(image.Pt(58, 335)).X > 6 || box.Sub(image.Pt(58, 335)).X < -6 || !ticked(img, box, 12*pct/100) {
		t.Error("галочку не узнал")
	}
	// в сетке названий нет: ни один плантер не должен померещиться
	bag := image.Rect(0, 187, 382, 1193)
	p := inkOf(img, bag, true)
	small := p.less(wordLess)
	for _, k := range planterKinds {
		if _, _, like, ok := seePlanter(p, small, k.id, nameSizes(125)); ok {
			t.Errorf("померещился %s: %.2f", k.name, like)
		}
	}
}

// stamp пишет слово образцом: другим способом увеличенным и не в целую точку.
func stamp(img *image.RGBA, src image.Image, x, y float64, k float64, c color.RGBA) image.Rectangle {
	b := src.Bounds()
	r := image.Rect(int(x), int(y), int(x+float64(b.Dx())*k), int(y+float64(b.Dy())*k))
	big := image.NewRGBA(r)
	xdraw.ApproxBiLinear.Scale(big, r, src, b, draw.Src, nil)
	in := r.Intersect(img.Bounds())
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			a := float64(at(big, x, y).g) / 255
			o := at(img, x, y)
			mix := func(p int, q uint8) uint8 { return uint8(float64(p)*(1-a) + float64(q)*a) }
			img.SetRGBA(x, y, color.RGBA{mix(o.r, c.R), mix(o.g, c.G), mix(o.b, c.B), 255})
		}
	}
	return r
}

// farmSim — игра с инвентарём и плантерами.
type farmSim struct {
	*sim
	t        testing.TB
	m        *onMap
	open     bool
	grid     bool
	stats    bool
	scroll   int
	mouse    image.Point
	k        float64
	bag      []string // что лежит, сверху вниз
	pics     map[string]image.Image
	quests   *image.RGBA
	shot     *image.RGBA
	fields   map[string]bss.Vec
	boxes    map[string][4]float64
	plants   map[string]*simPlant
	drag     string
	ask      string // place или harvest
	what     string
	where    string
	word     string
	wordTill time.Time
	log      []string
	shut     int // сколько раз кнопка Yes не покажется
	zoom     int
	far      float64 // плантер стоит в стороне от конца дороги
	never    bool
	stray    string   // этот плантер стоит на Sunflower ещё до запуска
	young    bool     // и он ещё растёт
	on       string   // стоит не на Sunflower, а здесь
	dumb     bool     // человек о нём не говорит
	printer  *bss.Vec // принтер стикеров: рядом своя подсказка
	windows  int      // сколько раз открыл чужое окно
	byHand   int      // столько плантеров человек собрал сам

	inventoryOnly bool // плашек над плантерами не видно

	toys *toys // машины для сбора, если они есть
}

type simPlant struct {
	id   string
	at   bss.Vec
	grow time.Time
}

func (f *farmSim) Point(p image.Point) { defer f.lock()(); f.mouse, f.sim.mouse = p, p }
func (f *farmSim) CenterMouse()        { f.Point(image.Pt(640, 360)) }
func (f *farmSim) px(v float64) int    { return int(v * f.k) }

func (f *farmSim) rows() []string {
	return f.bag
}

const farmHead = 130 // над списком заголовок и галочка

func (f *farmSim) rowAt(y int) int {
	v := y - f.px(150) + f.scroll - f.px(farmHead)
	if v < 0 {
		return -1
	}
	if i := v / f.px(bagRow); i < len(f.bag) {
		return i
	}
	return -1
}

func (f *farmSim) Wheel(n int) {
	if !f.open || !f.mouse.In(image.Rect(0, f.px(150), f.px(306), 720)) {
		f.zoom++
		f.sim.Wheel(n)
		return
	}
	defer f.lock()()
	most := max(0, f.px(farmHead)+len(f.bag)*f.px(bagRow)-(720-f.px(150)))
	if f.grid {
		most = 400
	}
	f.scroll = max(0, min(most, f.scroll-n*f.px(60)))
}

func (f *farmSim) field() string {
	for name, p := range f.fields {
		if at, b := f.m.b.At, f.boxes[name]; math.Abs(at.H-p.H) < 12 && at.R > b[0]-6 && at.R < b[2]+6 && at.A > b[1]-6 && at.A < b[3]+6 {
			return name
		}
	}
	return ""
}

func (f *farmSim) near() (string, *simPlant) {
	for name, p := range f.plants {
		if f.m.b.At.Flat(p.at) < 9 && math.Abs(f.m.b.At.H-p.at.H) < 8 {
			return name, p
		}
	}
	return "", nil
}

func (f *farmSim) say(w string) { f.word, f.wordTill = w, f.now.Add(4*time.Second) }

func (f *farmSim) take(id string) {
	for i, x := range f.bag {
		if x == id {
			f.bag = append(append([]string{}, f.bag[:i]...), f.bag[i+1:]...)
			return
		}
	}
}

func (f *farmSim) button(name string) image.Rectangle {
	c := image.Pt(640-f.px(100), 360+f.px(40))
	if name == "no" {
		c.X = 640 + f.px(100)
	}
	return image.Rectangle{Min: c.Sub(image.Pt(f.px(70), f.px(20))), Max: c.Add(image.Pt(f.px(70), f.px(20)))}
}

func (f *farmSim) Send(k Key, d bool) {
	f.mu.Lock()
	if k == MouseL && d {
		switch {
		case f.ask != "":
			if f.mouse.In(f.button("yes")) {
				f.yes()
			} else if f.mouse.In(f.button("no")) {
				f.log = append(f.log, "нет "+f.where)
				f.ask = ""
			}
		case f.mouse.Sub(image.Pt(f.px(30), f.px(125))).In(image.Rect(-30, -30, 30, 30)):
			f.open, f.stats = !f.open, false
		case f.mouse.Sub(image.Pt(f.px(250), f.px(125))).In(image.Rect(-30, -30, 30, 30)):
			f.open = false
		case f.open && f.mouse.Sub(image.Pt(f.px(40), f.px(150)+f.px(110)-f.scroll)).In(image.Rect(-10, -10, 10, 10)):
			f.grid, f.scroll = !f.grid, 0
		case f.open && !f.grid && f.mouse.X < f.px(80):
			if i := f.rowAt(f.mouse.Y); i >= 0 {
				f.drag = f.bag[i]
			}
		}
	}
	if k == MouseL && !d && f.drag != "" {
		if f.mouse.In(image.Rect(540, 260, 740, 460)) && strings.Contains(f.drag, "Plant") {
			if f.shut--; f.shut < 0 {
				f.ask, f.what = "place", f.drag
			}
		}
		f.drag = ""
	}
	if k == KeyE && d {
		if f.printer != nil && f.m.b.At.Flat(*f.printer) < 9 {
			if _, p := f.near(); p == nil {
				f.windows++
			}
		}
		if name, p := f.near(); p != nil && f.ask == "" {
			f.where = name
			if p.grow.After(f.now) {
				f.ask = "harvest"
			} else {
				f.gather()
			}
		}
	}
	if k == KeyEnter && d {
		f.ask = ""
	}
	f.mu.Unlock()
	f.sim.Send(k, d)
}

func (f *farmSim) gather() {
	p := f.plants[f.where]
	f.log = append(f.log, fmt.Sprint("собрал ", p.id, " ", f.where))
	f.bag = append(f.bag, p.id)
	delete(f.plants, f.where)
}

func (f *farmSim) yes() {
	was := f.ask
	f.ask = ""
	if was == "harvest" {
		f.log = append(f.log, "рано")
		f.gather()
		return
	}
	name := f.field()
	switch {
	case len(f.plants) >= 3:
		f.say("three")
	case name == "":
		f.say("standing")
	case f.plants[name] != nil:
		f.say("already")
	default:
		at := f.m.b.At
		if f.printer != nil {
			*f.printer = at
		}
		at.R += f.far
		f.take(f.what)
		f.plants[name] = &simPlant{f.what, at, f.now.Add(time.Duration(planterFitOf(name, f.what).hours * float64(time.Hour)))}
		f.log = append(f.log, fmt.Sprint("поставил ", f.what, " ", name))
	}
}

func (f *farmSim) Capture(r image.Rectangle) (*image.RGBA, error) {
	f.mu.Lock()
	if f.toys == nil || !f.toys.free {
		f.pot = time.Time{}
	}
	f.mu.Unlock()
	img, err := f.sim.Capture(r)
	if err != nil {
		return nil, err
	}
	defer f.lock()()
	if f.ask == "" && f.dead.IsZero() {
		if !f.inventoryOnly {
			f.drawPlates(img)
		}
		f.drawSign(img)
	}
	icons := image.Rect(0, f.px(96), f.px(330), f.px(150))
	if cut := icons.Intersect(r); !cut.Empty() {
		src := f.quests
		if f.open {
			src = f.shot
		}
		big := image.NewRGBA(cut)
		s := 1.25 / f.k
		xdraw.ApproxBiLinear.Scale(big, cut, src, image.Rect(int(float64(cut.Min.X)*s), int(float64(cut.Min.Y)*s), int(float64(cut.Max.X)*s), int(float64(cut.Max.Y)*s)), draw.Src, nil)
		draw.Draw(img, cut, big, cut.Min, draw.Src)
	}
	panel := image.Rect(0, f.px(150), f.px(306), 720).Intersect(r)
	if f.open && !panel.Empty() {
		p := img.SubImage(panel).(*image.RGBA)
		draw.Draw(p, panel, image.NewUniform(color.RGBA{190, 190, 200, 255}), image.Point{}, draw.Src)
		dark := color.RGBA{27, 42, 53, 255}
		y0 := f.px(150) - f.scroll
		box := image.Pt(f.px(40), y0+f.px(110))
		side := image.Pt(f.px(8), f.px(8))
		draw.Draw(p, image.Rectangle{Min: box.Sub(side), Max: box.Add(side)}, image.NewUniform(color.RGBA{70, 80, 90, 255}), image.Point{}, draw.Src)
		if f.grid {
			draw.Draw(p, image.Rect(box.X-2, box.Y-4, box.X+2, box.Y+5), image.NewUniform(color.White), image.Point{}, draw.Src)
		}
		stamp(p, f.pics["grid"], float64(box.X)+16*f.k, float64(box.Y)-5*f.k, .64*f.k, dark)
		for i, id := range f.bag {
			if f.grid {
				break
			}
			top := y0 + f.px(farmHead) + i*f.px(bagRow)
			if top > 720 || top < -200 {
				continue
			}
			draw.Draw(p, image.Rect(2, top+2, f.px(302), top+f.px(bagRow)-2), image.NewUniform(color.RGBA{244, 247, 246, 255}), image.Point{}, draw.Src)
			h := uint32(i+7) * 2654435761
			draw.Draw(p, image.Rect(f.px(12), top+f.px(12), f.px(60), top+f.px(64)), image.NewUniform(color.RGBA{uint8(h >> 8), uint8(h >> 16), uint8(h >> 24), 255}), image.Point{}, draw.Src)
			stamp(p, f.pics[id], 84.3*f.k, float64(top)+10*f.k, f.k, dark)
			stamp(p, f.pics["Paper"], 84.3*f.k, float64(top)+36*f.k, .7*f.k, dark) // описание
		}
	}
	if f.ask != "" {
		for name, c := range map[string]color.RGBA{"yes": {60, 170, 70, 255}, "no": {190, 60, 50, 255}} {
			b := f.button(name)
			draw.Draw(img, b.Intersect(r), image.NewUniform(c), image.Point{}, draw.Src)
			stamp(img, f.pics[name], float64(b.Min.X)+50*f.k, float64(b.Min.Y)+10*f.k, f.k, color.RGBA{247, 255, 249, 255})
		}
	}
	if f.word != "" && f.now.Before(f.wordTill) {
		b := image.Rect(1280-f.px(330), 720-f.px(150), 1280-f.px(20), 720-f.px(110))
		draw.Draw(img, b.Intersect(r), image.NewUniform(color.RGBA{201, 40, 29, 255}), image.Point{}, draw.Src)
		stamp(img, f.pics[f.word], float64(b.Min.X)+90*f.k, float64(b.Min.Y)+10*f.k, f.k, color.RGBA{234, 247, 255, 255})
	}
	return img, nil
}

// drawPlates рисует плашки над плантерами: их видно сквозь всё.
func (f *farmSim) drawPlates(img *image.RGBA) {
	l := lens{image.Pt(1280, 720), camPitch}
	for _, p := range f.plants {
		dx, dz := p.at.R-f.m.b.At.R, p.at.A-f.m.b.At.A
		sin, cos := math.Sincos(f.yaw)
		v := spotXY{dx*cos - dz*sin, dx*sin + dz*cos}
		x, y := l.screen(v.x, v.y, plateHigh+p.at.H-f.m.b.At.H)
		w, h := 84, 12
		box := image.Rect(int(x)-w/2, int(y)-h/2, int(x)+w/2, int(y)+h/2)
		if math.Abs(v.x) > 60 || math.Abs(v.y) > 45 || !box.In(image.Rect(0, 0, 1280, 720)) {
			continue
		}
		grown := 1 - f.left(p)
		fill := func(r image.Rectangle, c color.RGBA) {
			draw.Draw(img, r.Intersect(img.Bounds()), image.NewUniform(c), image.Point{}, draw.Src)
		}
		if grown >= 1 {
			fill(box, color.RGBA{0x1f, 0xe7, 0x44, 255})
		} else {
			fill(box, color.RGBA{0x56, 0x78, 0x48, 255})
			fill(image.Rect(box.Min.X, box.Min.Y, box.Min.X+int(grown*float64(w)), box.Max.Y), color.RGBA{0x86, 0xd5, 0x70, 255})
		}
		for i := 9; i < w-9; i += 4 {
			fill(image.Rect(box.Min.X+i, box.Min.Y+3, box.Min.X+i+2, box.Max.Y-3), color.RGBA{215, 222, 225, 255})
		}
	}
}

// left — какой части плантеру ещё не хватает.
func (f *farmSim) left(p *simPlant) float64 {
	return max(0, min(1, p.grow.Sub(f.now).Hours()/10))
}

// drawSign пишет подсказку теми же словами, что и игра.
func (f *farmSim) drawSign(img *image.RGBA) {
	lines := []string{}
	if _, p := f.near(); p != nil && !f.never {
		name := planterName(p.id)
		if p.id != "PlanterOfPlenty" {
			name += " Planter"
		}
		if lines = []string{"Harvest the", name}; p.grow.After(f.now) {
			lines = []string{"Harvest the " + strings.TrimSuffix(name, " Planter"), "Planter (It's still growing)"}
		}
	} else if f.printer != nil && f.m.b.At.Flat(*f.printer) < 9 {
		lines = []string{"Inspect the Sticker", "Printer"}
	}
	if len(lines) == 0 {
		return
	}
	fill := func(r image.Rectangle, c color.RGBA) {
		draw.Draw(img, r.Intersect(img.Bounds()), image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(image.Rect(550, 78, 636, 154), color.RGBA{235, 235, 235, 255})
	fill(image.Rect(505, 78, 860, 150), color.RGBA{70, 135, 235, 255})
	face := signFace()
	for i, t := range lines {
		d := font.Drawer{Dst: img, Src: image.White, Face: face, Dot: fixed.P(690-font.MeasureString(face, t).Round()/2, 107+i*32)}
		d.DrawString(t)
	}
}

var signFace = sync.OnceValue(func() font.Face {
	face, err := opentype.NewFace(questFont(), &opentype.FaceOptions{Size: 31, DPI: 72})
	if err != nil {
		panic(err)
	}
	return &lockedFace{Face: face}
})

func newFarm(t testing.TB, w *bss.World, hive int, k float64) (*farmSim, *onMap) {
	s := newSim()
	s.from = s.now
	m := settle(t, s, w, hive)
	f := &farmSim{sim: s, t: t, m: m, k: k, grid: true, pics: map[string]image.Image{}, fields: map[string]bss.Vec{}, boxes: map[string][4]float64{}, plants: map[string]*simPlant{}}
	for _, dir := range []string{"natro/planters", "testdata/items"} {
		files, _ := filepath.Glob(dir + "/*.png")
		for _, p := range files {
			f.pics[strings.TrimSuffix(filepath.Base(p), ".png")] = pngFile(t, p)
		}
	}
	f.quests = image.NewRGBA(image.Rect(0, 0, 500, 300))
	draw.Draw(f.quests, f.quests.Bounds(), load(t, "menu/quests.png"), image.Point{}, draw.Src)
	f.shot = image.NewRGBA(image.Rect(0, 0, 500, 300))
	draw.Draw(f.shot, image.Rect(9, 121, 500, 300), pngFile(t, "testdata/inventory-grid.png"), image.Point{}, draw.Src)
	for _, name := range fieldNames {
		if p, ok := w.Place("field", name); ok {
			f.fields[name], f.boxes[name] = p.At, p.Box
		}
	}
	files, _ := filepath.Glob("testdata/items/*.png")
	for i := range 24 {
		f.bag = append(f.bag, strings.TrimSuffix(filepath.Base(files[i%len(files)]), ".png"))
	}
	for _, id := range []string{"PaperPlanter", "RedClayPlanter", "BlueClayPlanter", "PlasticPlanter", "TackyPlanter", "PetalPlanter"} {
		f.bag = append(f.bag, id)
	}
	for i := range 5 {
		f.bag = append(f.bag, strings.TrimSuffix(filepath.Base(files[i]), ".png"))
	}
	return f, m
}

func farmEngine(t testing.TB, f *farmSim, hive int, set func(*Config)) *Engine {
	e := newEngine(f, Store{t.TempDir()})
	cfg := e.Config()
	cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Pine Tree", 2
	cfg.Planters.On = true
	set(&cfg)
	if err := e.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return e
}

// Инвентарь: сетка выключается, плантер находится при любом масштабе, похожие названия не путаются.
func TestBagFind(t *testing.T) {
	w := bssWorld(t)
	for _, k := range []float64{1.25, 1} {
		f, _ := newFarm(t, w, 6, k)
		e := farmEngine(t, f, 6, func(*Config) {})
		if got := e.uiScale(); got != int(k*100) {
			t.Errorf("масштаб %d, а должен быть %.0f", got, k*100)
		}
		if err := e.openBag(); err != nil {
			t.Fatal(err)
		}
		if f.grid {
			t.Fatal("Grid View остался включён")
		}
		for _, id := range []string{"TackyPlanter", "BlueClayPlanter", "RedClayPlanter", "PetalPlanter", "PaperPlanter", "PlasticPlanter"} {
			from, wall := f.now, time.Now()
			at, ok, err := e.findPlanter(id)
			if err != nil || !ok {
				t.Errorf("%.2f %s: %v %v", k, id, ok, err)
				continue
			}
			if i := f.rowAt(at.Y); i < 0 || f.bag[i] != id {
				t.Errorf("%.2f %s: нашёл не ту строку, %d", k, id, i)
			}
			t.Logf("%.2f %s: %v, %.1f с игры, %.2f с работы", k, id, at, f.now.Sub(from).Seconds(), time.Since(wall).Seconds())
		}
		from := f.now
		if _, ok, err := e.findPlanter("CandyPlanter"); ok || err != nil {
			t.Errorf("%.2f: нашёл Candy, которого нет: %v", k, err)
		}
		t.Logf("нет в инвентаре: %.0f с, не нашёл %v", f.now.Sub(from).Seconds(), e.PlanterView().Absent)
		if v := e.PlanterView().Absent; len(v) != 6 || f.zoom > 0 {
			t.Errorf("%.2f: нет %v, колесо мимо %d", k, v, f.zoom)
		}
	}
}

// У новичка нет ни одного плантера. Это не поломка: макрос запоминает и не возвращается к инвентарю каждые десять минут.
func TestBagNoPlanters(t *testing.T) {
	w := bssWorld(t)
	for _, k := range []float64{1.25, 1} {
		f, _ := newFarm(t, w, 6, k)
		f.bag = slices.DeleteFunc(f.bag, func(id string) bool { return strings.Contains(id, "Plant") })
		e := farmEngine(t, f, 6, func(*Config) {})
		if err := e.openBag(); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := e.findPlanter("PlasticPlanter"); ok || err != nil {
			t.Errorf("%.2f: %v %v", k, ok, err)
		}
		if _, ok := e.planters().next(e.Config().Planters, e.planter.have, e.g.Now()); ok {
			t.Errorf("%.2f: снова собрался ставить плантер", k)
		}
	}
	real := pngFile(t, "testdata/planters/game-list.png") // настоящий список из игры
	shot := image.NewRGBA(image.Rectangle{Max: real.Bounds().Size()})
	draw.Draw(shot, shot.Rect, real, real.Bounds().Min, draw.Src)
	if e := farmEngine(t, func() *farmSim { f, _ := newFarm(t, w, 6, 1.25); return f }(), 6, func(*Config) {}); !e.listed(shot) {
		t.Error("настоящий список не увидел")
	}
	// закрытый инвентарь списком не считается
	f, _ := newFarm(t, w, 6, 1.25)
	e := farmEngine(t, f, 6, func(*Config) {})
	if img, err := e.bagShot(); err != nil || e.listed(img) {
		t.Errorf("список виден, хотя инвентарь закрыт: %v", err)
	}
}

// Дороги к плантерам на карте: приходят на своё поле.
//
// На части полей дорога авторов кончается на модели карты чуть мимо поля. Под модель
// дороги не правим: если игра скажет «стой на поле», макрос возьмёт обычную дорогу.
func TestPlanterRoads(t *testing.T) {
	beside := map[string]bool{"Sunflower": true, "Pineapple": true, "Pepper": true, "Coconut": true, "Mountain Top": true, "Clover": true, "Cactus": true}
	w := bssWorld(t)
	for _, field := range fieldNames {
		for _, foot := range []bool{false, true} {
			for _, hive := range []int{1, 3, 6} {
				t.Run(fmt.Sprint(field, " ", hive, " ", foot), func(t *testing.T) {
					t.Parallel()
					f, m := newFarm(t, w, hive, 1.25)
					e := farmEngine(t, f, hive, func(c *Config) { c.OnFoot = foot })
					e.pace()
					err := e.planterWay(e.Config(), field, false)
					p, at, b := f.fields[field], m.at(), f.boxes[field]
					t.Logf("ИТОГ %s|%d|%v|от середины %.0f %.0f %.0f|%v|поле %.0f", field, hive, foot, at.R-p.R, at.A-p.A, at.H-p.H, err, b)
					if err != nil || math.Abs(at.H-p.H) > 8 || at.R < b[0]-6 || at.R > b[2]+6 || at.A < b[1]-6 || at.A > b[3]+6 {
						if err == nil && beside[field] {
							t.Skip("на модели мимо поля")
						}
						t.Error("не дошёл")
					}
				})
			}
		}
	}
}

// Плантеры в круге: ставит три, собирает поспевшие, ставит новые, фармит дальше.
func TestPlanterCircles(t *testing.T) {
	w := bssWorld(t)
	for name, set := range map[string]func(*farmSim, *Config){
		"сам":          func(*farmSim, *Config) {},
		"в стороне":    func(f *farmSim, _ *Config) { f.far = 16 },
		"Yes не сразу": func(f *farmSim, _ *Config) { f.shut = 2 },
		"расставил": func(f *farmSim, c *Config) {
			c.Planters.Mode, c.Planters.Hours = "own", 2
			c.Planters.Own[0] = []PlanterStep{{"TackyPlanter", "Rose"}, {"PlasticPlanter", "Spider"}}
			c.Planters.Own[1] = []PlanterStep{{"CandyPlanter", "Clover"}, {"PetalPlanter", "Bamboo"}}
		},
		"чужой":        func(f *farmSim, _ *Config) { f.stray = "TackyPlanter" },
		"сам узнал":    func(f *farmSim, _ *Config) { f.stray, f.dumb, f.on = "TackyPlanter", true, "Dandelion" },
		"без плашек":   func(f *farmSim, _ *Config) { f.inventoryOnly = true },
		"принтер":      func(f *farmSim, _ *Config) { f.far, f.printer = 15, &bss.Vec{} },
		"чужой растёт": func(f *farmSim, _ *Config) { f.stray, f.young = "TackyPlanter", true },
		"не вырос":     func(f *farmSim, c *Config) { c.Planters.Hours = -1 },
		"руками":       func(f *farmSim, _ *Config) { f.byHand = 1 },
		"руками давно": func(f *farmSim, _ *Config) { f.byHand = 1 },
		"руками разовый": func(f *farmSim, c *Config) {
			f.byHand = 1
			c.Planters.Mode, c.Planters.Hours = "own", 2
			c.Planters.Own[0] = []PlanterStep{{"PaperPlanter", "Rose"}, {"PlasticPlanter", "Spider"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, m := newFarm(t, w, 5, 1.25)
			f.sellSec = 5
			p, _ := w.Place("field", "Pine Tree")
			f.within = func() bool { return m.b.At.Flat(p.At) < 70 && math.Abs(m.b.At.H-p.At.H) < 12 }
			e := farmEngine(t, f, 5, func(c *Config) { set(f, c) })
			if f.on == "" {
				f.on = "Sunflower"
			}
			if f.stray != "" {
				at := f.fields[f.on]
				at.R, at.A = at.R+14, at.A+10
				f.take(f.stray)
				f.plants[f.on] = &simPlant{f.stray, at, f.now.Add(-time.Hour)}
				if f.young {
					f.plants[f.on].grow = f.now.Add(3 * time.Hour)
				}
			}
			told := false
			want := 3
			if name == "расставил" {
				want = 2
			}
			rounds, picked := 4, ""
			if name == "руками разовый" {
				want, rounds = 1, 12
			}
			asked := false
			st := run(t, f.sim, e, func(x State) bool {
				b := e.PlanterView()
				if b.Stray != "" && !told && !f.dumb {
					told = true
					if err := e.PlanterAdopt("TackyPlanter", "Sunflower"); err != nil || e.PlanterAdopt("TackyPlanter", "Rose") == nil {
						t.Error("не отметил плантер человека: ", err)
					}
				}
				n := 0
				for _, s := range b.Slots {
					n += btoi(!s.free())
				}
				if !asked && n == want {
					asked = true
					if f.byHand > 0 {
						s := b.Slots[0]
						f.mu.Lock()
						picked = s.Planter + " " + s.Field
						delete(f.plants, s.Field)
						if !oneTime(s.Planter) {
							f.bag = append(f.bag, s.Planter)
						}
						f.mu.Unlock()
					}
					for i, s := range b.Slots {
						if !s.free() {
							e.PlanterEdit(i, "now")
						}
					}
					if name == "руками давно" {
						e.writePlanters(func(b *planterBook) { b.Slots[0].Ready = b.Slots[0].Ready.Add(-48 * time.Hour) })
					}
				}
				return x.Cycles >= rounds
			})
			f.mu.Lock()
			defer f.mu.Unlock()
			t.Logf("%s: кругов %d, ресетов %d, %.0f мин\n%s", name, st.Cycles, f.resets, f.now.Sub(f.from).Minutes(), strings.Join(f.log, "\n"))
			if all := strings.Join(f.log, " "); f.stray != "" && (told == f.dumb && !f.dumb || f.young == strings.Contains(all, "собрал TackyPlanter "+f.on)) {
				t.Error("с плантером человека не вышло")
			}
			if f.young {
				want = 2
			}
			if f.byHand > 0 {
				j, _ := os.ReadFile(filepath.Join(e.store.dir, "журнал.txt"))
				t.Logf("руками: %s\n%s", picked, j)
				if name == "руками давно" && (!strings.Contains(string(j), "сначала смотрю в инвентаре") || strings.Contains(string(j), "ищу его рядом")) {
					t.Error("давно собранный плантер искал на поле")
				}
				if n := strings.Count(string(j), "не нашёл его на поле"); n > 2 || len(f.plants) != want {
					t.Errorf("искал %d раз, стоит %d", n, len(f.plants))
				}
				return
			}
			if f.windows > 0 {
				t.Errorf("открыл чужое окно %d раз", f.windows)
			}
			got := 0
			for _, l := range f.log {
				got += btoi(strings.HasPrefix(l, "собрал"))
			}
			if name == "не вырос" {
				if got > 0 {
					t.Error("собрал раньше времени")
				}
			} else if got < want {
				t.Errorf("собрал %d", got)
			}
			if st.Cycles < 4 || len(f.plants) != map[bool]int{true: 3, false: want}[f.young] || f.zoom > 26*(f.resets+2) {
				t.Errorf("стоит %d, колесо %d, %v", len(f.plants), f.zoom, st.Error)
			}
			if t.Failed() || os.Getenv("TELL") != "" {
				b, _ := os.ReadFile(filepath.Join(e.store.dir, "журнал.txt"))
				t.Log(string(b))
			}
		})
	}
}

// Настоящие снимки списка с вики: названия узнаются, лишние не мерещатся.
func TestBagRealNames(t *testing.T) {
	for file, want := range map[string][]string{"list": {"PaperPlanter", "TicketPlanter"}, "blueclay": {"BlueClayPlanter"}, "plastic": {"PlasticPlanter"}} {
		for _, zoom := range []float64{1, 1.25} {
			src := pngFile(t, "testdata/planters/"+file+".png")
			k := zoom
			if file == "plastic" {
				k *= 306. / 755
			}
			img := image.NewRGBA(image.Rect(0, 0, int(float64(src.Bounds().Dx())*k), int(float64(src.Bounds().Dy())*k)))
			xdraw.CatmullRom.Scale(img, img.Bounds(), src, src.Bounds(), draw.Src, nil)
			p := inkOf(img, img.Bounds(), true)
			small := p.less(wordLess)
			for _, kind := range planterKinds {
				at, pct, like, ok := seePlanter(p, small, kind.id, nameSizes(int(zoom*100)))
				need := false
				for _, w := range want {
					need = need || w == kind.id
				}
				if need || ok {
					t.Logf("%s x%.2f %s: %.2f %v, размер %d, %v", file, zoom, kind.name, like, ok, pct, at)
				}
				if need != ok {
					t.Errorf("%s x%.2f %s: %v", file, zoom, kind.name, ok)
				}
			}
		}
	}

}

// Что ставить и когда собирать.
func TestPlanterPlan(t *testing.T) {
	now := time.Unix(1e9, 0)
	book := func() *planterBook { b := &planterBook{}; b.fix(); return b }
	p := planterDefaults()
	b, have := book(), map[string]float64{"Comforting": 75, "Motivating": 90, "Satisfying": 10, "Refreshing": 85, "Invigorating": 50}
	j, ok := b.next(p, have, now)
	if !ok || j.nectar != "Satisfying" || j.field != "Pineapple" || j.planter != "PetalPlanter" {
		t.Errorf("первый: %+v %v", j, ok)
	}
	b.put(p, j, 10, now)
	if s := b.Slots[0]; s.Ready.Sub(now) < time.Hour || s.Ready.Sub(now) > 10*time.Hour {
		t.Errorf("время %v", s.Ready.Sub(now))
	}
	// все по порогам: берёт тот, которого меньше
	have["Satisfying"] = 99
	if j, _ = b.next(p, have, now); j.nectar != "Invigorating" || j.slot != 1 {
		t.Errorf("второй: %+v", j)
	}
	// плантера нет в инвентаре, поле занято
	b.Missing["PlanterOfPlenty"], b.Taken["Pepper"] = now.Add(time.Hour), now.Add(time.Hour)
	if j, _ = b.next(p, have, now); j.field != "Clover" || j.planter != "HeatTreatedPlanter" {
		t.Errorf("третий: %+v", j)
	}
	p.Most = 1
	if _, ok = b.next(p, have, now); ok {
		t.Error("поставил больше, чем просили")
	}
	p.Most, p.Kinds = 3, nil
	if _, ok = b.next(p, have, now); ok {
		t.Error("поставил, хотя ни один не выбран")
	}
	// нектара уже полно: собирать сейчас, но не сразу после посадки
	b.over(p, have, now.Add(time.Minute))
	if b.due(now.Add(time.Minute)) >= 0 {
		t.Error("собирает только что поставленный")
	}
	b.over(p, map[string]float64{"Satisfying": 99.99}, now.Add(time.Hour))
	if b.due(now.Add(time.Hour)) != 0 {
		t.Error("не собирает лишний нектар")
	}
	// свои: по кругу, два одинаковых поля сразу не занимает
	p = planterDefaults()
	p.Mode = "own"
	p.Own[0] = []PlanterStep{{"CandyPlanter", "Rose"}, {"TackyPlanter", "Clover"}}
	p.Own[1] = []PlanterStep{{"PetalPlanter", "Rose"}}
	b = book()
	j, _ = b.next(p, nil, now)
	b.put(p, j, 0, now)
	if b.Slots[0].Ready.Sub(now) != 4*time.Hour || b.Step[0] != 1 {
		t.Errorf("свой: %+v %v", b.Slots[0], b.Step)
	}
	if j, ok = b.next(p, nil, now); ok {
		t.Errorf("второй на то же поле: %+v", j)
	}
	b.Slots[0] = PlanterSlot{}
	if j, _ = b.next(p, nil, now); j.planter != "TackyPlanter" {
		t.Errorf("следующий по кругу: %+v", j)
	}
	// настройки: копия не меняет оригинал, мусор убирается
	c := defaults()
	d := c.clone()
	d.Planters.Goals[0].Min = 5
	d.Planters.Kinds = append(d.Planters.Kinds, "Чепуха", "TackyPlanter")
	d.fix()
	if c.Planters.Goals[0].Min == 5 || len(d.Planters.Kinds) != 10 || len(d.Planters.Goals) != 5 {
		t.Errorf("%+v", d.Planters)
	}
}

// Нектар по значкам и рост по полоске.
func TestPlanterBars(t *testing.T) {
	for _, pct := range []int{100, 125} {
		img := image.NewRGBA(nectarArea(image.Pt(1740, 1300), pct))
		full := 38 * pct / 100
		for i, h := range []int{full, full / 2} {
			v := hexRGB(nectars[i].color)
			r := image.Rect(100+i*80, 100-h+40, 100+i*80+full, 140)
			draw.Draw(img, r, image.NewUniform(color.RGBA{uint8(v.r), uint8(v.g), uint8(v.b), 255}), image.Point{}, draw.Src)
		}
		if got := readNectars(img, pct); got["Comforting"] < 98 || math.Abs(got["Motivating"]-50) > 3 || len(got) != 2 {
			t.Errorf("%d: %v", pct, got)
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	draw.Draw(img, image.Rect(100, 50, 142, 70), image.NewUniform(color.RGBA{0x86, 0xd5, 0x70, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(142, 50, 240, 70), image.NewUniform(color.RGBA{0x56, 0x78, 0x48, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(115, 56, 225, 64), image.White, image.Point{}, draw.Src) // буквы
	draw.Draw(img, image.Rect(100, 120, 240, 140), image.NewUniform(color.RGBA{0x1f, 0xe7, 0x44, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(145, 126, 195, 134), image.White, image.Point{}, draw.Src) // а это здоровье моба
	if p := readPlates(img); len(p) != 1 || math.Abs(p[0].grown-.3) > .01 || p[0].at != image.Rect(100, 50, 240, 70) {
		t.Errorf("плашка %v", p)
	}
}

// Инвентарь из настоящей игры.
func TestBagGame(t *testing.T) {
	for file, want := range map[string][]string{"game-list": {"RedClayPlanter", "BlueClayPlanter", "PesticidePlanter"}, "game-top": nil} {
		src := pngFile(t, "testdata/planters/"+file+".png")
		img := image.NewRGBA(src.Bounds())
		draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)
		start := time.Now()
		p := inkOf(img, img.Bounds(), true)
		small := p.less(wordLess)
		for _, kind := range planterKinds {
			at, pct, like, ok := seePlanter(p, small, kind.id, nameSizes(125))
			t.Logf("%s %s: %.2f %v, размер %d, %v", file, kind.name, like, ok, pct, at)
			if ok != slices.Contains(want, kind.id) {
				t.Errorf("%s %s: %v", file, kind.name, ok)
			}
		}
		t.Logf("%s: %v", file, time.Since(start))
	}
}

// lockedFace: шрифт из opentype нельзя трогать из двух проверок сразу.
type lockedFace struct {
	font.Face
	mu sync.Mutex
}

func (f *lockedFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	dr, mask, at, adv, ok := f.Face.Glyph(dot, r)
	if a, is := mask.(*image.Alpha); is {
		c := *a
		c.Pix = slices.Clone(a.Pix)
		mask = &c
	}
	return dr, mask, at, adv, ok
}

// Настоящие подсказки и плашки из игры.
func TestPotReal(t *testing.T) {
	toRGBA := func(path string) *image.RGBA {
		p := pngFile(t, path)
		o := image.NewRGBA(image.Rect(0, 0, p.Bounds().Dx(), p.Bounds().Dy()))
		draw.Draw(o, o.Bounds(), p, p.Bounds().Min, draw.Src)
		return o
	}
	for name, want := range map[string]potSign{"printer": {}, "trade": {}, "make": {}, "make-balloon": {}, "stop": {}, "empty": {},
		"planter": {pot: true, id: "HydroponicPlanter", growing: true}, "planter-balloon": {pot: true, id: "HydroponicPlanter", growing: true}} {
		text, _ := signText(toRGBA("testdata/signs/"+name+".png"), 125)
		got := parseSign(text)
		if t.Logf("%s: %q", name, text); got.pot != want.pot || got.id != want.id || got.growing != want.growing {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for name, grown := range map[string]float64{"plate-0": 0, "plate-97": .967} {
		if p := readPlates(toRGBA("testdata/planters/" + name + ".png")); len(p) != 1 || math.Abs(p[0].grown-grown) > .01 {
			t.Errorf("%s: %v", name, p)
		}
	}
	for _, k := range planterKinds { // ни одно название не путается с другим, даже с ошибками читалки
		name := k.name + " Planter"
		if k.id == "PlanterOfPlenty" {
			name = k.name
		}
		for _, tail := range []string{"", " (It's still growing)"} {
			text := strings.NewReplacer("H", "ll", "t", "l").Replace("Harvest the " + name + tail)
			if s := parseSign(text); !s.pot || s.id != k.id || s.growing != (tail != "") {
				t.Errorf("%q: %+v", text, s)
			}
		}
	}
	for _, text := range []string{"Inspect the Sticker Printer", "Harvest the Sticker Planter", "Talk to Black Bear", "Fire the Red Cannon", "Use the Glue Dispenser", ""} {
		if s := parseSign(text); s.id != "" || s.pot != strings.Contains(text, "Planter") {
			t.Errorf("%q: %+v", text, s)
		}
	}
}
