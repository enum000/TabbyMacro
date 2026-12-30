package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"math"
	"time"
)

// Что сбор по таймеру читает с экрана: значок усиленного поля, доску Memory Match и кнопку Keep.

// --- значок усиленного поля ---

// boosts.png — значки полей с вики игры, по 47 пикселей, в этом порядке. В игре они такие же, на жёлтом квадрате.
//
//go:embed pictures/boosts.png
var boostsPNG []byte

var boostIcons = []string{"Sunflower", "Dandelion", "Pineapple", "Spider", "Clover", "Pumpkin", "Cactus", "Blue Flower", "Bamboo", "Pine Tree", "Stump", "Mushroom", "Strawberry", "Rose", "Pepper"}

var boostBack = rgb{216, 197, 95}

const (
	boostTop, boostLow = 3, 30 // ниже справа число, сверху край
	boostLike          = .84   // на настоящих значках из игры сходство от .96, у чужих не больше .76
)

// boostArt — три цвета каждой точки верхней части значка, уже на жёлтом фоне и без среднего.
var boostArt = func() map[string][3][]float64 {
	img, err := png.Decode(bytes.NewReader(boostsPNG))
	if err != nil {
		panic(err)
	}
	out := map[string][3][]float64{}
	for i, name := range boostIcons {
		var v [3][]float64
		for y := boostTop; y < boostLow; y++ {
			for x := 2; x < iconSize-2; x++ {
				r, g, b, a := img.At(img.Bounds().Min.X+i*iconSize+x, img.Bounds().Min.Y+y).RGBA() // цвета уже умножены на прозрачность
				k := 1 - float64(a)/0xffff
				for c, p := range [3]float64{float64(r)/257 + k*float64(boostBack.r), float64(g)/257 + k*float64(boostBack.g), float64(b)/257 + k*float64(boostBack.b)} {
					v[c] = append(v[c], p)
				}
			}
		}
		out[name] = v
	}
	return out
}()

// boostAlike — сходство трёх цветов вместе, от -1 до 1.
func boostAlike(a, b [3][]float64) float64 {
	var ab, aa, bb float64
	for c := range a {
		var ma, mb float64
		n := float64(len(a[c]))
		for i := range a[c] {
			ma, mb = ma+a[c][i]/n, mb+b[c][i]/n
		}
		for i := range a[c] {
			p, q := a[c][i]-ma, b[c][i]-mb
			ab, aa, bb = ab+p*q, aa+p*p, bb+q*q
		}
	}
	if aa < 1 || bb < 1 {
		return 0
	}
	return ab / math.Sqrt(aa*bb)
}

// readBoost: какое из полей усилено бустером. img — ряд значков слева вверху. Пусто, если уверенности нет.
func readBoost(img *image.RGBA, fields []string) string {
	b := img.Bounds()
	if b.Dy() < iconSize {
		return ""
	}
	name, best, next := "", 0.0, 0.0
	for i := 0; ; i++ {
		left := b.Min.X + int(iconPitch*float64(i)+.5)
		if left+iconSize > b.Max.X {
			break
		}
		if !boostYellow(img, left, b.Min.Y) { // от ветров и кубиков квадрат другого цвета
			continue
		}
		var v [3][]float64
		for y := boostTop; y < boostLow; y++ {
			for x := 2; x < iconSize-2; x++ {
				c := at(img, left+x, b.Min.Y+y)
				v[0], v[1], v[2] = append(v[0], float64(c.r)), append(v[1], float64(c.g)), append(v[2], float64(c.b))
			}
		}
		for _, f := range fields {
			switch like := boostAlike(v, boostArt[f]); {
			case like > best:
				if f != name {
					next = best
				}
				name, best = f, like
			case f != name:
				next = max(next, like)
			}
		}
	}
	if best < boostLike || best-next < .06 {
		return ""
	}
	return name
}

// boostYellow: низ квадрата жёлтый, как у бустера. Границы цвета из Natro, с запасом.
func boostYellow(img *image.RGBA, x, y int) bool {
	n := 0
	for i := 1; i <= 5; i++ {
		c := at(img, x+i, y+iconSize-3)
		n += btoi(c.r >= 170 && c.r <= 240 && c.g >= 150 && c.g <= 220 && c.b >= 40 && c.b <= 125)
	}
	return n >= 4
}

// --- кнопка Keep ---

// keepWord — белые точки слова Keep, размер как в интерфейсе Natro.
var keepWord = func() map[image.Point]bool {
	out := map[image.Point]bool{}
	b, err := natroFiles.ReadFile("natro/pictures/keep.png")
	if err != nil {
		panic(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	r := img.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0x8000 {
				out[image.Pt(x-r.Min.X, y-r.Min.Y)] = true
			}
		}
	}
	return out
}()

const keepWide, keepHigh = 66, 28

// findKeep ищет слово Keep на красной кнопке при масштабе pct.
func findKeep(img *image.RGBA, pct int) (image.Point, bool) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	white, red := make([]bool, w*h), make([]int, (w+1)*(h+1)) // красных в прямоугольнике: сумма от угла
	for y := range h {
		row := 0
		for x := range w {
			c := at(img, b.Min.X+x, b.Min.Y+y)
			white[y*w+x] = c.r >= 225 && c.g >= 215 && c.b >= 215
			row += btoi(c.r >= 140 && c.r-c.g >= 90 && c.r-c.b >= 90)
			red[(y+1)*(w+1)+x+1] = red[y*(w+1)+x+1] + row
		}
	}
	ww, hh := keepWide*pct/100, keepHigh*pct/100
	mask := make([]bool, ww*hh)
	for i := range mask {
		mask[i] = keepWord[image.Pt(i%ww*100/pct, i/ww*100/pct)]
	}
	for y := 0; y+hh <= h; y++ {
		for x := 0; x+ww <= w; x++ {
			if n := red[(y+hh)*(w+1)+x+ww] - red[y*(w+1)+x+ww] - red[(y+hh)*(w+1)+x] + red[y*(w+1)+x]; n*100 < ww*hh*40 {
				continue
			}
			both, any := 0, 0
			for j := 0; j < hh; j += 2 {
				for i := 0; i < ww; i++ {
					a, c := white[(y+j)*w+x+i], mask[j*ww+i]
					both, any = both+btoi(a && c), any+btoi(a || c)
				}
			}
			if any > 0 && both*100 >= any*60 {
				return image.Pt(b.Min.X+x+ww/2, b.Min.Y+y+hh/2), true
			}
		}
	}
	return image.Point{}, false
}

func (e *Engine) keepButton() (image.Point, bool) {
	size, ok := e.g.Window()
	if !ok {
		return image.Point{}, false
	}
	img, err := e.g.Capture(image.Rect(size.X/2-320, size.Y/5, size.X/2+320, size.Y).Intersect(image.Rectangle{Max: size}))
	if err != nil {
		return image.Point{}, false
	}
	for _, pct := range []int{125, 100, 112, 140} {
		if p, ok := findKeep(img, pct); ok {
			return p, true
		}
	}
	return image.Point{}, false
}

// keepAmulet оставляет прежний амулет: менять ли его, решает человек, а не макрос.
func (e *Engine) keepAmulet(at image.Point) error {
	for range 10 {
		if err := e.poke(at); err != nil {
			return err
		}
		if err := e.sleep(500 * time.Millisecond); err != nil {
			return err
		}
		var ok bool
		if at, ok = e.keepButton(); !ok {
			return nil
		}
	}
	return nil
}

// poke нажимает мышкой в точку окна и отводит мышь туда, где она ничего не закрывает.
func (e *Engine) poke(p image.Point) error {
	if !e.g.Focused() {
		return errFocus
	}
	e.g.Point(p)
	if err := e.sleep(250 * time.Millisecond); err != nil {
		return err
	}
	if err := e.press(MouseL, true); err != nil {
		return err
	}
	err := e.sleep(100 * time.Millisecond)
	e.press(MouseL, false)
	if err != nil {
		return err
	}
	if err := e.sleep(100 * time.Millisecond); err != nil {
		return err
	}
	if size, ok := e.g.Window(); ok {
		e.g.Point(image.Pt(size.X/2, 160))
	}
	return nil
}

// --- Memory Match ---

// matchBoard — где на экране карточки. Доска всегда посередине окна, шаг карточек 80 точек при масштабе Natro.
type matchBoard struct {
	mid  image.Point
	pct  int
	cols int
}

const matchRows = 4

func (m matchBoard) tiles() int { return m.cols * matchRows }

func (m matchBoard) tile(i int) image.Point {
	step := func(k, n int) int { return (2*k - n + 1) * 40 * m.pct / 100 }
	return m.mid.Add(image.Pt(step(i%m.cols, m.cols), step(i/m.cols, matchRows)))
}

func matchYellow(c rgb) bool {
	return c.r >= 205 && c.g >= 165 && c.b >= 40 && c.b <= 125 && c.r-c.b >= 100
}

// findBoard: между карточками всё жёлтое, а у самих карточек по краю коричневая рамка. Так видно и сколько их, и какого они размера.
// Карточка под мышкой и только что открытые крупнее остальных и закрывают край соседних, поэтому хватает 88 точек из ста.
func findBoard(img *image.RGBA, mid image.Point) (matchBoard, bool) {
	best, top, high := matchBoard{}, 0, 0
	for _, cols := range []int{5, 4} {
		for pct := 70; pct <= 230; pct++ {
			m := matchBoard{mid, pct, cols}
			good, all := 0, 0
			see := func(p image.Point, yellow bool) {
				all++
				if p.In(img.Bounds()) && matchYellow(at(img, p.X, p.Y)) == yellow {
					good++
				}
			}
			for i := range m.tiles() {
				c := m.tile(i)
				for _, d := range []image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					see(c.Add(d.Mul(29*pct/100)), false)
					see(c.Add(d.Mul(40*pct/100)), true)
				}
			}
			score := good * 1000 / all
			switch {
			case score < 880 || score < top:
			case score > top:
				best, top, high = m, score, pct
			case best.cols == cols: // одинаково подходят несколько размеров подряд: берётся середина
				high = pct
			}
		}
	}
	best.pct = (best.pct + high) / 2
	if resized.Load() && abs(best.pct-uiBase) <= 6 { // края карточек после пересчёта мягкие, а размер известен точно
		best.pct = uiBase
	}
	return best, best.cols > 0
}

type matchCard []rgb

// card — середина карточки, 21 на 21 точку при любом масштабе.
func (m matchBoard) card(img *image.RGBA, i int) matchCard {
	out := make(matchCard, 0, 21*21)
	c := m.tile(i)
	for y := -10; y <= 10; y++ {
		for x := -10; x <= 10; x++ {
			p := c.Add(image.Pt(x*2*m.pct/100, y*2*m.pct/100))
			if !p.In(img.Bounds()) {
				return nil
			}
			out = append(out, at(img, p.X, p.Y))
		}
	}
	return out
}

// far — средняя разница цвета. Карточка могла чуть сдвинуться, поэтому берётся лучшее из соседних положений.
func (a matchCard) far(b matchCard) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 255
	}
	best := 255.0
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			sum, n := 0, 0
			for y := 1; y < 20; y++ {
				for x := 1; x < 20; x++ {
					p, q := a[y*21+x], b[(y+dy)*21+x+dx]
					sum += abs(p.r-q.r) + abs(p.g-q.g) + abs(p.b-q.b)
					n += 3
				}
			}
			best = min(best, float64(sum)/float64(n))
		}
	}
	return best
}

const (
	matchSame  = 18.0 // одинаковые карточки
	matchMoved = 9.0  // карточка уже не рубашкой вверх
)

type matchGame struct {
	e     *Engine
	board matchBoard
	back  []matchCard // рубашки, какими они были в начале
	known []matchCard // что под карточкой, nil — ещё не смотрел
	done  []bool      // пара уже собрана
}

func (g *matchGame) shot() (*image.RGBA, error) {
	size, ok := g.e.g.Window()
	if !ok {
		return nil, errFocus
	}
	return g.e.g.Capture(matchArea(size))
}

func matchArea(size image.Point) image.Rectangle {
	return image.Rect(size.X/2-470, size.Y/2-470, size.X/2+470, size.Y/2+470).Intersect(image.Rectangle{Max: size})
}

// playMatch ждёт доску и играет, пока не кончатся попытки. false — доска не открылась.
func (e *Engine) playMatch() (bool, error) {
	size, ok := e.g.Window()
	if !ok {
		return false, errFocus
	}
	e.g.Point(image.Pt(size.X/2, 160))
	g := &matchGame{e: e}
	var first *image.RGBA
	for end := e.g.Now().Add(6 * time.Second); ; { // доска выезжает: нужны два одинаковых взгляда подряд
		img, err := g.shot()
		if err != nil {
			return false, err
		}
		b, ok := findBoard(img, size.Div(2))
		if ok && b == g.board {
			first = img
			break
		}
		g.board = b
		if e.g.Now().After(end) {
			e.keep("доска Memory Match не открылась.png")
			e.say("Доска Memory Match не открылась")
			return false, nil
		}
		if err := e.sleep(400 * time.Millisecond); err != nil {
			return false, err
		}
	}
	n := g.board.tiles()
	e.note("Доска Memory Match открыта")
	e.keep("доска Memory Match.png")
	g.back, g.known, g.done = make([]matchCard, n), make([]matchCard, n), make([]bool, n)
	for i := range n {
		g.back[i] = g.board.card(first, i)
	}
	pairs := 0
	for turn := 0; turn < 14; turn++ {
		a, b := g.pair()
		if a < 0 {
			if a = g.fresh(-1); a < 0 {
				break
			}
		}
		if ok, err := g.open(a); err != nil {
			return true, err
		} else if !ok {
			break // не открывается: попытки кончились
		}
		if b < 0 {
			if b = g.twin(a); b < 0 {
				b = g.fresh(a)
			}
		}
		if b < 0 {
			break
		}
		if ok, err := g.open(b); err != nil {
			return true, err
		} else if !ok {
			break
		}
		if g.known[a].far(g.known[b]) < matchSame {
			g.done[a], g.done[b] = true, true
			pairs++
		}
		if over, err := g.settle(a, b); err != nil {
			return true, err
		} else if over {
			break
		}
	}
	e.keep("Memory Match в конце.png")
	e.say("Memory Match: открыл пар %d", pairs)
	return true, g.leave()
}

func (g *matchGame) free(i int) bool { return g.known[i] != nil && !g.done[i] }

// pair — две карточки, про которые уже известно, что они одинаковые.
func (g *matchGame) pair() (int, int) {
	for a := range g.known {
		if g.free(a) {
			if b := g.twin(a); b >= 0 {
				return a, b
			}
		}
	}
	return -1, -1
}

func (g *matchGame) twin(a int) int {
	for b := range g.known {
		if b != a && g.free(b) && g.known[a].far(g.known[b]) < matchSame {
			return b
		}
	}
	return -1
}

func (g *matchGame) fresh(not int) int {
	for i := range g.known {
		if i != not && g.known[i] == nil {
			return i
		}
	}
	return -1
}

// open нажимает на карточку и ждёт, пока она повернётся и замрёт.
func (g *matchGame) open(i int) (bool, error) {
	for range 2 {
		if err := g.e.poke(g.board.tile(i)); err != nil {
			return false, err
		}
		var was matchCard
		for range 25 {
			if err := g.e.sleep(120 * time.Millisecond); err != nil {
				return false, err
			}
			img, err := g.shot()
			if err != nil {
				return false, err
			}
			now := g.board.card(img, i)
			if now.far(g.back[i]) > matchMoved && now.far(was) < 3 {
				g.known[i] = now
				return true, nil
			}
			was = now
		}
	}
	return false, nil
}

// settle ждёт, пока карточки улягутся. over — игра кончилась: доска исчезла или показала всё сразу.
func (g *matchGame) settle(a, b int) (over bool, err error) {
	for i := range 20 {
		if err := g.e.sleep(150 * time.Millisecond); err != nil {
			return false, err
		}
		img, err := g.shot()
		if err != nil {
			return false, err
		}
		if g.shown(img) {
			return true, nil
		}
		if !g.done[a] && g.board.card(img, a).far(g.back[a]) < matchMoved && g.board.card(img, b).far(g.back[b]) < matchMoved {
			return false, nil
		}
		if g.done[a] && i >= 6 {
			return false, nil
		}
	}
	return false, nil
}

// shown: карточки, которых никто не трогал, уже не рубашкой вверх.
func (g *matchGame) shown(img *image.RGBA) bool {
	moved, all := 0, 0
	for i := range g.known {
		if g.known[i] == nil {
			all++
			moved += btoi(g.board.card(img, i).far(g.back[i]) > matchMoved)
		}
	}
	return all > 0 && moved*2 > all
}

// leave ждёт, пока доска закроется сама.
func (g *matchGame) leave() error {
	size, _ := g.e.g.Window()
	for range 40 {
		img, err := g.shot()
		if err != nil {
			return err
		}
		if _, ok := findBoard(img, size.Div(2)); !ok {
			return nil
		}
		if err := g.e.sleep(300 * time.Millisecond); err != nil {
			return err
		}
	}
	g.e.note("Доска Memory Match не закрылась сама")
	return nil
}
