//go:build kit

package main

import (
	"errors"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// meadow — поле с токенами: они появляются вокруг персонажа, лежат несколько секунд и собираются, если пройти рядом.
type meadow struct {
	*sim
	eng     *Engine
	pitch   float64
	rnd     *rand.Rand
	list    []*lying
	next    time.Duration
	at      time.Duration
	every   time.Duration
	got     map[int]int
	born    map[int]int
	skew    float64 // на сколько настоящая скорость отличается от той, что видит макрос
	deaf    bool    // клавиши поворота не работают
	stuckAt bool    // камера поворачивается, а по полю этого не видно
	flipped bool
	behind  time.Duration // на сколько картинка поля запаздывает за камерой
	wasYaw  []yawAt
	hide    func(m *meadow, l *lying) bool
	far     float64 // дальше всего от середины
	turns   int
	mouse   float64 // на сколько градусов наклоняет одна точка мыши
	blank   *image.RGBA
	walls   bool          // вокруг стоят столбы, по ним видно наклон
	rings   []*lying      // зелёные круги; что в них упало, поймает тот, кто внутри
	sky     time.Duration // как часто падают
	skyAt   time.Duration
	aims    []*lying      // мишени Precise Bee: по ним надо пробежать
	hunt    time.Duration // как часто пчела их кладёт
	huntAt  time.Duration
	mark    lying // где стоит Precise Mark
	markOn  time.Duration
	markBy  time.Duration // сколько из этого времени персонаж был рядом
	took    time.Duration // сколько макрос думает над снимком
	dull    float64       // какая доля находок слабая
	rest    time.Duration // и сколько отдыхает
}

type yawAt struct {
	at  time.Time
	yaw float64
}

type lying struct {
	kind  int
	x, z  float64
	until time.Time
	fixed bool // собрать нельзя
}

func newMeadow(seed int64) *meadow {
	m := &meadow{sim: newSim(), pitch: camPitch, rnd: rand.New(rand.NewSource(seed)), every: 900 * time.Millisecond, got: map[int]int{}, born: map[int]int{}, skew: 1, mouse: .12, took: 60 * time.Millisecond, rest: 40 * time.Millisecond}
	m.x, m.z = m.fx, m.fz
	return m
}

func (m *meadow) Window() (image.Point, bool) { return image.Pt(1920, 1351), true }
func (m *meadow) Capture(r image.Rectangle) (*image.RGBA, error) {
	defer m.lock()()
	if l := (lens{image.Pt(1920, 1351), m.pitch}); m.boxes != nil && groundBox(l).In(r) {
		img := image.NewRGBA(r)
		paintGround(img.SubImage(groundBox(l)).(*image.RGBA), l, m.x, m.z, m.yaw, false)
		return img, nil
	}
	if walking := m.down[KeyW] || m.down[KeyA] || m.down[KeyS] || m.down[KeyD]; r.Dx() < 1920 || walking { // на ходу поле никто не сверяет
		if m.blank == nil {
			m.blank = image.NewRGBA(image.Rect(0, 0, 1920, 1351))
		}
		return m.blank.SubImage(r).(*image.RGBA), nil
	}
	img := image.NewRGBA(r)
	{ // у каждой клетки свой цвет, поэтому поворот камеры видно
		l := lens{image.Pt(1920, 1351), m.pitch}
		for y := 0; y < 1351; y += 2 {
			for x := 0; x < 1920; x += 2 {
				a, b, ok := l.ground(float64(x), float64(y), 0)
				if !ok {
					continue
				}
				yaw := m.yaw
				if m.stuckAt {
					yaw = 0
				}
				if m.behind > 0 {
					yaw = 0
					for _, w := range m.wasYaw {
						if m.now.Sub(w.at) >= m.behind {
							yaw = w.yaw
						}
					}
				}
				u, v := spinBy(a, b, yaw)
				i, j := int(math.Floor((m.x+u)/4)), int(math.Floor((m.z+v)/4))
				h := uint32(i*7349+j*9151+100000) * 2654435761
				for d := range 4 {
					p := img.PixOffset(x+d%2, y+d/2)
					if (image.Point{x + d%2, y + d/2}).In(r) {
						img.Pix[p], img.Pix[p+1], img.Pix[p+2], img.Pix[p+3] = uint8(h>>8), uint8(h>>16), uint8(h>>24), 255
					}
				}
			}
		}
		if m.walls {
			poles(img, l)
		}
	}
	return img, nil
}

func spinBy(r, a, yaw float64) (x, z float64) {
	s, c := math.Sincos(yaw)
	return r*c + a*s, a*c - r*s
}

func (m *meadow) MoveMouse(dx, dy int) {
	defer m.lock()()
	if m.down[MouseR] {
		m.pitch = min(80, m.pitch+float64(dy)*m.mouse)
	}
}

func (m *meadow) Send(k Key, d bool) {
	if k == KeyLeft || k == KeyRight {
		if d {
			m.turns++
		}
		if m.deaf {
			return
		}
		if m.flipped {
			k = map[Key]Key{KeyLeft: KeyRight, KeyRight: KeyLeft}[k]
		}
	}
	m.sim.Send(k, d)
	if k == KeyLeft || k == KeyRight {
		m.wasYaw = append(m.wasYaw, yawAt{m.now, m.yaw})
	}
}

func (m *meadow) Sleep(d time.Duration) {
	defer m.lock()()
	for d > 0 {
		q := min(d, 5*time.Millisecond)
		d -= q
		x, z := m.x, m.z
		m.step(q)
		m.x, m.z = x+(m.x-x)*m.skew, z+(m.z-z)*m.skew
		m.far = max(m.far, math.Abs(m.x-m.fx), math.Abs(m.z-m.fz))
		if m.at += q; m.at >= m.next {
			m.next = m.at + m.every
			k := m.rnd.Intn(17)
			m.born[k]++
			x, z := clamp(m.x+m.rnd.Float64()*44-22, m.fx-17, m.fx+17), clamp(m.z+m.rnd.Float64()*44-22, m.fz-17, m.fz+17)
			m.list = append(m.list, &lying{kind: k, x: x, z: z, until: m.now.Add(tokenKinds[k].life)})
		}
		if m.sky > 0 && m.at >= m.skyAt { // звёзды падают пачкой, как в игре, иногда кокос
			m.skyAt = m.at + m.sky
			for i := range 5 {
				k := kindStar + btoi(i == 4)
				m.born[k]++
				x, z := clamp(m.x+m.rnd.Float64()*50-25, m.fx-20, m.fx+20), clamp(m.z+m.rnd.Float64()*50-25, m.fz-20, m.fz+20)
				m.rings = append(m.rings, &lying{kind: k, x: x, z: z, until: m.now.Add(time.Duration(i)*400*time.Millisecond + tokenKinds[k].life)})
			}
		}
		if m.hunt > 0 && m.at >= m.huntAt { // две ближе, фиолетовая дальше всех
			m.huntAt = m.at + m.hunt
			for i, far := range []float64{12 + m.rnd.Float64()*8, 18 + m.rnd.Float64()*8, 28 + m.rnd.Float64()*8} {
				s, c := math.Sincos(m.rnd.Float64() * 2 * math.Pi)
				k := kindTarget - btoi(i == 2)
				m.born[k]++
				m.aims = append(m.aims, &lying{kind: k, x: clamp(m.x+far*s, m.fx-40, m.fx+40), z: clamp(m.z+far*c, m.fz-30, m.fz+30), until: m.now.Add(4500 * time.Millisecond)})
			}
		}
		m.aims = slices.DeleteFunc(m.aims, func(l *lying) bool {
			if !l.fixed && math.Hypot(l.x-m.x, l.z-m.z) < targetOut {
				if m.got[l.kind]++; l.kind == kindPrecise {
					m.mark = lying{x: l.x, z: l.z, until: m.now.Add(preciseLong)}
				}
				return true
			}
			return !l.fixed && !m.now.Before(l.until)
		})
		if m.now.Before(m.mark.until) {
			if m.markOn += q; math.Hypot(m.mark.x-m.x, m.mark.z-m.z) < preciseWide {
				m.markBy += q
			}
		}
		up := m.rings[:0]
		for _, l := range m.rings {
			if l.fixed || m.now.Before(l.until) {
				up = append(up, l)
			} else if math.Hypot(l.x-m.x, l.z-m.z) < []float64{starRing, nutRing}[l.kind-kindStar] {
				m.got[l.kind]++
			}
		}
		m.rings = up
		keep := m.list[:0]
		for _, l := range m.list {
			if !l.fixed && math.Hypot(l.x-m.x, l.z-m.z) < 3 {
				m.got[l.kind]++
			} else if l.fixed || m.now.Before(l.until) {
				keep = append(keep, l)
			}
		}
		m.list = keep
	}
}

// find — вместо нейросети: немного ошибается местом и иногда не замечает.
func (m *meadow) find(p snap) ([]token, error) {
	defer m.lock()()
	var out []token
	l := lens{image.Pt(1920, 1351), m.pitch}
	for _, q := range m.list {
		if m.hide != nil && m.hide(m, q) || m.rnd.Float64() < .15 {
			continue
		}
		r, a := spinBy(q.x-m.x, q.z-m.z, -m.yaw)
		x, y := l.screen(r, a, tokHigh)
		x, y = x+m.rnd.NormFloat64()*5, y+m.rnd.NormFloat64()*5
		if !image.Pt(int(x), int(y)).In(p.at) || covered(l.size, x, y) || a < -28 {
			continue
		}
		sure := .8
		if m.dull > 0 && m.rnd.Float64() < m.dull {
			sure = .3
		}
		out = append(out, token{q.kind, sure, image.Rect(int(x)-30, int(y)-30, int(x)+30, int(y)+30), nil})
	}
	for _, q := range m.rings {
		if !q.fixed && q.until.Sub(m.now) > tokenKinds[q.kind].life || m.rnd.Float64() < .2 {
			continue
		}
		r, a := spinBy(q.x-m.x, q.z-m.z, -m.yaw)
		if x, y := l.screen(r, a, 0); !image.Pt(int(x), int(y)).In(p.at) || covered(l.size, x, y) || a < -28 {
			continue
		}
		c := &ring{r + m.rnd.NormFloat64()*.5, a + m.rnd.NormFloat64()*.5, starRing, q.kind, .8}
		out = append(out, token{q.kind, .8, c.box(l), c})
	}
	for _, q := range m.aims {
		r, a := spinBy(q.x-m.x, q.z-m.z, -m.yaw)
		if x, y := l.screen(r, a, 0); m.rnd.Float64() < .3 || !image.Pt(int(x), int(y)).In(p.at) || covered(l.size, x, y) || a < -28 {
			continue
		}
		c := &ring{r + m.rnd.NormFloat64()*.3, a + m.rnd.NormFloat64()*.3, targetOut, q.kind, .6}
		out = append(out, token{q.kind, .6, c.box(l), c})
	}
	return out, nil
}

func (m *meadow) farm(t *testing.T, d time.Duration, set func(*Config)) *Engine {
	t.Helper()
	e := newEngine(m, Store{t.TempDir()})
	m.eng = e
	m.farmOn(t, e, "Clover", d, set)
	return e
}

func (m *meadow) farmOn(t *testing.T, e *Engine, field string, d time.Duration, set func(*Config)) {
	t.Helper()
	e.finder, e.finderNow, e.stop = m.find, true, make(chan struct{})
	e.finderTook, e.finderRest = m.took, m.rest
	e.speed, e.haste = 28, 0
	c := e.Config()
	c.Size, c.UseTool = 2, false
	if set != nil {
		set(&c)
	}
	end := m.Now().Add(d)
	if err := e.gather(c, field, func() (bool, error) { e.knocked(deadLong); return m.Now().After(end), nil }); m.deaf && errors.Is(err, errAskew) {
		return
	} else if err != nil {
		t.Fatal(err)
	}
	if y := math.Remainder(m.yaw, 2*math.Pi); math.Abs(y) > .01 {
		t.Errorf("камера осталась повёрнутой на %.0f°", y*180/math.Pi)
	}
	if again := 80 - 200*m.mouse; math.Abs(m.pitch-camPitch) > .5 && math.Abs(m.pitch-again) > .5 { // again — после обычной установки камеры
		t.Errorf("камера осталась наклонённой: %.1f", m.pitch)
	}
	for k, on := range m.down {
		if on {
			t.Errorf("осталась зажатой %s", k)
		}
	}
}

func (m *meadow) total() (got, born int) {
	for k := range tokenKinds {
		got, born = got+m.got[k], born+m.born[k]
	}
	return
}

func TestGather(t *testing.T) {
	t.Parallel()
	var with, without, link, links int
	for seed := range int64(2) {
		m := newMeadow(seed)
		e := m.farm(t, 2*time.Minute, nil)
		a, born := m.total()
		with, link, links = with+a, link+m.got[0], links+m.born[0]
		if m.far > 34 {
			t.Errorf("ушёл от середины поля на %.0f студов", m.far)
		}
		said := 0
		for _, n := range e.State().Tokens {
			said += n
		}
		if said < a*7/10 || said > a*13/10 {
			t.Errorf("сказал, что собрал %d, а на самом деле %d", said, a)
		}
		p := newMeadow(seed)
		p.farm(t, 2*time.Minute, func(c *Config) {
			c.TokenCam = false
			for _, k := range tokenKinds {
				c.TokenLevel[k.ID] = tokNever
			}
		})
		b, _ := p.total()
		without += b
		t.Logf("собрал %d из %d (сам насчитал %d), просто рисунком %d, поворотов %d, Token Link %d из %d", a, born, said, b, m.turns, m.got[0], m.born[0])
	}
	if with < without*3/2 {
		t.Errorf("со сбором %d, без него %d", with, without)
	}
	if link*10 < links*6 {
		t.Errorf("Token Link: %d из %d", link, links)
	}
}

// Макрос думает, что бежит быстрее или медленнее, чем на самом деле: по токенам он должен это заметить.
func TestGatherDrift(t *testing.T) {
	t.Parallel()
	for _, skew := range []float64{.8, 1.2} {
		m := newMeadow(5)
		m.mouse = .1 + skew*.05
		m.skew = skew
		m.farm(t, 3*time.Minute, nil)
		got, born := m.total()
		t.Logf("скорость ×%.1f: собрал %d из %d, дальше всего %.0f", skew, got, born, m.far)
		if m.far > 42 || got*3 < born {
			t.Errorf("скорость ×%.1f: собрал %d из %d, дальше всего %.0f", skew, got, born, m.far)
		}
	}
}

// Важнее тот, что выбрал человек.
func TestGatherOrder(t *testing.T) {
	t.Parallel()
	part := func(place int) (float64, int) {
		got, born, all := 0, 0, 0
		for seed := range int64(3) {
			m := newMeadow(10 + seed)
			m.every = 120 * time.Millisecond
			m.farm(t, 90*time.Second, func(c *Config) {
				c.Pattern = "snake"
				c.TokenOrder = slices.DeleteFunc(c.TokenOrder, func(id string) bool { return id == "buzzbomb" })
				c.TokenOrder = slices.Insert(c.TokenOrder, place, "buzzbomb")
			})
			got, born = got+m.got[8], born+m.born[8]
			sum, _ := m.total()
			all += sum
		}
		return float64(got) / float64(born), all
	}
	n := len(tokenKinds) - 1
	a, all := part(n)
	b, with := part(0)
	t.Logf("Buzz Bomb: внизу списка %.0f%%, наверху %.0f%%; всего токенов %d и %d", a*100, b*100, all, with)
	if b < a+.15 {
		t.Error("порядок не помогает")
	}
	if with*10 < all*8 {
		t.Error("из-за главного токена забыл про остальные")
	}
}

// Главный токен далеко, другие ближе: идёт к главному, а берёт только то, что по дороге.
func TestTokenAim(t *testing.T) {
	c := defaults()
	c.fix()
	h := &gatherer{cfg: c, ranks: c.tokenRanks(), left: 40, top: 40}
	m := newMeadow(1)
	h.e = newEngine(m, Store{t.TempDir()})
	h.e.speed = 28
	put := func(id string, x, y float64) *prey {
		p := &prey{x: x, y: y, n: 3, votes: make([]float64, len(tokenKinds)), since: m.Now(), seen: m.Now()}
		p.votes[slices.IndexFunc(tokenKinds, func(k tokenKind) bool { return k.ID == id })] = 1
		h.list = append(h.list, p)
		return p
	}
	link := put("tokenlink", 30, 0)
	aside, along, honey := put("focus", -12, 0), put("bluebomb", 12, 3), put("honey", 20, 2)
	h.choose()
	if h.aim != link || h.goal != along {
		t.Errorf("должен идти к Token Link и по дороге взять Blue Bomb, а идёт %v", *h.goal)
	}
	h.list = []*prey{link, aside, honey}
	if h.choose(); h.goal != link {
		t.Error("свернул к тому, что в стороне")
	}
	h.ranks[aside.kind()] = -1
	if h.choose(); h.aim != aside {
		t.Error("не послушался нового порядка")
	}
}

// Старые настройки становятся списком, а новые виды находят в нём своё место.
func TestTokenList(t *testing.T) {
	c := defaults()
	c.TokenLevel = map[string]int{"balloon": 3, "coconut": 0, "нет такого": 2}
	c.fix()
	if got := strings.Join(c.TokenOrder[:8], " "); got != "tokenlink inspire precise starshower bullseye target balloon babylove" || len(c.TokenOrder) != len(tokenKinds) {
		t.Errorf("%d: %s", len(c.TokenOrder), got)
	}
	if len(c.TokenLevel) != 1 || c.tokenLevel("coconut") != tokNever || c.tokenLevel("balloon") != tokTake {
		t.Error(c.TokenLevel)
	}
	r := c.tokenRanks()
	if r[kindNut] < r[slices.IndexFunc(tokenKinds, func(k tokenKind) bool { return k.ID == "honey" })] {
		t.Error("ненужный стоит выше нужного")
	}
	was := slices.Clone(c.TokenOrder)
	if c.fix(); !slices.Equal(was, c.TokenOrder) {
		t.Error("порядок поменялся сам")
	}
	c.TokenOrder = slices.DeleteFunc(append([]string{"honey", "honey"}, c.TokenOrder...), func(id string) bool { return id == "focus" })
	c.fix()
	if i := slices.Index(c.TokenOrder, "focus"); c.TokenOrder[0] != "honey" || c.TokenOrder[i-1] != "melody" || len(c.TokenOrder) != len(tokenKinds) {
		t.Error(c.TokenOrder)
	}
	d := c.clone()
	if d.TokenOrder[0] = "x"; c.TokenOrder[0] != "honey" {
		t.Error("копия меняет настройки")
	}
}

// Встаёт в зелёные круги и дожидается звезды, но и токены при этом собирает.
func TestGatherRings(t *testing.T) {
	t.Parallel()
	count := func(on bool) (star, nut float64, tokens int) {
		var a, b, c, d int
		for seed := range int64(3) {
			m := newMeadow(40 + seed)
			m.sky = 9 * time.Second
			m.farm(t, 2*time.Minute, func(c *Config) {
				if !on {
					c.TokenLevel["starshower"], c.TokenLevel["coconut"] = tokNever, tokNever
				}
			})
			a, b, c, d = a+m.got[kindStar], b+m.born[kindStar], c+m.got[kindNut], d+m.born[kindNut]
			got, _ := m.total()
			tokens += got - m.got[kindStar] - m.got[kindNut]
		}
		return float64(a) / float64(b), float64(c) / float64(d), tokens
	}
	s0, n0, t0 := count(false)
	s1, n1, t1 := count(true)
	t.Logf("без кругов: звёзд %.0f%%, кокосов %.0f%%, токенов %d; с кругами: %.0f%%, %.0f%%, %d", s0*100, n0*100, t0, s1*100, n1*100, t1)
	if s1 < .25 || s1 < s0*3 || n1 < n0*1.3 || t1*10 < t0*7 {
		t.Error("круги не ловит или из-за них забыл про токены")
	}
}

// Пробегает по мишеням Precise Bee, потом держится у метки, а токены при этом собирает почти как раньше.
func TestGatherTargets(t *testing.T) {
	t.Parallel()
	count := func(on bool, pattern string) (purple, orange, by float64, tokens int) {
		var a, b, c, d int
		var x, y time.Duration
		for seed := range int64(2) {
			m := newMeadow(70 + seed)
			m.hunt = 9 * time.Second
			m.farm(t, 2*time.Minute, func(c *Config) {
				c.Pattern = pattern
				if !on {
					c.TokenLevel["precise"], c.TokenLevel["bullseye"] = tokNever, tokNever
				}
			})
			a, b, c, d = a+m.got[kindPrecise], b+m.born[kindPrecise], c+m.got[kindTarget], d+m.born[kindTarget]
			x, y = x+m.markBy, y+m.markOn
			got, _ := m.total()
			tokens += got - m.got[kindPrecise] - m.got[kindTarget]
		}
		return float64(a) / float64(b), float64(c) / float64(d), x.Seconds() / max(1, y.Seconds()), tokens
	}
	for _, pattern := range []string{"snake", "smart"} {
		p0, o0, b0, t0 := count(false, pattern)
		p1, o1, b1, t1 := count(true, pattern)
		t.Logf("%s. Не бегает: фиолетовых %.0f%%, оранжевых %.0f%%, у метки %.0f%%, токенов %d; бегает: %.0f%%, %.0f%%, %.0f%%, %d", pattern, p0*100, o0*100, b0*100, t0, p1*100, o1*100, b1*100, t1)
		if p1 < .55 || o1 < .75 || b1 < b0+.15 || t1*10 < t0*7 {
			t.Error("мишени не собирает или из-за них забыл про токены")
		}
	}
}

// Мишень, которая не гаснет, это что-то другое: пробежал пару раз и бросил.
func TestGatherTargetStuck(t *testing.T) {
	t.Parallel()
	m := newMeadow(8)
	m.aims = []*lying{{kind: kindPrecise, x: m.fx + 8, z: m.fz + 8, fixed: true}, {kind: kindTarget, x: m.fx - 9, z: m.fz + 2, fixed: true}}
	m.farm(t, 2*time.Minute, nil)
	got, born := m.total()
	t.Logf("собрал %d из %d", got, born)
	if got*4 < born {
		t.Error("застрял на мишени")
	}
}

// Зелёное, которое не гаснет, это не круг: постоял и ушёл.
func TestGatherRingStuck(t *testing.T) {
	t.Parallel()
	m := newMeadow(7)
	m.rings = []*lying{{kind: kindStar, x: m.fx + 8, z: m.fz + 8, fixed: true}, {kind: kindNut, x: m.fx - 9, z: m.fz + 2, fixed: true}}
	m.farm(t, 2*time.Minute, nil)
	got, born := m.total()
	t.Logf("собрал %d из %d", got, born)
	if got*3 < born {
		t.Error("застрял в круге")
	}
}

// То, что лежит вечно и не собирается, макрос бросает, а не стоит на нём.
func TestGatherStuck(t *testing.T) {
	t.Parallel()
	m := newMeadow(3)
	for i := range 4 {
		m.list = append(m.list, &lying{kind: 12 * (i % 2), x: m.fx + float64(i*6-9), z: m.fz + 6, fixed: true})
	}
	m.farm(t, 2*time.Minute, nil)
	got, born := m.total()
	t.Logf("собрал %d из %d", got, born)
	if got*3 < born {
		t.Error("застрял у того, что не собирается")
	}
}

// Закрытое с одной стороны видно с другой.
func TestGatherAround(t *testing.T) {
	t.Parallel()
	count := func(cam bool) int {
		sum := 0
		for seed := range int64(2) {
			m := newMeadow(20 + seed)
			m.hide = func(m *meadow, l *lying) bool { return math.Abs(math.Remainder(m.yaw, 2*math.Pi)) < .1 && l.x > m.fx }
			m.farm(t, 2*time.Minute, func(c *Config) { c.TokenCam = cam })
			got, _ := m.total()
			sum += got
		}
		return sum
	}
	a, b := count(false), count(true)
	t.Logf("камера на месте: %d, поворачивается: %d", a, b)
	if b <= a {
		t.Error("повороты камеры не помогают")
	}
}

func TestTurnKeys(t *testing.T) {
	t.Parallel()
	m := newMeadow(1)
	m.deaf = true
	e := m.farm(t, time.Minute, nil)
	if n := m.turns; n == 0 || n > 8 {
		t.Errorf("камера не слушается, а макрос нажал %d раз", n)
	}
	was := m.turns
	m.farmOn(t, e, "Clover", time.Minute, nil) // во второй раз уже знает и не пробует
	if m.turns != was || (e.yaw)%8 == 0 {
		t.Errorf("камера не слушается, а макрос снова нажал %d раз", m.turns-was)
	}
	m = newMeadow(1) // клавиши работают, а по полю не видно: идти домой с такой камерой нельзя
	m.stuckAt = true
	e = newEngine(m, Store{t.TempDir()})
	m.eng, e.finder, e.finderNow, e.stop, e.speed = e, m.find, true, make(chan struct{}), 28
	c := e.Config()
	c.Size, c.UseTool = 2, false
	end := m.Now().Add(time.Minute)
	if err := e.gather(c, "Clover", func() (bool, error) { return m.Now().After(end), nil }); !errors.Is(err, errAskew) && math.Abs(math.Remainder(m.yaw, 2*math.Pi)) > .01 {
		t.Errorf("камера повёрнута на %.0f°, а макрос пошёл домой: %v", m.yaw*180/math.Pi, err)
	}
	m = newMeadow(1)
	m.flipped = true
	e = m.farm(t, time.Minute, nil)
	if e.yaw != 0 {
		t.Errorf("клавиши наоборот: по счёту камера осталась на %d", e.yaw)
	}
	if got, born := m.total(); !e.flipTurn || got*3 < born {
		t.Errorf("клавиши наоборот: заметил %v, собрал %d из %d", e.flipTurn, got, born)
	}
}

// TestSlowCamera: картинка запаздывает на полсекунды, поле и нажатия спорят, но домой макрос идёт с ровной камерой и без ресета.
func TestSlowCamera(t *testing.T) {
	t.Parallel()
	for seed := range 6 {
		m := newMeadow(int64(seed))
		m.behind = time.Duration(300+100*seed) * time.Millisecond
		e := newEngine(m, Store{t.TempDir()})
		m.eng, e.finder, e.finderNow, e.stop, e.speed = e, m.find, true, make(chan struct{}), 28
		c := e.Config()
		c.Size, c.UseTool = 2, false
		end := m.Now().Add(time.Minute)
		err := e.gather(c, "Clover", func() (bool, error) { return m.Now().After(end), nil })
		if off := math.Abs(math.Remainder(m.yaw, 2*math.Pi)); err != nil || off > .01 {
			t.Errorf("запаздывает на %v: камера на %.0f°, %v\n%s", m.behind, off*180/math.Pi, err, strings.Join(e.State().Log, "\n"))
		}
	}
}

func TestLens(t *testing.T) {
	t.Parallel()
	for _, p := range []float64{camPitch, camPitch - 10, 75} {
		l := lens{image.Pt(1920, 1351), p}
		for _, q := range [][2]float64{{0, 0}, {10, 5}, {-20, 25}, {7, -12}} {
			x, y := l.screen(q[0], q[1], tokHigh)
			a, b, ok := l.ground(x, y, tokHigh)
			if !ok || math.Hypot(a-q[0], b-q[1]) > .01 {
				t.Errorf("наклон %v, %v: вернулось %.2f %.2f", p, q, a, b)
			}
		}
	}
}

func shotOf(t *testing.T, name string) *image.RGBA {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(m.Bounds())
	draw.Draw(img, img.Rect, m, m.Bounds().Min, draw.Src)
	return img
}

// Настоящий снимок поля, повёрнутый по расчёту камеры; кнопки остаются на месте, поверх новые шары.
func TestTurnedReal(t *testing.T) {
	t.Parallel()
	img := shotOf(t, "testdata/tokens.jpg")
	l := lens{img.Rect.Size(), camPitch}
	before := &turf{l, img}
	rnd := rand.New(rand.NewSource(1))
	see := func(turn int, pitch float64) *turf {
		out, to := image.NewRGBA(img.Rect), lens{l.size, pitch}
		for y := range l.size.Y {
			for x := range l.size.X {
				px, py := float64(x), float64(y)
				if !covered(l.size, px, py) {
					u, v, ok := to.ground(px, py, 0)
					if !ok {
						continue
					}
					u, v = spin(u, v, turn)
					px, py = l.screen(u+.4, v-.3, 0)
				}
				out.SetRGBA(x, y, img.RGBAAt(int(px), int(py)))
			}
		}
		for range 25 {
			at := image.Pt(rnd.Intn(l.size.X), rnd.Intn(l.size.Y))
			r := 20 + rnd.Intn(70)
			c := img.RGBAAt(rnd.Intn(l.size.X), rnd.Intn(l.size.Y))
			draw.Draw(out, image.Rect(at.X-r, at.Y-r, at.X+r, at.Y+r), image.NewUniform(c), image.Point{}, draw.Src)
		}
		return &turf{to, out}
	}
	for turn := -1; turn <= 1; turn++ {
		if n, sure := turned(before, see(turn, camPitch)); n != turn || !sure {
			t.Errorf("поворот на %d: увидел %d, уверен %v", turn, n, sure)
		}
	}
	for _, pitch := range []float64{50, 46.5, 40} {
		if p := tilted(before, see(0, pitch)); math.Abs(p-pitch) > 1.1 {
			t.Errorf("наклон %.1f, а увидел %.1f", pitch, p)
		}
	}
}

// Что нейросеть видит на настоящем снимке с поля Pine Tree. Места записаны глазами.
func TestTokensReal(t *testing.T) {
	needNet(t)
	t.Parallel()
	img := shotOf(t, "testdata/tokens.jpg")
	var eye tokenEye
	list, err := eye.find(snap{img: img, eye: lens{img.Rect.Size(), camPitch}})
	if err != nil {
		t.Fatal(err)
	}
	list, _ = strong(list)
	t.Logf("за %v: %d", eye.took, len(list))
	left := map[int]bool{}
	for i, q := range list {
		left[i] = true
		t.Logf("%s %.2f %v", tokenKinds[q.kind].Name, q.sure, q.at)
	}
	found := 0
	real := []struct {
		id   string
		x, y int
	}{{"bluebomb", 528, 376}, {"bluebomb", 645, 375}, {"bluebomb", 663, 487}, {"haste", 450, 406}, {"honey", 575, 440}, {"melody", 900, 939}, {"melody", 922, 557},
		{"honeymark", 1096, 508}, {"honeymark", 1210, 520}, {"honeymark", 971, 647}, {"pollenmark", 1234, 664}, {"pollenmark", 1236, 1000}, {"honey", 1100, 702}, {"honey", 1115, 813}, {"blueboost", 522, 618}, {"blueboost", 640, 552}}
	for _, r := range real {
		for i, q := range list {
			if left[i] && tokenKinds[q.kind].ID == r.id && image.Pt(r.x, r.y).In(q.at) {
				found++
				delete(left, i)
				break
			}
		}
	}
	t.Logf("нашёл %d из %d, лишних %d", found, len(real), len(left))
	if found < 11 || len(left) > 5 {
		t.Error("нейросеть видит хуже, чем должна")
	}
}

// Зелёные круги на настоящих снимках из записи: звёзды и кокос. Места записаны глазами.
func TestRingsReal(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		kind int
		at   [][2]float64
	}{{"stars", kindStar, [][2]float64{{-1.5, 24}, {-34, 20}, {-9, 36}}}, {"coconuts", kindNut, [][2]float64{{-23, -5}}}, {"tokens", kindStar, [][2]float64{{29, 17}}}, {"mantis", kindStar, nil}} {
		img := shotOf(t, "testdata/"+c.name+".jpg")
		list := rings(img, lens{img.Rect.Size(), camPitch})
		seen := 0
		for _, q := range list {
			t.Logf("%s: %s в %.0f, %.0f, %.2f", c.name, shortToken(q.kind), q.ring.right, q.ring.ahead, q.sure)
			for _, a := range c.at {
				if q.kind == c.kind && math.Hypot(q.ring.right-a[0], q.ring.ahead-a[1]) < 2.5 {
					seen++
				}
			}
		}
		if seen < (len(c.at)+1)/2 || len(list) > len(c.at)+1 || c.at == nil && len(list) > 0 {
			t.Errorf("%s: нашёл %d из %d, всего %d", c.name, seen, len(c.at), len(list))
		}
	}
}

// Мишени Precise Bee на настоящем снимке: две фиолетовые, они заходят друг на друга, и четыре оранжевые.
// На снимках без них ничего похожего нет.
func TestTargetsReal(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]map[int][][2]float64{
		"targets":  {kindPrecise: {{45, 25}, {51, 26}}, kindTarget: {{48, 8}, {23, 3}, {30, 0}, {5, 2}}},
		"stars":    {},
		"coconuts": {},
		"tokens":   {},
		"mantis":   {},
	} {
		img := shotOf(t, "testdata/"+name+".jpg")
		pitch := camPitch
		if name == "targets" { // у этого игрока другая чувствительность мыши
			pitch = 66
		}
		list, all, seen := targets(img, lens{img.Rect.Size(), pitch}), 0, 0
		for _, at := range want {
			all += len(at)
		}
		for _, q := range list {
			t.Logf("%s: %s в %.0f, %.0f, %.2f", name, shortToken(q.kind), q.ring.right, q.ring.ahead, q.sure)
			seen += btoi(slices.ContainsFunc(want[q.kind], func(a [2]float64) bool { return math.Hypot(q.ring.right-a[0], q.ring.ahead-a[1]) < 1.5 }))
		}
		if seen < all-1 || len(list) > all { // одну, под пчёлами, видно еле-еле
			t.Errorf("%s: нашёл %d из %d, всего %d", name, seen, all, len(list))
		}
	}
}

// Весь круг: дорога, поле с токенами и поворотами камеры, дорога домой пешком, улей. Камера на поле уже повёрнута записью.
func TestCycleTokens(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	s.walls = true
	e, err := recorded(t, s, turnedWalk)
	if err != nil {
		t.Fatal(err)
	}
	backs(t, s, e, func() error { return e.RecordBack("Сосны") }, home3)
	rnd := rand.New(rand.NewSource(4))
	type spot struct{ x, z float64 }
	var lie []spot
	got, looks, angles := 0, 0, map[int]bool{}
	e.finderNow, e.finderTook, e.finderRest = true, 60*time.Millisecond, 40*time.Millisecond
	e.finder = func(p snap) (out []token, err error) {
		defer s.lock()()
		looks++
		angles[int(math.Round(s.yaw/(math.Pi/4)))] = true
		for len(lie) < 2 { // пореже, чтобы был повод повернуть камеру
			lie = append(lie, spot{s.fx + rnd.Float64()*30 - 15, s.fz + rnd.Float64()*30 - 15})
		}
		keep := lie[:0]
		l := lens{p.eye.size, camPitch}
		for _, q := range lie {
			if math.Hypot(q.x-s.x, q.z-s.z) < 3.5 {
				got++
				continue
			}
			keep = append(keep, q)
			r, a := spinBy(q.x-s.x, q.z-s.z, -s.yaw)
			if x, y := l.screen(r, a, tokHigh); !covered(l.size, x, y) && image.Pt(int(x), int(y)).In(p.at) {
				out = append(out, token{0, .9, image.Rect(int(x)-15, int(y)-15, int(x)+15, int(y)+15), nil})
			}
		}
		lie = keep
		return out, nil
	}
	s.haste, s.from, s.bag, s.onField, s.resets = func(d time.Duration) int { return []int{0, 3, 10, 1, 7}[int(d.Seconds()/3.7)%5] }, s.now, 0, 0, 0
	st := run(t, s, e, func(x State) bool { return x.Cycles >= 4 })
	if st.Error != "" || st.Cycles < 4 || s.resets != 1 {
		t.Errorf("кругов %d, ресетов %d, %s %v", st.Cycles, s.resets, st.Error, st.Log)
	}
	t.Logf("на поле %v, собрал %d, взглядов %d, разных углов %d, насчитал %v", s.onField, got, looks, len(angles), st.Tokens)
	if got < 40 || len(angles) < 3 {
		t.Errorf("собрал %d, углов %d", got, len(angles))
	}
}

// Окошко «Токены» рисуется при любом размере. OUT=куда положить картинки, SHOT=другой снимок.
func TestTokensWindow(t *testing.T) {
	needNet(t)
	t.Parallel()
	name, out := "testdata/tokens.jpg", os.Getenv("OUT")
	if v := os.Getenv("SHOT"); v != "" {
		name = v
	}
	img := shotOf(t, name)
	eye := tokenEye{hold: true}
	if _, err := eye.find(snap{img: img, eye: lens{img.Rect.Size(), camPitch}}); err != nil {
		t.Fatal(err)
	}
	shot, list, _ := eye.peek()
	p := newPainter(1)
	for i, w := range []float64{tviewMin, 420, 800} {
		v := tokenView{size: shot.Rect.Size(), shot: shot, list: list, level: func(k int) int { return tokenKinds[k].Level }, ranks: defaults().tokenRanks()}
		pic := p.paintTokens(v, w, "more")
		ww, h := tviewSize(v, w)
		for id, b := range tviewSpots(ww, h) {
			if tviewHit(ww, h, b.x+3, b.y+3) != id {
				t.Errorf("ширина %.0f: в кнопку %s не попасть", w, id)
			}
		}
		if out != "" {
			f, _ := os.Create(filepath.Join(out, itoa(i)+".png"))
			png.Encode(f, pic)
			f.Close()
		}
	}
	p.paintTokens(tokenView{note: "игра не открыта"}, 420, "")
}

// Нейросеть часто сомневается, но токен, который макрос уже видел хорошо, из-за этого не теряется.
func TestTokensDull(t *testing.T) {
	t.Parallel()
	sum := map[bool]int{}
	all := 0
	for seed := range int64(3) {
		for _, deaf := range []bool{false, true} {
			m := newMeadow(seed)
			m.dull, m.every = .8, 500*time.Millisecond
			e := newEngine(m, Store{t.TempDir()})
			m.eng = e
			e.finder, e.finderNow, e.stop = m.find, true, make(chan struct{})
			if deaf { // как было: слабых находок будто нет
				e.finder = func(p snap) ([]token, error) {
					list, err := m.find(p)
					list, _ = strong(list)
					return list, err
				}
			}
			e.finderTook, e.finderRest, e.speed = m.took, m.rest, 28
			c := e.Config()
			c.Size, c.UseTool = 3, false
			end := m.Now().Add(time.Minute)
			if err := e.gather(c, "Clover", func() (bool, error) { return m.Now().After(end), nil }); err != nil {
				t.Fatal(err)
			}
			got, born := m.total()
			sum[deaf] += got
			if !deaf {
				all += born
			}
		}
	}
	t.Logf("со слабыми находками %d из %d, без них %d", sum[false], all, sum[true])
	if sum[false] < sum[true] {
		t.Errorf("слабые находки мешают: %d против %d", sum[false], sum[true])
	}
}

// Подарок «Honeyday Blessing» под таймером праздника сеть принимала за мёд. Место снято с игры в окне 1920x1351.
func TestEventSignCovered(t *testing.T) {
	size := image.Pt(1920, 1351)
	if !covered(size, 1813, 718) {
		t.Error("подарок события не закрыт")
	}
	if covered(size, 1813, 860) || covered(size, 1600, 718) {
		t.Error("закрыто лишнее: там бывают токены")
	}
}
