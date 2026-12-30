package world

import (
	"math"
	"slices"
)

// Размеры и силы персонажа. Прыжок и тяжесть — числа из игры (Jump Power 77 на снимке из игры, 196,2 — обычная тяжесть Roblox),
// остальное обычное для Roblox и не измерено.
type Build struct {
	Radius  float64 // половина ширины
	Tall    float64
	Step    float64 // на такую ступеньку поднимается сам
	Jump    float64 // скорость прыжка
	Gravity float64
}

var Human = Build{Radius: .9, Tall: 5, Step: 2, Jump: 77, Gravity: 196.2}

var ring = func() (out [][2]float64) {
	out = append(out, [2]float64{})
	for i := range 12 {
		s, c := math.Sincos(float64(i) * math.Pi / 6)
		out = append(out, [2]float64{c, s})
		if i%2 == 0 {
			out = append(out, [2]float64{c / 2, s / 2})
		}
	}
	return
}()

// Body — персонаж на карте.
type Body struct {
	W   *World
	Do  Build
	At  Vec // ноги
	Up  float64
	Air bool
	Yaw int // как повёрнута камера, по 45 градусов: клавиши ходят относительно неё

	Hit   *Part   // во что упёрся в прошлый шаг, nil — шёл свободно
	Wall  bool    // упёрся
	Drop  float64 // с какой высоты упал в последний раз
	high  float64
	fly   int // 0 нет, 1 ждёт выстрела, 2 летит, 3 на планере
	taps  int
	clock float64
	v     Vec
	went  Vec     // с какой скоростью шёл
	face  Vec     // куда повёрнут: последняя клавиша в полёте. Планер без клавиш летит туда, проверено по путям Natro
	shot  *Cannon // из какой пушки вылетел
	near  []*Part // чтобы не занимать память на каждом шаге
}

func NewBody(w *World, r, a, from float64) *Body {
	b := &Body{W: w, Do: Human}
	b.Put(r, a, from)
	return b
}

// Put ставит персонажа на землю под высотой from.
func (b *Body) Put(r, a, from float64) {
	b.At, b.Up, b.Air, b.fly, b.taps, b.Wall, b.Hit = Vec{r, a, from}, 0, false, 0, 0, false, nil
	if h, ok := b.floor(r, a, from); ok {
		b.At.H = h
	} else {
		b.Air = true
	}
	b.high = b.At.H
}

// around — детали рядом с персонажем, которые занимают хоть что-то между высотами lo и hi.
func (b *Body) around(r, a, lo, hi, wide float64) []*Part {
	list := b.near[:0]
	for x := key(r - wide); x <= key(r+wide); x++ {
		for y := key(a - wide); y <= key(a+wide); y++ {
			for _, i := range b.W.cells[[2]int32{x, y}] {
				p := &b.W.Parts[i]
				if p.hi.H > lo && p.lo.H < hi && p.hi.R >= r-wide && p.lo.R <= r+wide && p.hi.A >= a-wide && p.lo.A <= a+wide &&
					!slices.Contains(list, p) {
					list = append(list, p)
				}
			}
		}
	}
	b.near = list
	return list
}

// steep: под краем ноги почти отвесный бок круглой детали. На него не встать, иначе персонаж в прыжке всползает по стенке.
func steep(p *Part, r, a float64, d [2]float64, wide, hi float64) bool {
	const on, rise = .1, .8 // круче 83 градусов
	_, next, ok := p.Span(r+d[0]*(wide+on), a+d[1]*(wide+on))
	return ok && next > hi+rise
}

// floor — самая высокая опора под персонажем не выше top.
func (b *Body) floor(r, a, top float64) (float64, bool) {
	best := math.Inf(-1)
	if f := b.W.Floor; f != nil && *f <= top {
		best = *f
	}
	for _, p := range b.around(r, a, best, top+1e-9, b.Do.Radius) {
		if p.hi.H <= best {
			continue
		}
		for _, d := range ring {
			_, hi, ok := p.Span(r+d[0]*b.Do.Radius, a+d[1]*b.Do.Radius)
			if ok && hi <= top && hi > best && !steep(p, r, a, d, b.Do.Radius, hi) {
				best = hi
			}
		}
	}
	return best, !math.IsInf(best, -1)
}

// stops — деталь, которая не пускает персонажа сюда на высоте h.
func (b *Body) stops(r, a, h float64) *Part { return b.touch(r, a, h, b.Do.Radius) }

// fits: что мешает встать в (r, a). Если пол там выше, то и на новой высоте: иначе наклонная деталь под навесом поднимет
// персонажа головой в навес, и он застрянет намертво. В игре его оттуда выталкивает.
func (b *Body) fits(r, a float64) *Part {
	if p := b.stops(r, a, b.At.H); p != nil {
		return p
	}
	if h, ok := b.floor(r, a, b.At.H+b.Do.Step); ok && h > b.At.H {
		return b.stops(r, a, h)
	}
	return nil
}

func (b *Body) touch(r, a, h, wide float64) *Part {
	for _, p := range b.around(r, a, h+b.Do.Step, h+b.Do.Tall, wide) {
		for _, d := range ring {
			if lo, hi, ok := p.Span(r+d[0]*wide, a+d[1]*wide); ok && hi > h+b.Do.Step && lo < h+b.Do.Tall {
				return p
			}
		}
	}
	return nil
}

// roof: между этими высотами над персонажем начинается потолок.
func (b *Body) roof(from, to float64) bool {
	for _, i := range b.W.cells[[2]int32{key(b.At.R), key(b.At.A)}] {
		if lo, _, ok := b.W.Parts[i].Span(b.At.R, b.At.A); ok && lo >= from && lo < to {
			return true
		}
	}
	return false
}

func (b *Body) Free(r, a, h float64) bool { return b.stops(r, a, h) == nil }

// Walk двигает персонажа на (dr, da) за dt секунд: у стенки он скользит вдоль неё, с обрыва падает.
func (b *Body) Walk(dr, da, dt float64) {
	if b.fly > 0 {
		b.flight(dr, da, dt)
		return
	}
	if b.Air && (b.v.R != 0 || b.v.A != 0) { // планер закрыт, а ход от него ещё остался
		k := math.Exp(-b.W.Cannon.Fall * dt)
		b.v.R, b.v.A = dr/dt+(b.v.R-dr/dt)*k, da/dt+(b.v.A-da/dt)*k
		dr, da = b.v.R*dt, b.v.A*dt
	}
	b.went = Vec{dr / dt, da / dt, 0}
	b.push(dr, da)
	if b.fall(dt); !b.Air {
		b.v.R, b.v.A = 0, 0
	}
}

func (b *Body) push(dr, da float64) {
	b.Hit, b.Wall = nil, false
	long := math.Hypot(dr, da)
	if long == 0 {
		return
	}
	for n := math.Ceil(long / .15); n > 0; n-- { // быстрый не должен проскочить сквозь тонкий забор
		b.nudge(dr/math.Ceil(long/.15), da/math.Ceil(long/.15))
	}
}

func (b *Body) nudge(dr, da float64) {
	p := b.fits(b.At.R+dr, b.At.A+da)
	if p == nil {
		b.At.R, b.At.A = b.At.R+dr, b.At.A+da
		return
	}
	b.Hit, b.Wall = p, true
	if b.stops(b.At.R, b.At.A, b.At.H) != nil { // чуть зашёл в стенку: отходить от неё и идти вдоль можно, глубже нельзя
		wide := b.Do.Radius
		for wide > 0 && b.touch(b.At.R, b.At.A, b.At.H, wide) != nil {
			wide -= .05
		}
		if q := b.touch(b.At.R+dr, b.At.A+da, b.At.H, max(wide, 0)); q == nil {
			b.At.R, b.At.A = b.At.R+dr, b.At.A+da
			return
		}
	}
	for deg := 5.0; deg <= 85; deg += 5 {
		s, c := math.Sincos(deg * math.Pi / 180)
		for _, s := range [2]float64{s, -s} {
			x, y := (dr*c+da*s)*c, (da*c-dr*s)*c
			if b.fits(b.At.R+x, b.At.A+y) == nil {
				b.At.R, b.At.A = b.At.R+x, b.At.A+y
				return
			}
		}
	}
	// Зацепил край стенки боком: круглый персонаж соскальзывает с него, если зацепил меньше чем на полстуда.
	long := math.Hypot(dr, da)
	for side := .05; side <= hook; side += .05 {
		for _, s := range [2]float64{side, -side} {
			x, y := da/long*s, -dr/long*s
			if b.fits(b.At.R+x+dr, b.At.A+y+da) == nil && b.fits(b.At.R+x, b.At.A+y) == nil {
				k := min(1, long/side)
				b.At.R, b.At.A = b.At.R+x*k, b.At.A+y*k
				return
			}
		}
	}
}

const hook = .5

func (b *Body) fall(dt float64) {
	if !b.Air {
		h, ok := b.floor(b.At.R, b.At.A, b.At.H+b.Do.Step)
		if ok && h >= b.At.H-b.Do.Step {
			b.At.H = h
			return
		}
		b.Air, b.Up, b.high = true, 0, b.At.H
	}
	b.Up -= b.Do.Gravity * dt
	next := b.At.H + b.Up*dt
	b.high = max(b.high, next)
	if b.Up > 0 {
		if b.roof(b.At.H+b.Do.Tall-.5, next+b.Do.Tall) { // головой в потолок
			b.Up = 0
			return
		}
		b.At.H = next
		return
	}
	if h, ok := b.floor(b.At.R, b.At.A, b.At.H+b.Do.Step/2); ok && next <= h {
		b.At.H, b.Up, b.Air, b.Drop = h, 0, false, b.high-h
		return
	}
	b.At.H = next
}

// Leap — нажат пробел.
func (b *Body) Leap() {
	switch {
	case b.fly == 2 || b.fly == 3:
		if b.taps++; b.taps == 2 {
			b.fly = 3
		} else if b.taps > 2 { // планер закрыт, дальше падает
			b.fly, b.Air, b.Up, b.high = 0, true, b.v.H, b.At.H
		}
	case b.fly == 0 && b.Air: // второй пробел в прыжке открывает планер, пушка для этого не нужна
		b.fly, b.taps, b.v.H = 3, 2, b.Up
		if b.v.R == 0 && b.v.A == 0 {
			b.v.R, b.v.A = b.went.R, b.went.A
		}
	case b.fly == 0 && !b.Air:
		b.Air, b.Up, b.high = true, b.Do.Jump, b.At.H
	}
}

// --- пушка ---

func (b *Body) AtCannon() bool { return b.gun() != nil }

// gun — пушка, у которой стоит персонаж.
func (b *Body) gun() *Cannon {
	near := func(c *Cannon) bool {
		return b.fly == 0 && c.Reach > 0 && b.At.Flat(c.At) < c.Reach && math.Abs(b.At.H-c.At.H) < 6
	}
	if near(&b.W.Cannon) {
		return &b.W.Cannon
	}
	for i := range b.W.Others {
		if near(&b.W.Others[i]) {
			return &b.W.Others[i]
		}
	}
	return nil
}

func (b *Body) Flying() bool { return b.fly > 0 }

func (b *Body) Fire() bool {
	if b.shot = b.gun(); b.shot == nil {
		return false
	}
	b.fly, b.taps, b.clock, b.face = 1, 0, 0, Vec{}
	return true
}

func (b *Body) flight(dr, da, dt float64) {
	c := b.W.Cannon
	if b.shot != nil {
		c = *b.shot
	}
	b.Wall, b.Hit = false, nil
	b.clock += dt
	if n := math.Hypot(dr, da); n > 0 {
		b.face = Vec{dr / n, da / n, 0}
	}
	switch b.fly {
	case 1:
		b.At = c.At
		if c.Seat != nil {
			b.At = *c.Seat
		}
		if b.clock >= c.Wait {
			b.fly, b.v = 2, c.Speed
		}
		return
	case 2:
		b.v.H -= b.Do.Gravity * dt
	case 3:
		k, turn := 1-math.Exp(-c.Turn*dt), 1-math.Exp(-c.Coast*dt)
		var to Vec
		if n := math.Hypot(b.v.R, b.v.A); n > 0 { // без клавиш летит, куда летел, со скоростью планера
			to = Vec{b.v.R / n * c.Glide, b.v.A / n * c.Glide, 0}
		}
		if b.face != (Vec{}) {
			to = Vec{b.face.R * c.Glide, b.face.A * c.Glide, 0}
		}
		if n := math.Hypot(dr, da); n > 0 {
			to, turn = Vec{dr / n * c.Glide, da / n * c.Glide, 0}, k
		}
		b.v = b.v.Add(Vec{(to.R - b.v.R) * turn, (to.A - b.v.A) * turn, (-c.Sink - b.v.H) * k})
	}
	h := b.At.H + b.v.H*dt
	r, a := b.At.R+b.v.R*dt, b.At.A+b.v.A*dt
	if p := b.stops(r, a, h); p != nil {
		b.Wall, b.Hit = true, p
		b.v.R, b.v.A = 0, 0
	} else {
		b.At.R, b.At.A = r, a
	}
	if f, ok := b.floor(b.At.R, b.At.A, b.At.H+b.Do.Step/2); ok && b.v.H < 0 && h <= f {
		b.At.H, b.fly, b.Air, b.Up = f, 0, false, 0
		return
	}
	b.At.H = h
}
