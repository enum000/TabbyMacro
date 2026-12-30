package main

import (
	"fmt"
	"image"
	"math"
	"slices"
	"time"
)

// Спринклер вместо маяка. На поле макрос считает шаги, а толчки мобов, пчёлы и лаги понемногу сбивают счёт: на записях
// за шесть минут набежало от 25 до 45 студов. Спринклер стоит на месте, и видно его издалека: ярко-голубой блок с
// жёлтой крутящейся верхушкой. Где он был в начале, макрос запомнил, значит, по нему видно, где персонаж на самом деле.
//
// Так выглядит только Supreme Saturator, и только когда камера смотрит вдоль поля. Не нашёл — всё идёт по счёту, как раньше.

const (
	postHigh  = 6.0  // верхушка над полем, студы
	postSure  = .5   // на снимках из игры выше почти всегда спринклер, ниже .4 попадаются пчёлы и пузыри
	postFar   = 60.0 // дальше он слишком мелкий
	postEvery = 150 * time.Millisecond
	postRows  = 540 // на столько строк делится экран, мельче смотреть незачем

	postSame  = 2.0             // один и тот же спринклер на двух снимках не расходится дальше
	postApart = 3.0             // а ближе друг к другу два разных не считать
	postSlip  = 4.0             // настолько счёт мог сбиться сразу
	postDrift = 1.0             // и ещё настолько за каждую секунду без спринклера
	postMost  = 25.0            // дальше уже не понять, тот ли это спринклер
	postAlien = 8.0             // чужой спринклер могли и переставить, поэтому по нему одному далеко не поправлять
	postPull  = .7              // мелочь поправлять не сразу всю
	postJump  = 6.0             // такую поправку должен подтвердить второй снимок
	postLost  = 3 * time.Second // столько не узнал ни одного, значит, место потеряно
	postFirm  = 4               // столько раз подряд увидеть спринклер на новом месте, чтобы поверить
	postHid   = 8               // и столько взглядов своего не должно быть там, где он виден был бы
	postMine  = 7.0             // свой в начале стоит под ногами, а кто дальше, тот чужой
	postLoose = 4.0             // настолько за секунду мог сбиться счёт, если место потеряно
	postFroze = 400 * time.Millisecond
	postWait  = 1500 * time.Millisecond
	postGone  = 15 // видно его примерно в четырёх случаях из десяти
)

// Части спринклера в студах от середины верхушки, вправо и вниз по экрану.
var (
	postBlue = [3][4]float64{{-1.2, 1.75, 1.4, 2.25}, {-2.8, .3, -1.3, 2.2}, {1.3, .3, 3.4, 2.2}}
	postTop  = [4]float64{-.8, -.8, .8, .8}
	postFoot = [4]float64{-1, 2.7, 1.8, 3.5}
)

// sprinklers ищет спринклеры на снимке всего окна и отвечает, на сколько студов правее и дальше персонажа они стоят.
func sprinklers(img *image.RGBA, l lens) []spotXY {
	b := img.Bounds()
	step := max(1, (l.size.Y+postRows/2)/postRows)
	w, h := b.Dx()/step, b.Dy()/step
	if w < 8 || h < 8 {
		return nil
	}
	// суммы слева и сверху: сколько голубого и сколько жёлтого в любом прямоугольнике
	blue, warm := make([]int32, (w+1)*(h+1)), make([]int32, (w+1)*(h+1))
	for y := range h {
		var sb, sw int32
		at, row := img.PixOffset(b.Min.X, b.Min.Y+y*step+step/2)+step/2*4, (y+1)*(w+1)
		for x := range w {
			p := img.Pix[at+x*step*4:][:3:3]
			r, g, bl := int32(p[0]), int32(p[1]), int32(p[2])
			sb += min(80, max(0, min(g, bl)-r-40))
			if r > 90 && r > bl-15 && 4*r > 3*g {
				sw++
			}
			blue[row+x+1], warm[row+x+1] = blue[row-w+x]+sb, warm[row-w+x]+sw
		}
	}
	f, sin, cos, high, back := l.place()
	type hit struct {
		x, y, k, v float64
	}
	var hits []hit
	for y := range h {
		py := (float64(y)+.5)*float64(step) + float64(b.Min.Y)
		_, a, ok := l.ground(float64(l.size.X)/2, py, postHigh)
		if !ok || a > postFar {
			continue
		}
		k := f / ((a+back)*cos + (high-postHigh)*sin) / float64(step) // клеток на студ
		if k < 2 {
			continue
		}
		type box struct{ x0, x1, y0, y1, area int }
		cut := func(r [4]float64) (c box) {
			c.x0, c.x1 = int(math.Round(r[0]*k)), int(math.Round(r[2]*k))
			c.y0, c.y1 = y+int(math.Round(r[1]*k)), y+int(math.Round(r[3]*k))
			c.area = (c.x1 - c.x0) * max(1, c.y1-c.y0)
			c.y1 = max(c.y1, c.y0+1)
			return
		}
		var bs [3]box
		for i, r := range postBlue {
			bs[i] = cut(r)
		}
		top, foot := cut(postTop), cut(postFoot)
		if top.y0 < 0 || foot.y1 > h {
			continue
		}
		sum := func(s []int32, c box, x int) float64 {
			i, j := c.y0*(w+1)+x, c.y1*(w+1)+x
			return float64(s[j+c.x1]-s[j+c.x0]-s[i+c.x1]+s[i+c.x0]) / float64(c.area)
		}
		for x := -bs[1].x0; x+bs[2].x1 <= w; x++ {
			v := sum(blue, bs[0], x) / 80
			if v < postSure {
				continue
			}
			v = min(v, sum(blue, bs[1], x)/80, sum(blue, bs[2], x)/80)
			if v < postSure {
				continue
			}
			v *= sum(warm, top, x) * (1 - sum(blue, foot, x)/80)
			if v < postSure {
				continue
			}
			px := (float64(x)+.5)*float64(step) + float64(b.Min.X)
			if !covered(l.size, px, py) {
				hits = append(hits, hit{px, py, k * float64(step), v})
			}
		}
	}
	slices.SortFunc(hits, func(a, b hit) int { return int(math.Copysign(1, b.v-a.v)) })
	var keep []hit
	var out []spotXY
	for _, q := range hits {
		if slices.ContainsFunc(keep, func(p hit) bool { return math.Hypot(p.x-q.x, p.y-q.y) < 1.2*p.k }) {
			continue
		}
		keep = append(keep, q)
		if r, a, ok := l.ground(q.x, q.y, postHigh); ok && math.Hypot(r, a) < postFar {
			out = append(out, spotXY{r, a})
		}
	}
	return out
}

type post struct {
	spotXY
	n     int
	since time.Time
	miss  int // сколько раз подряд видно другие, а его нет
	own   bool
}

// posts — спринклеры, которые макрос уже знает на этом поле.
type posts struct {
	known, fresh []post
	odd          []post    // видел там, где спринклера быть не должно: может, это персонаж не там
	hid          int       // сколько взглядов подряд своего нет там, где он должен быть виден
	last         time.Time // когда последний раз узнал хоть один
	jump         spotXY    // большая поправка, которую ещё надо подтвердить
	jumps        bool
	doubt        time.Time // компьютер замирал, и сколько персонаж прошёл, неизвестно
	loose        float64   // но не больше этого

	fixes int
	moved float64 // самая большая поправка
}

// fix говорит, на сколько счёт ошибся, по спринклерам, увиденным там, где он считает. due — свой по счёту должен быть на экране.
func (p *posts) fix(seen []spotXY, at time.Time, due bool) (off spotXY, ok bool) {
	if due {
		p.hid++
	}
	if len(seen) == 0 {
		return
	}
	far := func(a, b spotXY) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }
	near := func(q spotXY) (best int, d float64) {
		d = math.Inf(1)
		for i, k := range p.known {
			if f := far(q, k.spotXY); f < d {
				best, d = i, f
			}
		}
		return
	}
	gate := min(postMost, postSlip+postDrift*at.Sub(p.last).Seconds())
	most, mine := math.Inf(-1), false
	for _, q := range seen {
		for _, k := range p.known {
			try := spotXY{q.x - k.x, q.y - k.y}
			r := math.Hypot(try.x, try.y)
			if r > postMost {
				continue
			}
			n, own, sum := 0, false, spotXY{}
			for _, s := range seen {
				if i, d := near(spotXY{s.x - try.x, s.y - try.y}); d < postSame {
					n, own = n+1, own || p.known[i].own
					sum.x, sum.y = sum.x+s.x-p.known[i].x, sum.y+s.y-p.known[i].y
				}
			}
			if n < 2 && (r > gate || !own && r > postAlien) { // двум сразу можно верить и далеко
				continue
			}
			if v := float64(n) - r/postMost; v > most {
				most, ok, mine, off = v, true, own, spotXY{sum.x / float64(n), sum.y / float64(n)}
			}
		}
	}
	if ok {
		if math.Hypot(off.x, off.y) > postJump && (!p.jumps || far(off, p.jump) > postSlip) {
			p.jump, p.jumps = off, true
			return spotXY{}, false
		}
		p.jumps, p.last, p.doubt = false, at, time.Time{}
		p.fixes++
		p.moved = max(p.moved, math.Hypot(off.x, off.y))
		p.odd = nil
		if mine {
			p.hid = 0
		}
	} else if len(p.known) > 0 {
		return p.again(seen, at) // где персонаж, сейчас неизвестно, и новые места запоминать нельзя
	}
	for _, s := range seen {
		q := spotXY{s.x - off.x, s.y - off.y}
		if i, d := near(q); d < postApart {
			p.known[i].miss = -1
			continue
		}
		first, same := math.Hypot(q.x, q.y) < postMine && !slices.ContainsFunc(p.known, func(k post) bool { return k.own }), postSame
		if first {
			same = postSlip
		}
		i := slices.IndexFunc(p.fresh, func(f post) bool { return far(f.spotXY, q) < same })
		if i < 0 {
			p.fresh = append(p.fresh, post{spotXY: q, n: 1, since: at})
			continue
		}
		f := &p.fresh[i]
		f.n++
		if !first { // а первому верить больше всех: с каждой секундой счёт сбивается
			f.x, f.y = f.x+(q.x-f.x)/float64(f.n), f.y+(q.y-f.y)/float64(f.n)
		}
		if first && f.n >= 2 || f.n >= 6 && at.Sub(f.since) > 2*time.Second {
			p.known, p.fresh = append(p.known, *f), slices.Delete(p.fresh, i, i+1)
			p.claim()
			p.last = at
		}
	}
	for i := range p.known {
		p.known[i].miss++
	}
	// чужой спринклер, которого давно не видно, забрали или переставили
	p.known = slices.DeleteFunc(p.known, func(k post) bool { return !k.own && k.miss > postGone })
	return
}

// claim: свой спринклер — ближайший к месту, откуда начинал. Рядом с ним часто стоит чужой, и первым виден бывает он.
func (p *posts) claim() {
	best, d := -1, postMine
	for i := range p.known {
		p.known[i].own = false
		if r := math.Hypot(p.known[i].x, p.known[i].y); r < d {
			best, d = i, r
		}
	}
	if best >= 0 {
		p.known[best].own = true
	}
}

// again: место потеряно так, что ни один спринклер не узнать. Если своего нет там, где он должен быть виден, а рядом один и
// тот же несколько раз подряд виден на новом месте, это он и есть. Чужой тоже могли только что поставить, поэтому дальше,
// чем мог сбиться счёт, не верить.
func (p *posts) again(seen []spotXY, at time.Time) (off spotXY, ok bool) {
	p.odd = slices.DeleteFunc(p.odd, func(o post) bool { return at.Sub(o.since) > postLost })
	lost := at.Sub(p.last)
	firm, hid, most := postFirm, postHid, min(postFar, postSlip+postLoose*lost.Seconds())
	if !p.doubt.IsZero() {
		firm, hid, most = 2, 3, max(most, postSlip+p.loose)
	} else if lost < postLost {
		return
	}
	mine := slices.IndexFunc(p.known, func(k post) bool { return k.own })
	if mine < 0 {
		return
	}
	k := p.known[mine]
	for _, q := range seen {
		near := func(o post) bool { return math.Hypot(o.x-q.x, o.y-q.y) < postSlip }
		if slices.ContainsFunc(p.fresh, func(f post) bool { return f.n > 1 && p.last.Sub(f.since) < postLost && near(f) }) || math.Hypot(q.x-k.x, q.y-k.y) > most {
			continue
		}
		i := slices.IndexFunc(p.odd, near)
		if i < 0 {
			p.odd = append(p.odd, post{spotXY: q, n: 1, since: at})
			continue
		}
		o := &p.odd[i]
		o.spotXY, o.n, o.since = q, o.n+1, at
		if o.n < firm || p.hid < hid {
			continue
		}
		off = spotXY{q.x - k.x, q.y - k.y}
		p.odd, p.jumps, p.last, p.doubt, p.hid = nil, false, at, time.Time{}, 0
		p.fixes++
		p.moved = max(p.moved, math.Hypot(off.x, off.y))
		return off, true
	}
	return
}

// froze: пока компьютер замирал, клавиши были нажаты. Дошёл ли персонаж, в игре по-разному, поэтому сначала надо найти
// спринклер: если идти дальше по неверному счёту, он быстро пропадёт из виду.
func (p *posts) froze(now time.Time, d time.Duration, pace float64) {
	if d > postFroze && len(p.known) > 0 {
		p.doubt, p.loose, p.hid = now, pace*d.Seconds(), 0
	}
}

func (p *posts) wait(now time.Time) bool { return !p.doubt.IsZero() && now.Sub(p.doubt) < postWait }

// wantPosts: пора ли на этом снимке искать спринклер.
func (h *gatherer) wantPosts(g glance, wide bool) bool {
	if h.e.posts == nil || !wide || g.yaw != 0 || math.Abs(g.eye.pitch-camPitch) > 4 || g.at.Sub(h.postAt) < postEvery {
		return false
	}
	h.postAt = g.at
	return true
}

// due: должен ли свой спринклер быть на этом снимке, если счёт верный. У самого края экрана — ещё не должен.
func (p *posts) due(g *glance) bool {
	i := slices.IndexFunc(p.known, func(k post) bool { return k.own })
	if i < 0 {
		return false
	}
	r, a := p.known[i].x-g.x, p.known[i].y-g.y
	x, y := g.eye.screen(r, a, postHigh)
	rim := g.eye.size.Y / 12
	return math.Hypot(r, a) < postFar*.75 && image.Pt(int(x), int(y)).In(image.Rectangle{Max: g.eye.size}.Inset(rim)) && !covered(g.eye.size, x, y)
}

// moor поправляет счёт по спринклеру. Токены запомнены по тому же счёту, поэтому переезжают вместе с персонажем.
func (h *gatherer) moor(g *glance) {
	at := make([]spotXY, len(g.posts))
	for i, p := range g.posts {
		x, y := spin(p.x, p.y, g.yaw)
		at[i] = spotXY{g.x + x, g.y + y}
	}
	off, ok := h.posts.fix(at, g.at, g.sought && h.posts.due(g))
	if !ok {
		return
	}
	h.e.here.moored(g.at)
	if math.Hypot(off.x, off.y) < postSlip { // снимок и счёт расходятся на долю секунды, мелочь поправлять понемногу
		off.x, off.y = off.x*postPull, off.y*postPull
	}
	h.x, h.y, g.x, g.y = h.x-off.x, h.y-off.y, g.x-off.x, g.y-off.y
	for _, p := range h.list {
		p.x, p.y = p.x-off.x, p.y-off.y
	}
	for i := range h.bad {
		h.bad[i].x, h.bad[i].y = h.bad[i].x-off.x, h.bad[i].y-off.y
	}
}

func (p *posts) report() string {
	if len(p.known) == 0 {
		return "Спринклер на поле не нашёл, место считал только по шагам"
	}
	return fmt.Sprintf("Спринклер: поправил по нему место %d раз, самая большая поправка %.0f студов", p.fixes, p.moved)
}
