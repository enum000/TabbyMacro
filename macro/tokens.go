package main

import (
	"errors"
	"fmt"
	"image"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Токены на поле: какие бывают, как их находит нейросеть и где они лежат относительно персонажа.

// Собирать ли токен. Какой важнее, решает порядок списка на вкладке «Токены».
const (
	tokNever = iota // не идти за ним
	tokNear         // только если он рядом
	tokTake         // собирать
)

type tokenKind struct {
	ID    string        `json:"id"`
	Name  string        `json:"name"`
	Level int           `json:"level"` // собирать ли, пока человек это не поменял
	life  time.Duration // сколько токен лежит на поле
}

// Порядок тот же, что у ответов нейросети. В конце зелёные круги, их нейросеть не ищет.
var tokenKinds = []tokenKind{
	{"tokenlink", "Token Link", tokTake, 4 * time.Second},
	{"melody", "Melody", tokTake, 8 * time.Second},
	{"focus", "Focus", tokTake, 4 * time.Second},
	{"haste", "Haste", tokTake, 4 * time.Second},
	{"blueboost", "Blue Boost", tokTake, 4 * time.Second},
	{"redboost", "Red Boost", tokTake, 4 * time.Second},
	{"bluebomb", "Blue Bomb", tokTake, 4 * time.Second},
	{"redbomb", "Red Bomb", tokTake, 4 * time.Second},
	{"buzzbomb", "Buzz Bomb", tokTake, 4 * time.Second},
	{"balloon", "Inflate Balloon", tokTake, 4 * time.Second},
	{"babylove", "Baby Love", tokTake, 8 * time.Second},
	{"puppylove", "Puppy Love", tokTake, 8 * time.Second},
	{"honeymark", "Honey Mark", tokNear, 4 * time.Second},
	{"pollenmark", "Pollen Mark", tokNear, 4 * time.Second},
	{"honey", "Мёд", tokNear, 10 * time.Second},
	{"loot", "Добыча: ягоды, семечки, печенье", tokTake, 15 * time.Second},
	{"inspire", "Inspire: звёздочка", tokTake, 4 * time.Second},
	{"rage", "Rage", tokTake, 4 * time.Second},
	{"whiteboost", "White Boost", tokTake, 4 * time.Second},
	{"marksurge", "Mark Surge", tokTake, 4 * time.Second},
	{"pulse", "Pulse", tokTake, 4 * time.Second},
	{"bombsync", "Bomb Sync", tokTake, 4 * time.Second},
	{"haze", "Pollen Haze", tokTake, 4 * time.Second},
	{"fuzz", "Fuzz Bombs", tokTake, 4 * time.Second},
	{"frog", "Summon Frog", tokTake, 4 * time.Second},
	{"triangulate", "Triangulate", tokTake, 4 * time.Second},
	{"party", "Surprise Party", tokTake, 4 * time.Second},
	{"target", "Target Practice", tokTake, 4 * time.Second},
	{"flame", "Огонь: Flame Fuel, Inferno", tokTake, 4 * time.Second},
	{"festive", "Праздник: Gift, Blessing, Cheer", tokTake, 8 * time.Second},
	{"glob", "Gumdrops: Glob, Gumdrop Barrage", tokTake, 4 * time.Second},
	{"beamstorm", "Beamstorm", tokTake, 4 * time.Second},
	{"fetch", "Fetch", tokTake, 4 * time.Second},
	{"scratch", "Scratch", tokTake, 4 * time.Second},
	{"tabbylove", "Tabby Love", tokTake, 4 * time.Second},
	{"impale", "Impale", tokTake, 4 * time.Second},
	{"windy", "Погода: Rain Cloud, Tornado", tokTake, 4 * time.Second},
	{"digital", "Digital Bee: Glitch, Mind Hack, Smile", tokTake, 4 * time.Second},
	{"trinket", "Редкие: Snowglobe, Festive Mark", tokTake, 4 * time.Second},
	{"other", "Все остальные", tokNear, 4 * time.Second},
	// дальше не токены и не нейросеть, см. tokens_rings.go и tokens_targets.go
	{"starshower", "Star Shower: встаёт в зелёный круг", tokTake, starFall},
	{"coconut", "Кокосы: большие зелёные круги", tokTake, nutFall},
	{"precise", "Precise Mark: фиолетовый круг Precise Bee", tokTake, 5 * time.Second},
	{"bullseye", "Мишени Precise Bee: оранжевые круги", tokTake, 5 * time.Second},
}

// Порядок важности, пока человек его не поменял.
var tokenOrder = strings.Fields(`tokenlink inspire precise starshower bullseye target
	babylove puppylove tabbylove melody focus haste blueboost redboost whiteboost rage marksurge pulse
	bombsync bluebomb redbomb buzzbomb fuzz haze balloon party festive glob frog triangulate beamstorm
	flame scratch fetch impale windy digital trinket coconut loot
	honeymark pollenmark honey other`)

// orderBefore — порядок до мишеней Precise Bee. Кто его не менял, получает новый.
var orderBefore = strings.Fields(`tokenlink inspire starshower
	babylove puppylove tabbylove melody focus haste blueboost redboost whiteboost rage marksurge pulse
	bombsync bluebomb redbomb buzzbomb fuzz haze balloon party festive glob frog target triangulate beamstorm
	flame scratch fetch impale windy digital trinket coconut loot
	honeymark pollenmark honey other`)

// fixTokens возвращает список, в котором каждый вид есть ровно один раз, и убирает лишнее из levels.
func fixTokens(order []string, levels map[string]int) ([]string, map[string]int) {
	kept := map[string]int{}
	var first []string // до 0.14.0 списка не было, но были токены «первым делом»
	for _, id := range tokenOrder {
		k := tokenKinds[slices.IndexFunc(tokenKinds, func(k tokenKind) bool { return k.ID == id })]
		v, ok := levels[id]
		if v > tokTake {
			first = append(first, id)
		}
		if v = min(v, tokTake); ok && v >= tokNever && v != k.Level {
			kept[id] = v
		}
	}
	if slices.Equal(order, orderBefore) {
		order = nil
	}
	if len(order) == 0 { // Token Link и другие главные остаются выше того, что добавил человек
		order = slices.Concat(tokenOrder[:6], first, tokenOrder)
	}
	var out []string
	for _, id := range order {
		if slices.Contains(tokenOrder, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for i, id := range tokenOrder { // новый вид встаёт сразу за своим соседом
		if !slices.Contains(out, id) {
			at := 0
			if i > 0 {
				at = slices.Index(out, tokenOrder[i-1]) + 1
			}
			out = slices.Insert(out, at, id)
		}
	}
	return out, kept
}

// tokenRanks — место каждого вида: 0 самый важный. Те, что «только если рядом», всегда ниже тех, что собирают.
func (c Config) tokenRanks() []int {
	out := make([]int, len(tokenKinds))
	for i, k := range tokenKinds {
		out[i] = slices.Index(c.TokenOrder, k.ID) + (tokTake-c.tokenLevel(k.ID))*len(tokenKinds)
	}
	return out
}

// Нижняя граница уверенности: чем она выше, тем меньше макрос бегает за тем, что токеном не является.
const tokenSure = 0.45

// Находка послабее сама ничего не значит, но помогает не потерять токен, который макрос уже видел хорошо.
const tokenWeak = 0.25

// strong оставляет только уверенные находки, остальные — отдельно.
func strong(list []token) (sure, weak []token) {
	for _, t := range list {
		if t.ring != nil || t.sure >= tokenSure {
			sure = append(sure, t)
		} else {
			weak = append(weak, t)
		}
	}
	return sure, weak
}

const tokenStale = 700 * time.Millisecond // дольше прошлый взгляд уже ничего не значит

// token — токен на снимке экрана.
type token struct {
	kind int
	sure float64
	at   image.Rectangle // в окне игры
	ring *ring           // не токен, а зелёный круг на земле
}

func (t token) mid() (x, y float64) {
	return float64(t.at.Min.X+t.at.Max.X) / 2, float64(t.at.Min.Y+t.at.Max.Y) / 2
}

// tokenEye находит токены на снимке. На слабом компьютере смотрит на уменьшенную картинку.
type tokenEye struct {
	busy   sync.Mutex // нейросеть считает один снимок за раз
	mu     sync.Mutex // а готовый ответ можно забрать, не дожидаясь следующего
	net    *tokenNet
	err    error
	high   int           // высота картинки для нейросети
	took   time.Duration // сколько занял последний взгляд
	slow   int           // сколько раз подряд это было слишком долго
	last   []token
	lastAt time.Time
	hold   bool              // окошко «Токены» открыто, снимок ещё понадобится
	shot   *image.RGBA       // снимок последнего взгляда
	part   image.Rectangle   // какую его часть смотрела нейросеть
	own    []image.Rectangle // окошки макроса, если Windows не умеет прятать их от снимков
}

// theTokens — одни глаза на весь макрос: и для сбора, и для окошка «Что видит макрос».
var theTokens tokenEye

const (
	eyeHigh = 640 // крупнее не нужно: на экзамене на 768 нейросеть узнаёт не больше
	eyeMid  = 512
	eyeLow  = 448
	eyeLong = 120 * time.Millisecond // если стабильно дольше, картинка становится поменьше: токены лежат всего несколько секунд
	eyeSlow = 180 * time.Millisecond // а если и это не помогло, совсем маленькой
)

// snap — снимок окна игры, целиком или только нужная часть.
type snap struct {
	img *image.RGBA // точки считаются от угла окна
	eye lens
	at  image.Rectangle // где искать; пусто — на всём снимке
}

// find ищет токены и зелёные круги. Отдаёт и слабые находки, см. strong.
func (y *tokenEye) find(s snap) ([]token, error) {
	y.busy.Lock()
	defer y.busy.Unlock()
	if y.net == nil && y.err == nil {
		if y.net, y.err = loadNet(tokenWeights()); y.err == nil && y.net.classes != kindStar {
			y.err = fmt.Errorf("нейросеть знает %d видов токенов, а в списке %d", y.net.classes, kindStar)
		}
		y.mu.Lock()
		y.high = eyeHigh
		y.mu.Unlock()
	}
	if y.err != nil {
		return nil, y.err
	}
	t0 := time.Now()
	size, in := s.eye.size, s.img.Rect
	if !s.at.Empty() {
		in = in.Intersect(s.at)
	}
	full := image.Pt(max(16, (size.X*y.high/size.Y+8)/16*16), y.high)
	part := netPart(size, full, in)
	if part.Empty() {
		return nil, errors.New("снимок слишком маленький")
	}
	x := y.net.take(part.Dx(), part.Dy(), 3)
	y.net.picture(s.img, size, full, part.Min, x)
	out := y.net.forward(x)
	y.net.free(x)
	list := y.net.boxes(out, part.Min, float64(size.X)/float64(full.X), float64(size.Y)/float64(full.Y))
	y.net.free(out)
	list = append(list, rings(s.img, s.eye)...)
	list = append(list, targets(s.img, s.eye)...)
	y.mu.Lock()
	defer y.mu.Unlock()
	list = slices.DeleteFunc(list, func(t token) bool {
		a, b := t.mid()
		if t.ring != nil {
			a, b = s.eye.screen(t.ring.right, t.ring.ahead, 0)
		}
		return covered(size, a, b) || slices.ContainsFunc(y.own, func(r image.Rectangle) bool { return image.Pt(int(a), int(b)).In(r) })
	})
	y.took = time.Since(t0)
	y.fit()
	y.last, _ = strong(list)
	y.lastAt, y.shot, y.part = time.Now(), nil, in
	if y.hold && s.img.Rect.Size() == size {
		y.shot = s.img
	}
	return list, nil
}

// fit подбирает размер картинки под процессор. Один долгий взгляд ничего не значит: могла помешать загрузка игры.
func (y *tokenEye) fit() {
	most, next := time.Duration(math.MaxInt64), y.high
	switch y.high {
	case eyeHigh:
		most, next = eyeLong, eyeMid
	case eyeMid:
		most, next = eyeSlow, eyeLow
	}
	if y.took <= most {
		y.slow = 0
		return
	}
	if y.slow++; y.slow >= 5 {
		y.slow, y.high = 0, next
	}
}

// hide говорит, где на снимке лежат окошки самого макроса: значки в них не токены.
func (y *tokenEye) hide(own []image.Rectangle) {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.own = own
}

// keep велит хранить снимки для окошка «Токены».
func (y *tokenEye) keep(on bool) {
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.hold = on; !on {
		y.shot = nil
	}
}

// shown: окошко «Токены» открыто, ему нужен весь экран.
func (y *tokenEye) shown() bool {
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.hold
}

func (y *tokenEye) spent() time.Duration {
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.took
}

// tall — какой высоты картинка для нейросети сейчас.
func (y *tokenEye) tall() int {
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.high
}

// fresh — находки последнего взгляда для окошка «Что видит макрос». Само оно не ищет: ok=false, если сейчас никто не смотрит.
func (y *tokenEye) fresh() (list []token, ok bool) {
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.last, time.Since(y.lastAt) < tokenStale
}

// tokenSight — строка про токены в окошке «Что видит макрос».
func tokenSight(size image.Point, list []token, ranks []int) sight {
	s := sight{id: "tokens", name: "Токены", text: "Сейчас нет", at: image.Rect(size.X/3, size.Y/3, size.X*2/3, size.Y*2/3)}
	if len(list) == 0 {
		return s
	}
	count := map[int]int{}
	best := list[0]
	for _, t := range list {
		if count[t.kind]++; ranks[t.kind] < ranks[best.kind] {
			best = t
		}
	}
	s.ok, s.at = true, best.at.Inset(-4)
	s.text = strings.SplitN(tokenKinds[best.kind].Name, ":", 2)[0]
	if count[best.kind] > 1 {
		s.text += fmt.Sprintf(" ×%d", count[best.kind])
	}
	if rest := len(list) - count[best.kind]; rest > 0 {
		s.text += fmt.Sprintf(" и ещё %d", rest)
	}
	return s
}

// eyeThreads: сколько ядер занимать. Игре нужны свои, поэтому на слабом процессоре берётся одно.
func eyeThreads() int { return max(1, min(4, runtime.NumCPU()/4)) }

// covered: в этом месте экрана всегда лежат кнопки и меню игры, токенов там нет.
func covered(size image.Point, x, y float64) bool {
	w, h := float64(size.X), float64(size.Y)
	return y < 165 || // мёд, рюкзак, значки бафов и подсказка с E
		x < menuW && y < h-120 || // меню со статистикой
		x < 80 && y > h-90 || // замок в углу
		y > h-195 && math.Abs(x-w/2) < 345 || // слоты
		y > h-165 && x > w/2+300 && x < w/2+500 || // значки справа от слотов
		x > w-450 && y > h-270 || // сообщения игры
		x > w-155 && math.Abs(y-h*.43) < 75 || // таймер праздника
		x > w-235 && math.Abs(y-h*.43-130) < 60 || // событие под ним, с подарком
		x > w-120 && y < 220 // кнопка со знаком вопроса
}

// blend — какие точки исходного снимка и с каким весом складываются в одну точку уменьшенного.
type blend struct {
	from int
	w    []float32
}

func blends(from, to int) []blend {
	out := make([]blend, to)
	k := float64(from) / float64(to)
	for i := range out {
		a, b := float64(i)*k, float64(i+1)*k
		if k < 1 { // снимок меньше, чем нужно: растягиваем плавно
			c := min(max((a+b)/2-.5, 0), float64(from-1))
			j := min(int(c), max(0, from-2))
			out[i] = blend{j, []float32{float32(1 - (c - float64(j))), float32(c - float64(j))}}
			if from == 1 {
				out[i].w = out[i].w[:1]
			}
			continue
		}
		s := blend{from: int(a)}
		for j := s.from; j < from && float64(j) < b-1e-9; j++ {
			s.w = append(s.w, float32((min(b, float64(j+1))-max(a, float64(j)))/k))
		}
		out[i] = s
	}
	return out
}

// netPart — какие клетки 16×16 уменьшенной картинки full целиком попадают в кусок in окна size.
func netPart(size, full image.Point, in image.Rectangle) image.Rectangle {
	fit := func(from, to, size, full int) (a, b int) {
		k := float64(full) / float64(size) / 16
		return int(math.Ceil(float64(from)*k - 1e-6)), int(math.Floor(float64(to)*k + 1e-6))
	}
	x0, x1 := fit(in.Min.X, in.Max.X, size.X, full.X)
	y0, y1 := fit(in.Min.Y, in.Max.Y, size.Y, full.Y)
	if x0 >= x1 || y0 >= y1 {
		return image.Rectangle{}
	}
	return image.Rect(x0*16, y0*16, x1*16, y1*16)
}

// picture уменьшает снимок окна size до размеров full, берёт оттуда кусок x, который начинается в at,
// и раскладывает цвета в порядке синий, зелёный, красный.
func (n *tokenNet) picture(img *image.RGBA, size, full, at image.Point, x *grid) {
	cols, rows := blends(size.X, full.X)[at.X:][:x.w], blends(size.Y, full.Y)[at.Y:][:x.h]
	left := cols[0].from
	last := cols[x.w-1]
	wide := last.from + len(last.w) - left
	n.crew.each(x.h, 8, func(from, to int) {
		row := make([]float32, (wide+1)*4) // одна лишняя точка, чтобы считать по две
		for y := from; y < to; y++ {
			clear(row)
			for j, k := range rows[y].w {
				blendRow(row, img.Pix[img.PixOffset(left, rows[y].from+j):][:wide*4], k/255)
			}
			d := x.v[y*x.w*3:][:x.w*3]
			for i, c := range cols {
				var u, g, r float32
				s := row[(c.from-left)*4:][:len(c.w)*4]
				for j, k := range c.w {
					p := s[j*4:][:4]
					u, g, r = u+p[2]*k, g+p[1]*k, r+p[0]*k
				}
				d[i*3], d[i*3+1], d[i*3+2] = u, g, r
			}
		}
	})
}

// blendRow прибавляет к сумме строку снимка с весом k.
func blendRow(row []float32, pix []byte, k float32) {
	at := 0
	if n := len(pix) / 8 * 8; fastCPU && n > 0 {
		addRow(&row[0], &pix[0], k, n)
		at = n
	}
	for i, v := range pix[at:] {
		row[at+i] += float32(v) * k
	}
}

// boxes превращает ответ нейросети в список токенов; at — где начинался её кусок картинки, kx и ky возвращают размеры окна.
func (n *tokenNet) boxes(o *grid, at image.Point, kx, ky float64) []token {
	least := float32(math.Log(tokenWeak / (1 - tokenWeak)))
	best, kind := make([]float32, o.w*o.h), make([]int, o.w*o.h)
	for i := range best {
		v := o.v[i*o.c:][:n.classes]
		best[i] = v[0]
		for k, s := range v {
			if s > best[i] {
				best[i], kind[i] = s, k
			}
		}
	}
	var out []token
	for y := range o.h {
	cell:
		for x := range o.w {
			i := y*o.w + x
			if best[i] < least {
				continue
			}
			for v := max(0, y-1); v <= min(o.h-1, y+1); v++ {
				for u := max(0, x-1); u <= min(o.w-1, x+1); u++ {
					if best[v*o.w+u] > best[i] {
						continue cell
					}
				}
			}
			q := o.v[i*o.c+n.classes:][:4]
			cx, cy := (float64(at.X)+(float64(x)+.5+float64(q[0]))*8)*kx, (float64(at.Y)+(float64(y)+.5+float64(q[1]))*8)*ky
			w, h := 16*math.Exp(min(2, float64(q[2])))*kx, 16*math.Exp(min(2, float64(q[3])))*ky
			out = append(out, token{kind[i], 1 / (1 + math.Exp(-float64(best[i]))), image.Rect(int(cx-w), int(cy-h), int(cx+w), int(cy+h)), nil})
		}
	}
	slices.SortFunc(out, func(a, b token) int { return int(math.Copysign(1, b.sure-a.sure)) })
	var keep []token
	for _, t := range out {
		if !slices.ContainsFunc(keep, func(k token) bool { return share(k.at, t.at) > .45 }) {
			keep = append(keep, t)
		}
	}
	return keep
}

// share — какую часть занимает общее место двух рамок.
func share(a, b image.Rectangle) float64 {
	c := a.Intersect(b)
	both := float64(c.Dx() * c.Dy())
	return both / (float64(a.Dx()*a.Dy()+b.Dx()*b.Dy()) - both + 1e-9)
}

// --- где это на поле ---

// Камера макроса отдалена до упора и наклонена всегда одинаково. Размеры сняты с клеток поля на снимках из игры:
// сетка, посчитанная по этим числам, ложится на настоящую с ошибкой меньше точки.
const (
	camPitch = 56.3 // на сколько градусов камера смотрит вниз
	camHigh  = 52.0 // высота камеры над полем, студы
	camFocus = 4.5  // камера смотрит в голову персонажа
	tokHigh  = 2.5  // середина токена над полем
	camTurn  = 45.0 // один поворот клавишей
)

// lens — откуда смотрит камера.
type lens struct {
	size  image.Point
	pitch float64 // градусы
}

func (l lens) place() (f, sin, cos, high, back float64) {
	f = float64(l.size.Y) / 2 / math.Tan(35*math.Pi/180)
	dist := (camHigh - camFocus) / math.Sin(camPitch*math.Pi/180)
	sin, cos = math.Sincos(l.pitch * math.Pi / 180)
	return f, sin, cos, camFocus + dist*sin, dist * cos
}

// ground: на сколько студов правее и дальше персонажа лежит точка экрана, если она на высоте h над полем.
func (l lens) ground(x, y, h float64) (right, ahead float64, ok bool) {
	f, sin, cos, high, back := l.place()
	u, v := (x-float64(l.size.X)/2)/f, (y-float64(l.size.Y)/2)/f
	down := sin + v*cos
	if down < .15 { // почти горизонт
		return 0, 0, false
	}
	t := (high - h) / down
	return u * t, t*(cos-v*sin) - back, true
}

// screen — обратное: где на экране точка поля.
func (l lens) screen(right, ahead, h float64) (x, y float64) {
	f, sin, cos, high, back := l.place()
	a, d := ahead+back, high-h
	z := a*cos + d*sin
	return float64(l.size.X)/2 + f*right/z, float64(l.size.Y)/2 + f*(d*cos-a*sin)/z
}
