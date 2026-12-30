package main

import (
	"bufio"
	"compress/gzip"
	"encoding/gob"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Память дороги. Пока человек записывает дорогу или макрос удачно по ней проходит, земля под ногами запоминается
// отпечатками через каждые несколько студов. В следующий раз макрос на ходу находит похожий отпечаток и видит, на сколько он
// отстал, убежал вперёд или сошёл вбок, поэтому ошибка больше не копится. По этой же памяти он узнаёт место, когда потерялся.

const (
	markEvery   = 5.0  // через сколько студов отпечатки
	markFar     = 9.0  // дальше отпечаток с дорогой не сверять
	markReach   = 10   // на сколько студов искать сдвиг
	markAgree   = 1.4  // на стольких студах два взгляда подряд ещё говорят одно и то же
	markSmall   = .8   // такую ошибку поправлять незачем
	markSide    = 2.6  // а вбок поправлять с такой: на следующем повороте она исправится и сама
	markBig     = 4.0  // такой ошибке верить, только если её видно трижды
	markMost    = 12.0 // больше за раз не поправлять
	markWeak    = 7    // столько взглядов подряд ничего не узнал, значит, он не на дороге
	markPlace   = .62  // чтобы узнать место с нуля, сходство нужно больше
	markUnique  = .07  // и заметно лучше, чем у любого другого места
	markOther   = 12.0 // другое место — то, что дальше стольких студов
	markTimes   = 10.0 // столько поправок за дорогу и ещё по одной на отпечаток, больше значит, что что-то не так
	markEnd     = 1.3  // а в конце дороги место должно быть точнее
	markWide    = 18   // и сдвиг там ищется шире
	feetReach   = 5    // на столько студов за один взгляд расходится то, что думает макрос, и то, что было
	strangeMany = 8    // столько взглядов подряд землю видно, а он её не узнаёт: это больше секунды
	markAround  = 14.0 // на сколько отходить, когда осматривается
	hopsBack    = 1    // сколько раз за дорогу можно вернуться назад, чтобы не ходить туда-сюда
	hopsAll     = 4    // и сколько раз вообще перейти на другое её место
	ringsAll    = 3    // сколько раз за дорогу осматриваться, и каждый раз только дальше по дороге, чем в прошлый
)

// firstField: поправляться на ходу макрос пока пробует только на круге этого поля.
const firstField = "Pine Tree"

// fixing: поправляться ли на дороге r на ходу. Дороги между ульем и пушкой общие, поэтому там важно, на какое поле он идёт.
func (e *Engine) fixing(r *Route) bool {
	return e.Config().SavePoints && (e.fixAll || r.Name == firstField || r.Hive > 0 && e.State().Field == firstField)
}

// mark — отпечаток на дороге.
type mark struct {
	ms   float64
	yaw  int // как камера повёрнута относительно начала дороги
	p    *plate
	bad  int  // сколько удачных проходов подряд земля здесь выглядела иначе
	good int  // а сколько раз узналась
	end  bool // это самый конец дороги
}

type trace struct{ marks []mark }

// --- на диске ---

type markFile struct {
	Ms   float64
	Yaw  int
	Bad  int
	Good int
	End  bool
	C    []byte // три цвета подряд
	Ok   []byte // по биту на точку
	Vote []byte // сколько раз точка подтвердилась
}

func (m mark) pack() markFile {
	f := markFile{m.ms, m.yaw, m.bad, m.good, m.end, make([]byte, 0, 3*m.p.many), make([]byte, (plateN*plateN+7)/8), make([]byte, 0, m.p.many)}
	for i, ok := range m.p.ok {
		if ok {
			f.Vote = append(f.Vote, m.p.vote[i])
			f.Ok[i/8] |= 1 << (i % 8)
			for k := range 3 {
				f.C = append(f.C, m.p.c[k][i])
			}
		}
	}
	return f
}

func (f markFile) open() (mark, bool) {
	p, n := new(plate), 0
	if len(f.Ok) != (plateN*plateN+7)/8 {
		return mark{}, false
	}
	for i := range p.ok {
		if f.Ok[i/8]>>(i%8)&1 == 0 {
			continue
		}
		if n+3 > len(f.C) {
			return mark{}, false
		}
		p.ok[i] = true
		if p.many < len(f.Vote) {
			p.vote[i] = f.Vote[p.many]
		}
		for k := range 3 {
			p.c[k][i] = f.C[n+k]
		}
		n, p.many = n+3, p.many+1
	}
	return mark{f.Ms, f.Yaw, p, f.Bad, f.Good, f.End}, true
}

func (s Store) tracePath(id string) string { return filepath.Join(s.dir, "память", id+".bin") }

func (s Store) loadTrace(id string) *trace {
	f, err := os.Open(s.tracePath(id))
	if err != nil {
		return nil
	}
	defer f.Close()
	z, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return nil
	}
	var list []markFile
	if gob.NewDecoder(z).Decode(&list) != nil {
		return nil
	}
	t := &trace{}
	for _, q := range list {
		if m, ok := q.open(); ok {
			t.marks = append(t.marks, m)
		}
	}
	return t
}

func (s Store) saveTrace(id string, t *trace) error {
	path := s.tracePath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	list := make([]markFile, len(t.marks))
	for i, m := range t.marks {
		list[i] = m.pack()
	}
	f, err := os.Create(path + ".новый")
	if err != nil {
		return err
	}
	z, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	err = errors.Join(gob.NewEncoder(z).Encode(list), z.Close(), f.Close())
	if err != nil {
		os.Remove(path + ".новый")
		return err
	}
	return os.Rename(path+".новый", path)
}

// recall — память дороги. nil — макрос по ней ещё не ходил.
func (e *Engine) recall(id string) *trace {
	if id == "" {
		return nil
	}
	if e.traces == nil {
		e.traces = map[string]*trace{}
	}
	t, ok := e.traces[id]
	if !ok {
		t = e.store.loadTrace(id)
		e.traces[id] = t
	}
	return t
}

func (e *Engine) keepTrace(id string, t *trace) {
	if id == "" || t == nil || len(t.marks) == 0 {
		return
	}
	e.recall(id)
	e.traces[id] = t
	if err := e.store.saveTrace(id, t); err != nil {
		e.note("Не смог запомнить дорогу: " + err.Error())
	}
}

// sees отдаёт окошку «Что видит макрос», узнал ли он землю.
func (e *Engine) sees(text string) {
	e.mu.Lock()
	e.st.ground = text
	e.mu.Unlock()
}

// lost: по дороге узнавал землю, а к концу перестал, хотя раньше узнавал и её. Учиться на таком проходе нельзя.
func (t *tracker) lost() bool {
	if !t.known() || t.sure == 0 || t.missed < 3 {
		return false
	}
	return t.old.marks[len(t.old.marks)-1].good > 0
}

// absorb дополняет память тем, что макрос видел на удачном проходе. checked — какие старые отпечатки в этот раз узнались.
func (t *trace) absorb(seen []mark, checked map[int]bool, looks map[int]sighting) (out *trace, changed bool) {
	out = &trace{}
	near := func(q mark, list []mark, gap float64) int {
		return slices.IndexFunc(list, func(m mark) bool { return m.yaw == q.yaw && m.end == q.end && math.Abs(m.ms-q.ms) < gap })
	}
	for i, m := range t.marks {
		if good, looked := checked[i]; good {
			changed = changed || m.bad > 0 || m.good < 2
			m.bad, m.good = 0, min(m.good+1, 9)
			if l, ok := looks[i]; ok {
				if p := m.p.learn(l.p, l.at); p != m.p {
					m.p, changed = p, true
				}
			}
		} else if looked {
			changed = true
			if m.bad++; m.bad >= 2 { // игра здесь изменилась: берём, как выглядит теперь
				if j := near(m, seen, 250); j >= 0 {
					m = seen[j]
				}
			}
		}
		out.marks = append(out.marks, m)
	}
	for _, m := range seen {
		if near(m, t.marks, 260) < 0 {
			out.marks, changed = append(out.marks, m), true
		}
	}
	slices.SortStableFunc(out.marks, func(a, b mark) int { return int(math.Copysign(1, a.ms-b.ms)) })
	return out, changed
}

// --- на ходу ---

// slipped — на сколько персонаж не там, где думает: вправо и вперёд по камере.
type slipped struct {
	spotXY
	sx, sy bool
	pos    float64
}

// footing — где персонаж стоял на взгляде, сделанном на отметке ms. Считается от начала дороги, как в её записи.
type footing struct {
	at spotXY
	ms float64
}

// sighting — взгляд, на котором узнался старый отпечаток: персонаж стоял на at от того места, где тот снят.
type sighting struct {
	p  *plate
	at spotXY
}

// agree: отпечаток, который видел всего раз, может и ошибаться, но если hintsAll разных подряд говорят об одном и том же
// сдвиге, верить им можно. Поэтому дорогу поправляет уже второй проход, а не только третий.
func (t *tracker) agree(mark int, s slipped) bool {
	t.hints = append(t.hints, hint{mark, s})
	marks := map[int]bool{}
	for _, h := range slices.Backward(t.hints) {
		if h.sx && s.sx && math.Abs(h.x-s.x) > markAgree || h.sy && s.sy && math.Abs(h.y-s.y) > markAgree || h.sx != s.sx || h.sy != s.sy {
			return false
		}
		if marks[h.mark] = true; len(marks) == hintsAll {
			return true
		}
	}
	return false
}

type hint struct {
	mark int
	slipped
}

const hintsAll = 3

// tracker сверяет дорогу с памятью.
type tracker struct {
	e        *Engine
	road     *trailRoad
	old      *trace
	seen     []mark
	checked  map[int]bool
	looks    map[int]sighting
	errs     []slipped
	hints    []hint    // то же по отпечаткам, которые видел всего раз
	at       time.Time // время последнего разобранного снимка
	after    time.Time // снимки до этого времени уже не годятся
	weak     int
	missed   int     // сколько взглядов подряд не узнал
	open     bool    // на последнем взгляде землю видно, а не что-то поверх неё
	strange  int     // сколько из неузнанных подряд было таких
	doubts   []int   // какие отпечатки он не узнал с тех пор, как был уверен в месте
	seenSure int     // и сколько к тому времени насмотрел новых
	sure     int     // сколько взглядов узнал
	sureAt   float64 // отметка, на которой узнал последний раз
	sureFoot int     // который это был взгляд
	fixed    int
	most     float64 // самая большая поправка за дорогу
	last     *plate
	before   *plate     // взгляд перед ним
	lastPos  [2]float64 // где макрос думал, что стоит, на последнем взгляде и на том, что перед ним
	noSide   int        // на этом нажатии вбок не выходит
	fix      bool       // поправляться на ходу
	feet     []footing  // где был на самом деле: по сдвигу земли между взглядами
	went     spotXY     // e.went на последнем взгляде
	rings    int        // сколько раз осматривался
	ringMs   float64    // на какой отметке после этого себя нашёл
	ringSure int        // и сколько взглядов узнал к тому времени
	short    float64    // сколько студов не дошёл, пока игра тормозит
	shorts   int        // сколько взглядов подряд это видно
	halted   bool       // упёрся: это видно и не по земле
	jumped   bool       // отметку поправили, и от прошлого взгляда она ушла не вместе с персонажем
	r        *Route
	any      bool // начинается с любого места, запоминать нечего
	veil     haze // какой пеленой был закрыт экран на прошлом взгляде
}

func (e *Engine) tracker(r *Route, base float64, walls []Wall) *tracker {
	t := &tracker{e: e, r: r, road: newTrailRoad(r, base, walls), checked: map[int]bool{}, looks: map[int]sighting{}, noSide: -1, any: r.anywhere, fix: e.fixing(r)}
	if !r.anywhere {
		t.old = e.recall(r.ID)
	}
	return t
}

func (t *tracker) known() bool { return t.old != nil && len(t.old.marks) > 0 }

// see разбирает снимок земли, сделанный в at, когда макрос думал, что он на отметке pos.
func (t *tracker) see(g *ground, at time.Time, pos float64) {
	if g == nil || !at.After(t.at) || at.Before(t.after) {
		return
	}
	pause := at.Sub(t.at)
	t.at = at
	p := g.plate()
	if p.many < plateLeast {
		return
	}
	n, me, far := t.road.where(pos)
	yaw := t.road.pts[n-1].yaw
	t.step(p, pos, me, yaw, pause)
	t.before, t.last = t.last, p
	t.lastPos = [2]float64{pos, t.lastPos[0]}
	if k := len(t.seen); k == 0 || t.seen[k-1].yaw != yaw || math.Abs(far-t.farAt(t.seen[k-1].ms)) >= markEvery {
		t.seen = append(t.seen, mark{ms: pos, yaw: yaw, p: p})
	}
	if !t.known() {
		return
	}
	best, from, gap := -1, spotXY{}, markFar
	for i, m := range t.old.marks {
		if m.yaw != yaw || math.Abs(t.farAt(m.ms)-far) > 2*markFar { // дорога может проходить рядом с собой
			continue
		}
		_, q, _ := t.road.where(m.ms)
		if d := q.far(me); d < gap {
			best, from, gap = i, q, d
		}
	}
	if best < 0 {
		return
	}
	d := rotated(me.sub(from), -yaw)
	f := t.old.marks[best].p.seek(p, d, markReach)
	veiled := false
	if !f.ok() && t.open {
		if q, sure := t.through(t.old.marks[best].p, p, d); q.ok() {
			if t.seen[len(t.seen)-1].p == p { // сквозь пелену землю не запоминать
				t.seen = t.seen[:len(t.seen)-1]
			}
			if !sure {
				return
			}
			f, veiled = q, true
		}
	}
	if _, was := t.checked[best]; f.ok() || !was && t.open {
		if t.checked[best] = f.ok(); !f.ok() {
			t.doubts = append(t.doubts, best)
		}
	}
	if !f.ok() && t.old.marks[best].good == 0 { // эту землю он и раньше второй раз не узнал
		return
	}
	if f.ok() {
		t.e.sees(fmt.Sprintf("Узнаю на %.0f%%", f.like*100))
	} else {
		t.e.sees("Не узнаю")
	}
	if !f.ok() {
		t.missed++
		if t.open {
			t.strange++
			t.weak++
			if t.strange == strangeMany/2 && t.old.marks[best].p.halved(p, d) { // он там, где и думал, просто часть земли закрыта
				t.strange, t.weak = 0, 0
			}
		}
		if f.like < plateSure {
			t.errs = nil
		}
		return
	}
	if l, ok := t.looks[best]; !veiled && f.sx && f.sy && (!ok || f.at.far(spotXY{}) < l.at.far(spotXY{})) {
		t.looks[best] = sighting{p, f.at}
	}
	slip := slipped{f.at.sub(d), f.sx, f.sy, pos}
	if t.old.marks[best].good == 0 && !t.agree(best, slip) { // видел её всего раз: запомнить, что узнал, а верить ей ещё рано
		return
	}
	t.weak, t.missed, t.strange, t.sureAt, t.sureFoot = 0, 0, 0, pos, len(t.feet)-1
	t.doubts, t.seenSure = nil, len(t.seen)
	t.sure++
	t.errs = append(t.errs, slip)
	if len(t.errs) > 3 {
		t.errs = t.errs[1:]
	}
}

// unsee: персонаж, оказывается, стоял не там. Всё, что макрос видел с тех пор, как был уверен в месте, к дороге не относится,
// и запоминать это нельзя: иначе в следующий раз он узнал бы дорогу там, где её нет.
func (t *tracker) unsee() {
	for _, i := range t.doubts {
		if !t.checked[i] {
			delete(t.checked, i)
		}
	}
	t.doubts, t.seen = nil, t.seen[:min(t.seenSure, len(t.seen))]
}

// step считает, куда персонаж сместился с прошлого взгляда. Дорога говорит, куда он шёл, а земля — сколько прошёл на самом деле:
// вдоль стенки он съезжает, а упёршись, стоит.
func (t *tracker) step(p *plate, pos float64, me spotXY, yaw int, gap time.Duration) {
	went := rotated(t.e.went.sub(t.went), -roadTurn(t.r))
	t.went, t.open = t.e.went, false
	if len(t.feet) == 0 {
		t.feet = append(t.feet, footing{me, pos})
		return
	}
	at := t.feet[len(t.feet)-1].at
	n, was, _ := t.road.where(t.lastPos[0])
	d, reach := rotated(me.sub(was), -yaw), feetReach
	if t.jumped {
		d, reach = spotXY{}, 2*feetReach
	}
	switch {
	case went.far(spotXY{}) > .5: // обходил или шагал вбок, это уже измерено
		at = at.add(went)
	case t.road.pts[n-1].yaw != yaw:
		at = at.add(rotated(d, yaw))
	default:
		f := t.last.seek(p, d, reach)
		if far := d.far(spotXY{}); gap >= hitchLeast && far > feetReach { // мог пройти сколько угодно: берём самое похожее
			for _, part := range []float64{.7, .4, .1} {
				if g := t.last.seek(p, d.times(part), max(reach, int(far*.17)+2)); g.ok() && (g.like > f.like+.03 || g.like > f.like-.03 && g.sx && g.sy && !(f.sx && f.sy)) {
					f = g
				}
			}
		} else if far > feetReach-1 && !(f.ok() && f.sx && f.sy) { // если игра тормозит, прошёл намного меньше
			if g := t.last.seek(p, d.times(.3), reach); g.ok() {
				f = g
			}
		}
		t.open = f.rolls(d)
		if !t.halted && t.last.vague(p, d, f) {
			t.short, t.shorts = 0, 0
		} else if f.ok() {
			t.lagging(d, f, t.oneLeg(t.lastPos[0], pos), gap)
			if f.sx {
				d.x = f.at.x
			}
			if f.sy {
				d.y = f.at.y
			}
		}
		at = at.add(rotated(d, yaw))
	}
	t.jumped = false
	t.feet = append(t.feet, footing{at, pos})
}

// rolls: видно саму землю, и она едет под персонажем, который хотел пройти d. Если её закрыла крыша, сквозь которую смотрит
// камера, то сдвига не найти, или он больше, чем персонаж может пройти, или картинка стоит на месте.
func (f fit) rolls(d spotXY) bool {
	along := func(got, want float64) bool {
		if want < 0 {
			got, want = -got, -want
		}
		return got > -1 && got < want*1.3+1
	}
	want := d.far(spotXY{})
	return f.ok() && (!f.sx || along(f.at.x, d.x)) && (!f.sy || along(f.at.y, d.y)) && (want < 1 || f.at.far(spotXY{}) > want*.3)
}

// lagging: игра тормозит, и персонаж идёт в несколько раз медленнее, чем должен. Копит, сколько он так не дошёл.
// Когда он стоит совсем, это упор, и с ним разбирается eyes.
//
// А если между взглядами прошло полсекунды, запнулся весь компьютер, и персонаж часть этого времени стоял. 27 декабря в
// игре три такие запинки подряд у Rose унесли запись на 30 студов вперёд, и макрос перестал узнавать место. Тут хватает и
// одного взгляда.
func (t *tracker) lagging(want spotXY, f fit, straight bool, gap time.Duration) {
	far := want.far(spotXY{})
	along := (f.at.x*want.x + f.at.y*want.y) / max(far, .1)
	aside := math.Abs(f.at.x*want.y-f.at.y*want.x) / max(far, .1)
	if hitch := gap >= hitchLeast && gap < hitchMost; hitch && straight && far < hitchFar && !t.jumped && f.ok() && f.sx && f.sy && !f.row && aside < max(1.5, far*.15) && along > -1 && along < far*hitchPart {
		t.short, t.shorts = far-max(0, along), 2
		return
	}
	if t.jumped || !straight || !f.sx || !f.sy || far < 1.5 || math.Abs(want.x) > .5 && math.Abs(want.y) > .5 || along > far*lagMost || along < far*.08 {
		t.short, t.shorts = 0, 0
		return
	}
	t.short += far - along
	t.shorts++
}

// oneLeg: между этими отметками клавиши ходьбы не менялись.
func (t *tracker) oneLeg(a, b float64) bool {
	return !slices.ContainsFunc(t.r.Events, func(ev Event) bool {
		return isWalk(ev.Key) && float64(ev.Ms) > a && float64(ev.Ms) <= b
	})
}

// again: кусок дороги длиной ms пройдёт ещё раз, потому что персонаж его не прошёл.
func (t *tracker) again(ms float64) {
	t.errs, t.hints = nil, nil
	t.lastPos[0] -= ms
}

// owes — сколько студов вернуть: столько персонаж не дошёл, пока игра тормозила.
func (t *tracker) owes() float64 {
	if t.shorts < 2 || t.short < lagLeast {
		return 0
	}
	studs := t.short
	t.short, t.shorts = 0, 1
	return studs
}

const (
	lagMost  = .5 // медленнее этой доли своей скорости идёт, только когда тормозит игра: Haste так резко её не меняет
	lagLeast = 3  // студов

	hitchLeast = 380 * time.Millisecond // обычно между взглядами не больше 250
	hitchMost  = 3 * time.Second
	hitchPart  = .85
	hitchFar   = 30 // студов: за большее время снимки уже не сравнить
)

func (t *tracker) farAt(ms float64) float64 { _, _, far := t.road.where(ms); return far }

// drift — ошибка вдоль хода и вправо от него, если последние взгляды согласны между собой.
func (t *tracker) drift(dx, dy float64) (along, side float64, okA, okS bool) {
	n := len(t.errs)
	if n < 2 || dx == 0 && dy == 0 {
		return
	}
	// вдоль стенки сдвига не видно, поэтому каждую сторону считаем отдельно
	read := func(ux, uy float64) (float64, bool) {
		val := func(s slipped) (float64, bool) {
			return s.x*ux + s.y*uy, (math.Abs(ux) < .1 || s.sx) && (math.Abs(uy) < .1 || s.sy)
		}
		a, ok1 := val(t.errs[n-1])
		b, ok2 := val(t.errs[n-2])
		if !ok1 || !ok2 || math.Abs(a-b) > markAgree {
			return 0, false
		}
		v := (a + b) / 2
		if math.Abs(v) > markBig {
			if n < 3 {
				return 0, false
			}
			if c, ok := val(t.errs[n-3]); !ok || math.Abs(c-a) > 2*markAgree {
				return 0, false
			}
		}
		return clamp(v, -markMost, markMost), true
	}
	along, okA = read(dx, dy)
	side, okS = read(dy, -dx)
	return
}

func (t *tracker) moved(now time.Time) {
	t.errs, t.hints, t.after, t.jumped = nil, nil, now, true
}

// --- где я ---

// place — узнанное место: у какого отпечатка какой дороги персонаж стоит и на сколько от него отошёл.
type place struct {
	r    *Route
	m    mark
	at   spotXY // вправо и вперёд от отпечатка, если смотреть, как на нём
	like float64
	on   spotXY // то же место от начала дороги
}

func (p place) String() string {
	return fmt.Sprintf("%s, %.0f с, в %.0f студах, похоже на %.0f%%", p.r.title(), p.m.ms/1000, math.Hypot(p.at.x, p.at.y), p.like*100)
}

func (r *Route) title() string {
	switch {
	case r.Hive > 0 && r.Back:
		return fmt.Sprintf("дорога от пушки к улью %d", r.Hive)
	case r.Hive > 0:
		return fmt.Sprintf("дорога от улья %d к пушке", r.Hive)
	case r.Back:
		return "дорога домой с " + r.Name
	}
	return "дорога на " + r.Name
}

type memo struct {
	r     *Route
	marks []mark
	twin  bool // дорога у чужого улья: ходить по этой земле можно, а узнавать по ней место нельзя
}

// locate ищет место среди запомненных дорог. turn — как камера стоит относительно той, что после ресета.
func (e *Engine) locate(p *plate, turn int, list []memo) (best place, ok bool) {
	if p == nil {
		return
	}
	var views [8]func() *plate // камера сейчас может стоять иначе, чем на дороге
	for n := range views {
		views[n] = sync.OnceValue(func() *plate { return p.spun(n) })
	}
	var mu sync.Mutex
	var all []place
	var jobs sync.WaitGroup
	slot := make(chan struct{}, 4)
	for _, q := range list {
		if q.twin {
			continue
		}
		start := roadTurn(q.r)
		road := newTrailRoad(q.r, e.Config().Speed, e.readWalls(q.r))
		jobs.Add(1)
		slot <- struct{}{}
		go func() {
			defer func() { <-slot; jobs.Done() }()
			for _, m := range q.marks {
				f := m.p.seek(views[(start+m.yaw-turn)&7](), spotXY{}, 14)
				if f.like < plateSure-.1 || f.like >= markPlace && !f.place() {
					continue
				}
				_, at, _ := road.where(m.ms)
				mu.Lock()
				all = append(all, place{q.r, m, f.at, f.like, at.add(rotated(f.at, m.yaw))})
				mu.Unlock()
			}
		}()
	}
	jobs.Wait()
	if len(all) == 0 {
		return
	}
	// среди почти одинаково похожих лучше тот отпечаток, к которому ближе
	score := func(f place) float64 { return f.like - math.Hypot(f.at.x, f.at.y)*.006 }
	slices.SortFunc(all, func(a, b place) int { return int(math.Copysign(1, score(b)-score(a))) })
	top := all[0]
	if top.like < markPlace {
		return top, false
	}
	for _, f := range all[1:] {
		if f.r == top.r && f.on.far(top.on) > markOther && f.like > top.like-markUnique {
			return top, false
		}
	}
	return top, true
}

// roadTurn — как камера стоит в начале дороги относительно той, что после ресета.
func roadTurn(r *Route) int {
	switch {
	case r.Hive > 0 || !r.Back:
		return 0
	case r.anywhere:
		return r.Turn
	}
	return r.Turn + turns(r.Part)
}
