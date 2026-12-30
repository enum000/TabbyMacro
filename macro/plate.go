package main

import (
	"cmp"
	"math"
	"slices"
	"sync"
)

// Отпечаток земли вокруг персонажа. Экран переводится в вид ровно сверху, по одной точке на студ, поэтому два отпечатка
// можно наложить друг на друга и увидеть, где персонаж стоит на одном относительно другого. Дорожки, стенки и ступеньки
// в игре на каждом сервере одинаковые, а по чужим ульям, пчёлам и токенам совпадение только чуть хуже.

const (
	plateR = 20
	plateN = 2*plateR + 1

	plateLeast = 500  // если земли видно меньше, отпечаток не нужен
	plateOver  = 350  // и общей на двух отпечатках должно быть хотя бы столько
	plateFull  = 1000 // а при такой общей части сходству можно верить полностью
	plateThin  = .45

	// Проверено на 33 снимках с разных серверов, как есть, ночью, на закате, в маленьком окне и с закрытой землёй:
	// у чужих мест сходство почти никогда не выше .55, у того же места обычно .7 и больше.
	plateSure  = .55
	plateHue   = .3  // а если совпал рисунок, цвету хватит и такого
	plateEdge  = .05 // если так же похоже и в другом месте, где персонаж, не понять
	plateVague = .12 // в коридоре при ходьбе до .08, а у стенки, где персонаж правда стоит, .26
	plateApart = 15  // студов между снимками: дальше общей земли на них мало
	flowerStep = 4
	flowerEdge = .04
	flowerGap  = .1
	plateSlip  = 2.6 // а рядом с верным местом похоже всегда, на столько студов
	plateHope  = .12 // если и грубо не похоже нигде, дальше не искать
	litHope    = .3
	plateDusky = .7
	plateTone  = .65 // одному цвету без рисунка верить труднее
	plateTries = 16  // столько лучших мест сравнивать тщательно

	plateCover  = .4 // такая часть земли может быть закрыта
	plateRounds = 3  // за столько раз она находится

	// Цвет и яркость меряются так, чтобы отличие в единицу было ещё незаметным.
	toneHue    = 33
	toneLight  = 3.5
	toneDark   = 30  // в темноте цвет не разобрать
	plateTint  = 4   // настолько весь снимок может быть другого оттенка
	plateDusk  = 9   // и темнее, это в шесть раз
	plateSame  = 1.5 // а такой свет ещё тот же самый
	plateVotes = 5
	plateRich  = 1 // на одинаковой земле место не узнать
)

type plate struct {
	c    [3][plateN * plateN]uint8
	ok   [plateN * plateN]bool
	many int                    // сколько точек видно
	vote [plateN * plateN]uint8 // сколько раз точка подтвердилась, см. learn

	once sync.Once
	t    [3][plateN * plateN]float32
}

// plate снимает отпечаток с картинки.
func (g *ground) plate() *plate {
	if g == nil || g.img == nil {
		return nil
	}
	f, sin, cos, high, back := g.eye.place()
	w, h := float64(g.eye.size.X), float64(g.eye.size.Y)
	b := g.img.Bounds()
	p := new(plate)
	for y := -plateR; y <= plateR; y++ {
		a := float64(y) + back
		z := a*cos + high*sin
		py := h/2 + f*(high*cos-a*sin)/z
		// клетка в студ на экране: дальние мельче, ближние крупнее
		rx, ry := int(f/z*.4), int(f/z*.4*sin)
		for x := -plateR; x <= plateR; x++ {
			if d := x*x + y*y; d < groundSelf*groundSelf || d > plateR*plateR {
				continue
			}
			px := w/2 + f*float64(x)/z
			qx, qy := int(px), int(py)
			if qx-rx < b.Min.X || qx+rx >= b.Max.X || qy-ry < b.Min.Y || qy+ry >= b.Max.Y || covered(g.eye.size, px, py) {
				continue
			}
			var sum [3]int
			n := 0
			for _, v := range [3]int{qy - ry, qy, qy + ry} {
				for _, u := range [3]int{qx - rx, qx, qx + rx} {
					i := g.img.PixOffset(u, v)
					for k := range sum {
						sum[k] += int(g.img.Pix[i+k])
					}
					n++
				}
			}
			i := (y+plateR)*plateN + x + plateR
			for k := range sum {
				p.c[k][i] = uint8((sum[k] + n/2) / n)
			}
			p.ok[i] = true
			p.many++
		}
	}
	return p
}

// spun — как та же земля выглядела бы, если повернуть камеру на n шагов вправо.
func (p *plate) spun(n int) *plate {
	if n &= 7; n == 0 || p == nil {
		return p
	}
	q := new(plate)
	for y := -plateR; y <= plateR; y++ {
		for x := -plateR; x <= plateR; x++ {
			d := rotated(spotXY{float64(x), float64(y)}, n)
			u, v := int(math.Round(d.x)), int(math.Round(d.y))
			if abs(u) > plateR || abs(v) > plateR {
				continue
			}
			i, j := (y+plateR)*plateN+x+plateR, (v+plateR)*plateN+u+plateR
			if !p.ok[j] {
				continue
			}
			for k := range q.c {
				q.c[k][i] = p.c[k][j]
			}
			q.ok[i] = true
			q.many++
		}
	}
	return q
}

// tones переводит цвет каждой точки в то, что от света почти не зависит: два числа про сам цвет и одно про яркость. На
// настоящих снимках вечером деревянная стена стала темнее вдвое, пол в полтора раза, а соты у ульев не изменились вовсе,
// но бежевое осталось бежевым, жёлтое жёлтым и голубое голубым. Поэтому яркости веры меньше.
func (p *plate) tones() *[3][plateN * plateN]float32 {
	p.once.Do(func() {
		for i, ok := range p.ok {
			if !ok {
				continue
			}
			r, g, b := float32(p.c[0][i]), float32(p.c[1][i]), float32(p.c[2][i])
			s := r + g + b
			p.t[0][i] = (r - g) / (s + toneDark) * toneHue
			p.t[1][i] = (g - b) / (s + toneDark) * toneHue
			p.t[2][i] = float32(math.Log2(float64(s+toneDark))) * toneLight
		}
	})
	return &p.t
}

// like — насколько похожи отпечатки, если на b персонаж стоит на (dx, dy) студов правее и дальше, чем на a. every — через
// сколько точек сравнивать. Быстрая прикидка, закрытые точки ей мешают.
func (a *plate) like(b *plate, dx, dy, every int) float64 {
	ta, tb := a.tones(), b.tones()
	var sa, sb, saa, sbb, sab [3]float32
	n := 0
	for y := max(0, dy); y < plateN+min(0, dy); y += every {
		from, to := max(0, dx), plateN+min(0, dx)
		i, j := y*plateN+from, (y-dy)*plateN+from-dx
		for ; from < to; from, i, j = from+every, i+every, j+every {
			if !a.ok[i] || !b.ok[j] {
				continue
			}
			n++
			for k := range 3 {
				u, v := ta[k][i], tb[k][j]
				sa[k] += u
				sb[k] += v
				saa[k] += u * u
				sbb[k] += v * v
				sab[k] += u * v
			}
		}
	}
	if n*every*every < plateOver {
		return 0
	}
	m := float32(n)
	var c, va, vb float32
	for k := range 3 {
		c += sab[k] - sa[k]*sb[k]/m
		va += saa[k] - sa[k]*sa[k]/m
		vb += sbb[k] - sb[k]*sb[k]/m
	}
	if min(va, vb) < m*plateRich {
		return 0
	}
	return float64(c) / math.Sqrt(float64(va)*float64(vb))
}

// edges — насколько совпадает рисунок, яркое с ярким и тёмное с тёмным, если на b персонаж стоит на (dx, dy) студов правее и дальше, чем на a. every — через сколько точек сравнивать.
func (a *plate) edges(b *plate, dx, dy, every int) float64 {
	var sa, sb, saa, sbb, sab [3]float32
	n := 0
	for y := max(0, dy); y < plateN+min(0, dy); y += every {
		from, to := max(0, dx), plateN+min(0, dx)
		i, j := y*plateN+from, (y-dy)*plateN+from-dx
		for ; from < to; from, i, j = from+every, i+every, j+every {
			if !a.ok[i] || !b.ok[j] {
				continue
			}
			n++
			for k := range 3 {
				u, v := float32(a.c[k][i]), float32(b.c[k][j])
				sa[k] += u
				sb[k] += v
				saa[k] += u * u
				sbb[k] += v * v
				sab[k] += u * v
			}
		}
	}
	if n*every*every < 350 {
		return 0
	}
	sum, m, rich := 0.0, float64(n), 0
	for k := range 3 {
		va, vb := float64(saa[k])-float64(sa[k])*float64(sa[k])/m, float64(sbb[k])-float64(sb[k])*float64(sb[k])/m
		if va > m*30 && vb > m*30 {
			sum += (float64(sab[k]) - float64(sa[k])*float64(sb[k])/m) / math.Sqrt(va*vb)
			rich++
		}
	}
	if rich == 0 {
		return 0
	}
	return sum / float64(rich)
}

// match сравнивает отпечатки, как like, но не верит точкам, которые закрыты: пчёлы, токены, игроки и чужие ульи портят
// только свою часть, поэтому хуже всего сошедшиеся точки отбрасываются. 1 — всё сошлось, 0 — ничего общего.
func (a *plate) match(b *plate, dx, dy, every int, keep *bond) float64 {
	ta, tb := a.tones(), b.tones()
	var ib [plateN * plateN]int16
	var diff [3][plateN * plateN]float32
	n := 0
	for y := max(0, dy); y < plateN+min(0, dy); y += every {
		from, to := max(0, dx), plateN+min(0, dx)
		i, j := y*plateN+from, (y-dy)*plateN+from-dx
		for ; from < to; from, i, j = from+every, i+every, j+every {
			if a.ok[i] && b.ok[j] {
				ib[n] = int16(j)
				for k := range 3 {
					diff[k][n] = tb[k][j] - ta[k][i]
				}
				n++
			}
		}
	}
	if n*every*every < plateOver {
		return 0
	}
	var worst [plateN * plateN]float32
	var bias [3]float32
	limit := float32(math.MaxFloat32)
	for round := 0; ; round++ {
		var s [3]float32
		m := float32(0)
		for q := range n {
			if worst[q] <= limit {
				m++
				s[0] += diff[0][q]
				s[1] += diff[1][q]
				s[2] += diff[2][q]
			}
		}
		for k, most := range [3]float32{plateTint, plateTint, plateDusk} {
			bias[k] = max(-most, min(most, s[k]/m))
		}
		sum := float32(0)
		for q := range n {
			x, y, z := diff[0][q]-bias[0], diff[1][q]-bias[1], diff[2][q]-bias[2]
			worst[q] = x*x + y*y + z*z
			sum += worst[q]
		}
		limit = openest(worst[:n], sum)
		if round < plateRounds {
			continue
		}
		var v, vv [3]float32
		miss, m, exact := float32(0), float32(0), 0
		for q := range n {
			if worst[q] > limit {
				continue
			}
			m++
			miss += worst[q]
			for k := range 3 {
				t := tb[k][ib[q]]
				v[k] += t
				vv[k] += t * t
			}
			if worst[q] < 1 {
				exact++
			}
		}
		all := float32(0)
		for k := range 3 {
			all += vv[k] - v[k]*v[k]/m
		}
		if all < m*plateRich {
			return 0
		}
		if keep != nil {
			keep.bias, keep.b = bias, keep.b[:0]
			for q := range n {
				if worst[q] <= limit {
					keep.b = append(keep.b, ib[q])
				}
			}
		}
		// Разброс объяснён, но этого мало: ещё и сами точки должны сойтись цвет в цвет. А если общего видно мало, сойтись
		// могло и случайно.
		few := max(0, 1-float64(n*every*every)/plateFull)
		both := float64(1-miss/all) - plateThin*few + float64(exact)/float64(n)
		return 1 - (1-math.Sqrt(max(0, both/2)))*1.72
	}
}

// vague: пол такой ровный, что по нему не видно, прошёл персонаж d или нет: сошлось бы и так и так. Перевешивает то, что
// висит на экране на одном месте: он сам, пчёлы и искры. Тогда верить клавишам, а не земле. 27 декабря в синем коридоре у
// Rose макрос из-за этого насчитал на 42 студа меньше, чем прошёл. f — что нашёл seek.
func (a *plate) vague(b *plate, d spotXY, f fit) bool {
	if !f.ok() || d.far(f.at) < 1.5 {
		return false
	}
	at := func(s spotXY) (like, fair float64) { // fair — без поправки на то, что общей земли на снимках мало
		x, y := int(math.Round(s.x)), int(math.Round(s.y))
		like = a.match(b, x, y, 1, nil)
		return like, like + a.thin(b, x, y)
	}
	none, went := at(d)
	_, stood := at(f.at)
	if none == 0 && d.far(spotXY{}) > plateApart { // так далеко, что общей земли почти нет: сравнить не с чем, но рисунок есть
		return !(f.sx && f.sy)
	}
	return none == 0 || went >= stood-plateVague // ноль: рисунка нет вовсе
}

// thin — сколько match снимает за то, что общей земли на отпечатках мало.
func (a *plate) thin(b *plate, dx, dy int) float64 {
	n := 0
	for y := max(0, dy); y < plateN+min(0, dy); y++ {
		for x := max(0, dx); x < plateN+min(0, dx); x++ {
			if a.ok[y*plateN+x] && b.ok[(y-dy)*plateN+x-dx] {
				n++
			}
		}
	}
	return plateThin * max(0, 1-float64(n)/plateFull)
}

// bond — на чём держится совпадение: какие точки сошлись и при каком свете.
type bond struct {
	b    []int16
	bias [3]float32
}

// holds — сошлись бы те же точки, если бы персонаж стоял на (dx, dy).
func (k *bond) holds(a, b *plate, dx, dy int) float64 {
	ta, tb := a.tones(), b.tones()
	var s, ss [3]float32
	miss, m := float32(0), float32(0)
	for _, j := range k.b {
		x, y := int(j)%plateN+dx, int(j)/plateN+dy
		if x < 0 || y < 0 || x >= plateN || y >= plateN || !a.ok[y*plateN+x] {
			continue
		}
		m++
		for c := range 3 {
			v := tb[c][j]
			d := v - ta[c][y*plateN+x] - k.bias[c]
			miss += d * d
			s[c] += v
			ss[c] += v * v
		}
	}
	if m < plateOver/2 {
		return 0
	}
	all := float32(0)
	for c := range 3 {
		all += ss[c] - s[c]*s[c]/m
	}
	if all <= 0 {
		return 1
	}
	return float64(1 - miss/all)
}

// learn уточняет отпечаток новым взглядом на то же место: q снят, когда персонаж стоял на at. Земля каждый раз одна и та же, а
// пчёлы, игроки и чужие ульи каждый раз разные. Поэтому совпавшая точка получает голос, несовпавшая теряет, а потеряв
// последний, забывается и в следующий раз берётся заново. За несколько проходов остаётся сама земля.
func (p *plate) learn(q *plate, at spotXY) *plate {
	dx, dy := int(math.Round(at.x)), int(math.Round(at.y))
	var k bond
	if p.match(q, dx, dy, 1, &k) < plateSure || max(math.Abs(float64(k.bias[0])), math.Abs(float64(k.bias[1])), math.Abs(float64(k.bias[2]))) > plateSame {
		return p // при другом свете учиться нечему
	}
	tp, tq := p.tones(), q.tones()
	out := &plate{c: p.c, ok: p.ok, many: p.many, vote: p.vote}
	for i := range p.ok {
		x, y := i%plateN-dx, i/plateN-dy
		if x < 1 || y < 1 || x >= plateN-1 || y >= plateN-1 || !q.ok[y*plateN+x] {
			continue
		}
		j := y*plateN + x
		if !p.ok[i] {
			if u, v := i%plateN-plateR, i/plateN-plateR; u*u+v*v < groundSelf*groundSelf { // тут всегда стоит он сам
				continue
			}
			out.ok[i], out.vote[i] = true, 1
			out.many++
			for c := range 3 {
				out.c[c][i] = q.c[c][j]
			}
			continue
		}
		same := false
		for _, n := range [5]int{j, j - 1, j + 1, j - plateN, j + plateN} { // сдвиг известен только до студа
			if q.ok[n] {
				a, b, c := tq[0][n]-tp[0][i]-k.bias[0], tq[1][n]-tp[1][i]-k.bias[1], tq[2][n]-tp[2][i]-k.bias[2]
				same = same || a*a+b*b+c*c < 2
			}
		}
		switch was := max(1, p.vote[i]); {
		case same:
			out.vote[i] = min(was+1, plateVotes)
		case was > 1:
			out.vote[i] = was - 1
		default:
			out.ok[i], out.vote[i] = false, 0
			out.many--
		}
	}
	if out.many < plateLeast+100 {
		return p
	}
	return out
}

// openest — порог, выше которого остаётся худшая часть, plateCover от всех. all — сумма.
func openest(list []float32, all float32) float32 {
	const bins = 64
	var count [bins]int
	top := all / float32(len(list)) * 4
	if top <= 0 {
		return math.MaxFloat32
	}
	for _, v := range list {
		count[min(bins-1, int(v/top*bins))]++
	}
	left := len(list) - int(float64(len(list))*plateCover)
	for i, c := range count {
		if left -= c; left <= 0 {
			return float32(i+1) / bins * top
		}
	}
	return math.MaxFloat32
}

// fit — куда лёг один отпечаток на другой.
type fit struct {
	at     spotXY  // на сколько персонаж правее и дальше
	like   float64 // насколько похоже
	sx, sy bool    // видно ли это вбок и вперёд: вдоль ровной стенки везде одинаково
	dusk   bool    // свет на отпечатках разный, как днём и ночью
	brink  bool    // лучшее место на краю поиска: дальше могло бы сойтись не хуже
	clash  float64 // какая часть земли противоречит этому месту
	row    bool    // цветы на поле: так же сходится и на соседних, и выбран ближайший к ожидаемому месту
}

func (f fit) ok() bool { return f.like >= plateSure && (f.sx || f.sy) }

// place: по такому сходству можно узнать место с нуля. На кадрах днём и ночью из 865 пар разных мест так не
// ошибся ни разу, а если хватало бы одного направления и обычного сходства, ошибался бы в 14. В симуляции на настоящих полах
// он путал так красный туннель и пол у ульев.
func (f fit) place() bool {
	return f.sx && f.sy && !f.brink && !f.row && f.clash <= clashPlace && f.like >= markPlace && (!f.dusk || f.like >= plateDusky)
}

// seek ищет, где персонаж стоит на b относительно a, не дальше reach студов от near. Сначала по рисунку, это быстрее всего.
// Если землю закрыли пчёлы или в игре настала ночь, то цвет в цвет с поправкой на свет. А если свет ещё и цветной, как на
// закате, остаётся сам цвет земли, но ему одному веры меньше.
func (a *plate) seek(b *plate, near spotXY, reach int) fit {
	if a == nil || b == nil {
		return fit{}
	}
	same := func(f *fit, kept []int16) bool { // та же земля, а не другая, на которой сошёлся только кусок
		f.brink = max(math.Abs(f.at.x-near.x), math.Abs(f.at.y-near.y))+plateSlip > float64(reach)
		f.clash = a.clash(b, int(math.Round(f.at.x)), int(math.Round(f.at.y)), kept)
		return f.clash <= clashMost
	}
	var at lamp
	if f := a.drawn(b, near, reach); f.ok() {
		if a.lit(b, int(math.Round(f.at.x)), int(math.Round(f.at.y)), 1, plateRounds, &at); same(&f, at.b) {
			return f
		}
	}
	light := judge{
		guess: func(dx, dy int) float64 { return a.lit(b, dx, dy, 3, 1, nil) }, hope: litHope,
		same: func(dx, dy, every int) float64 { return a.lit(b, dx, dy, every, plateRounds, nil) },
		holds: func(dx, dy int) func(dx, dy int) float64 {
			a.lit(b, dx, dy, 1, plateRounds, &at)
			return func(dx, dy int) float64 { return at.holds(a, b, dx, dy) }
		},
	}
	f := seekBy(light, near, reach)
	if f.ok() && same(&f, at.b) {
		f.dusk = at.g < .8 || at.g > 1/.8 || at.o < -12 || at.o > 12
		return f
	}
	var by bond
	tint := judge{
		guess: func(dx, dy int) float64 { return a.like(b, dx, dy, 2) }, hope: plateHope,
		same: func(dx, dy, every int) float64 { return a.match(b, dx, dy, every, nil) },
		holds: func(dx, dy int) func(dx, dy int) float64 {
			a.match(b, dx, dy, 1, &by)
			return func(dx, dy int) float64 { return by.holds(a, b, dx, dy) }
		},
	}
	if g := seekBy(tint, near, reach); g.like >= plateTone && same(&g, by.b) {
		return g
	}
	tint.guess = func(dx, dy int) float64 { return a.match(b, dx, dy, 3, nil) }
	if g := seekBy(tint, near, reach); g.like >= plateTone && same(&g, by.b) {
		return g
	}
	f.like = min(f.like, plateSure-.01)
	return f
}

// halved: место то же, просто половину земли закрыло большим пятном, например лучом прожектора. Тогда узнаётся другая
// половина. На кадрах из игры чужое место так сходит за своё в трёх случаях из ста, поэтому отметку по ней не поправить,
// зато видно, что искать себя незачем.
func (a *plate) halved(b *plate, near spotXY) bool {
	for _, side := range [4]spotXY{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		q := &plate{c: b.c, ok: b.ok, many: b.many}
		for i := range q.ok {
			if q.ok[i] && float64(i%plateN-plateR)*side.x+float64(i/plateN-plateR)*side.y < 0 {
				q.ok[i] = false
				q.many--
			}
		}
		if a.seek(q, near, markReach).ok() {
			return true
		}
	}
	return false
}

// judge — чем сравнивать отпечатки, если персонаж стоит на (dx, dy).
type judge struct {
	guess func(dx, dy int) float64        // быстрая прикидка
	hope  float64                         // если и по ней нигде не похоже, дальше не искать
	same  func(dx, dy, every int) float64 // тщательно
	holds func(dx, dy int) func(dx, dy int) float64
}

// drawn ищет место по рисунку: точно и быстро, пока свет тот же и закрыто немного.
func (a *plate) drawn(b *plate, near spotXY, reach int) (out fit) {
	cx, cy := int(math.Round(near.x)), int(math.Round(near.y))
	type try struct {
		x, y int
		v    float64
	}
	var rough []try
	top := -1.0
	for y := -reach; y <= reach; y += 2 {
		for x := -reach; x <= reach; x += 2 {
			v := a.edges(b, cx+x, cy+y, 2)
			rough = append(rough, try{x, y, v})
			top = max(top, v)
		}
	}
	if top < plateSure-.25 {
		out.like = top
		return
	}
	slices.SortStableFunc(rough, func(p, q try) int { return cmp.Compare(q.v, p.v) })
	wide := 2*reach + 3
	seen := make([]float64, wide*wide)
	at := func(x, y int) *float64 { return &seen[(y+reach+1)*wide+x+reach+1] }
	best := try{v: -1}
	for i, r := range rough {
		if r.v < top-.15 || i > 40 {
			break
		}
		for y := r.y - 1; y <= r.y+1; y++ {
			for x := r.x - 1; x <= r.x+1; x++ {
				p := at(x, y)
				if *p != 0 {
					continue
				}
				if *p = a.edges(b, cx+x, cy+y, 1); *p > best.v {
					best = try{x, y, *p}
				}
			}
		}
	}
	if best.v < plateSure {
		return
	}
	hue := a.match(b, cx+best.x, cy+best.y, 1, nil)
	if hue < plateHue { // светлое на светлом, но цвет другой
		return
	}
	out.like, out.sx, out.sy = max(best.v, hue), abs(best.x) < reach, abs(best.y) < reach
	for i, v := range seen {
		if v < best.v-plateEdge || v == 0 {
			continue
		}
		dx, dy := math.Abs(float64(i%wide-reach-1-best.x)), math.Abs(float64(i/wide-reach-1-best.y))
		out.sx, out.sy = out.sx && dx <= plateSlip, out.sy && dy <= plateSlip
	}
	out.at = spotXY{float64(cx + best.x), float64(cy + best.y)}
	side := func(dx, dy int) float64 {
		if v := *at(best.x+dx, best.y+dy); v != 0 {
			return v
		}
		return a.edges(b, cx+best.x+dx, cy+best.y+dy, 1)
	}
	peak := func(l, r float64) float64 { // вершина между целыми студами
		if d := l + r - 2*best.v; d < -1e-6 {
			return clamp((l-r)/(2*d), -.5, .5)
		}
		return 0
	}
	if abs(best.x) <= reach && abs(best.y) <= reach {
		out.at.x += peak(side(-1, 0), side(1, 0))
		out.at.y += peak(side(0, -1), side(0, 1))
	}
	return
}

func seekBy(j judge, near spotXY, reach int) (out fit) {
	cx, cy := int(math.Round(near.x)), int(math.Round(near.y))
	type try struct {
		x, y int
		v    float64
	}
	var rough []try
	top := -1.0
	for y := -reach; y <= reach; y += 2 {
		for x := -reach; x <= reach; x += 2 {
			v := j.guess(cx+x, cy+y)
			rough = append(rough, try{x, y, v})
			top = max(top, v)
		}
	}
	if top < j.hope {
		out.like = max(0, top)
		return
	}
	better := func(p, q try) int { return cmp.Compare(q.v, p.v) }
	slices.SortStableFunc(rough, better)
	rough = rough[:min(plateTries, len(rough))]
	for i, r := range rough {
		rough[i].v = j.same(cx+r.x, cy+r.y, 2)
	}
	slices.SortStableFunc(rough, better)
	wide := 2*reach + 5
	seen := make([]float64, wide*wide)
	look := func(x, y int) float64 {
		p := &seen[(y+reach+2)*wide+x+reach+2]
		if *p == 0 {
			*p = max(j.same(cx+x, cy+y, 1), 1e-6)
		}
		return *p
	}
	best := try{v: -1}
	for i, r := range rough {
		if i > 0 && r.v < rough[0].v-plateEdge || i > 3 {
			break
		}
		if i > 0 && max(abs(r.x-best.x), abs(r.y-best.y)) <= 2 { // это место уже осмотрено
			continue
		}
		at := try{r.x, r.y, look(r.x, r.y)}
		for y := max(-reach-1, r.y-1); y <= min(reach+1, r.y+1); y++ {
			for x := max(-reach-1, r.x-1); x <= min(reach+1, r.x+1); x++ {
				if v := look(x, y); v > at.v {
					at = try{x, y, v}
				}
			}
		}
		if at.v > best.v {
			best = at
		}
	}
	out.like, out.sx, out.sy = best.v, abs(best.x) < reach, abs(best.y) < reach
	out.at = spotXY{float64(cx + best.x), float64(cy + best.y)}
	if out.like < plateSure {
		return
	}
	// Так же ли всё сходится и в другом месте? Вдоль ровной стенки сходится везде, и сказать можно только одно из двух.
	holds := j.holds(cx+best.x, cy+best.y)
	most := holds(cx+best.x, cy+best.y)
	for y := -reach; y <= reach; y += 2 {
		for x := -reach; x <= reach; x += 2 {
			dx, dy := math.Abs(float64(x-best.x)), math.Abs(float64(y-best.y))
			if max(dx, dy) > plateSlip && holds(cx+x, cy+y) >= most-plateEdge {
				out.sx, out.sy = out.sx && dx <= plateSlip, out.sy && dy <= plateSlip
			}
		}
	}
	// Цветы на полях стоят ровно через каждые 4 студа, а их цвета на каждом сервере свои. С памятью с другого сервера поле
	// сходится одинаково хорошо и на соседнем цветке: сравнить с ним честно, а не только по точкам, что сошлись здесь.
	// 27 декабря на Sunflower макрос так принял соседний цветок за свой, прошёл лишние 7 студов и упёрся в забор.
	// Из одинаковых цветков верить надо ближайшему к тому месту, где персонаж и должен быть.
	if out.sx || out.sy {
		fair := best.v - flowerEdge
		var wx, wy bool // куда ещё сходится так же
		for y := -flowerStep; y <= flowerStep; y += flowerStep {
			for x := -flowerStep; x <= flowerStep; x += flowerStep {
				if x == 0 && y == 0 || j.same(cx+best.x+x, cy+best.y+y, 1) < fair {
					continue
				}
				if j.same(cx+best.x+x/2, cy+best.y+y/2, 1) > best.v-flowerGap { // между цветками не хуже: это не поле, а просто ровно
					continue
				}
				wx, wy = wx || x != 0, wy || y != 0
			}
		}
		if out.row = wx || wy; out.row {
			at, own := best, best
			if wx {
				own.x -= flowerStep * int(math.Round(float64(best.x)/flowerStep))
			}
			if wy {
				own.y -= flowerStep * int(math.Round(float64(best.y)/flowerStep))
			}
			at.v = -1
			for y := own.y - 1; y <= own.y+1; y++ {
				for x := own.x - 1; x <= own.x+1; x++ {
					if v := look(x, y); v > at.v {
						at = try{x, y, v}
					}
				}
			}
			if at.v >= fair-flowerEdge {
				best = at
				out.at = spotXY{float64(cx + best.x), float64(cy + best.y)}
			} else { // на своём месте не сходится, а где из одинаковых, не понять
				out.sx, out.sy = out.sx && !wx, out.sy && !wy
			}
		}
	}
	peak := func(l, r float64) float64 { // вершина между целыми студами
		if d := l + r - 2*best.v; d < -1e-6 {
			return clamp((l-r)/(2*d), -.5, .5)
		}
		return 0
	}
	if abs(best.x) <= reach && abs(best.y) <= reach {
		out.at.x += peak(look(best.x-1, best.y), look(best.x+1, best.y))
		out.at.y += peak(look(best.x, best.y-1), look(best.x, best.y+1))
	}
	return
}
