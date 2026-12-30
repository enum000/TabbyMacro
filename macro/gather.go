package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"
)

// Снимки, на которых макрос потом можно учить: дороги, токены и как играет сам человек. Они лежат в папке
// «для обучения» и с компьютера никуда не уходят. Чтобы папку было легко скопировать, снимки сложены в файлы .tar по
// сорок мегабайт: рядом с каждым снимком лежит его описание. В .tar можно дописывать, и он читается, даже если программу
// закрыли на полуслове. Пишет их один поток с низким приоритетом; если он ещё занят, снимок просто пропускается.

const (
	keepRoads  = "дороги"
	keepTokens = "токены"
	keepPlay   = "сам играю"

	packBytes = 40 << 20 // размер одного файла
	packFree  = 3 << 30  // если на диске меньше места, ничего не писать

	roadEvery  = time.Second     // по дороге
	fieldEvery = 5 * time.Second // на поле: где стоит
	playEvery  = 3 * time.Second // пока играет человек
	tokenEvery = 3 * time.Second
	tokenSoon  = time.Second // если нейросеть сомневается или видит редкое
	samePlace  = 3           // столько снимков одного места дороги за один запуск игры
	shotWide   = 1920        // шире снимок дороги не нужен
	tokenHigh  = 1080        // выше снимок токенов не нужен
)

var keepBytes = map[string]int64{keepRoads: 300 << 20, keepTokens: 400 << 20, keepPlay: 200 << 20}

// sampleShot — снимок в очереди на запись.
type sampleShot struct {
	kind    string
	img     *image.RGBA
	to      image.Point
	quality int
	info    map[string]any
}

type sampler struct {
	on   bool // в тестах и без окна не пишется
	dir  string
	jobs chan sampleShot
	once sync.Once

	mu      sync.Mutex
	last    map[string]time.Time
	places  map[string]int
	session string // новый запуск игры — новое имя
	inGame  bool
	asked   string // снять прямо сейчас: важное место
	askedAt time.Time
	idle    int // сколько снимков подряд человек ничего не нажимал

	packs map[string]*pack // только в потоке, который пишет
}

type pack struct {
	f    *os.File
	w    *tar.Writer
	size int64
	n    int
	of   string // запуск игры
}

// learning: собирать ли снимки. Пока человек не решил сам, их собирает только создатель.
func (e *Engine) learning() bool {
	if !e.samples.on {
		return false
	}
	switch e.Config().Learn {
	case "on":
		return true
	case "off":
		return false
	}
	return !e.shared()
}

// due: пора ли снимать kind. Если пора, время отсчитывается заново.
func (s *sampler) due(kind string, now time.Time, gap time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.last[kind]) < gap {
		return false
	}
	if s.last == nil {
		s.last = map[string]time.Time{}
	}
	s.last[kind] = now
	return true
}

// put отдаёт снимок на запись и никогда не ждёт.
func (s *sampler) put(p sampleShot) bool {
	s.once.Do(func() {
		s.jobs = make(chan sampleShot, 1)
		go func() {
			runtime.LockOSThread()
			humble()
			for p := range s.jobs {
				s.write(p)
			}
		}()
	})
	select {
	case s.jobs <- p:
		return true
	default:
		return false
	}
}

// within — во что уменьшить снимок, чтобы он был не шире wide и не выше high. Ноль — без предела.
func within(size image.Point, wide, high int) image.Point {
	k := 1.0
	if wide > 0 {
		k = min(k, float64(wide)/float64(size.X))
	}
	if high > 0 {
		k = min(k, float64(high)/float64(size.Y))
	}
	return image.Pt(int(float64(size.X)*k+.5), int(float64(size.Y)*k+.5))
}

// lessen уменьшает снимок меньше чем вдвое плавно, без ступенек: по нему потом учится нейросеть.
func lessen(img *image.RGBA, to image.Point) *image.RGBA {
	from := img.Rect.Size()
	if from.X > to.X*2 || from.Y > to.Y*2 {
		return shrink(img, img.Rect, to)
	}
	type mix struct{ a, b, w uint32 } // из каких двух точек и сколько от второй, из 256
	mixes := func(from, to int) []mix {
		out := make([]mix, to)
		for i := range out {
			v := max(0, (float64(i)+.5)*float64(from)/float64(to)-.5)
			a := int(v)
			out[i] = mix{uint32(a), uint32(min(a+1, from-1)), uint32((v - float64(a)) * 256)}
		}
		return out
	}
	cols, out := mixes(from.X, to.X), image.NewRGBA(image.Rectangle{Max: to})
	for y, r := range mixes(from.Y, to.Y) {
		up, down := img.Pix[int(r.a)*img.Stride:], img.Pix[int(r.b)*img.Stride:]
		d := out.Pix[y*out.Stride:]
		for x, c := range cols {
			a, b := c.a*4, c.b*4
			for k := uint32(0); k < 3; k++ {
				u := uint32(up[a+k])*(256-c.w) + uint32(up[b+k])*c.w
				v := uint32(down[a+k])*(256-c.w) + uint32(down[b+k])*c.w
				d[uint32(x)*4+k] = uint8((u*(256-r.w) + v*r.w) >> 16)
			}
			d[x*4+3] = 255
		}
	}
	return out
}

func (s *sampler) write(p sampleShot) error {
	img := p.img
	if p.to != img.Rect.Size() {
		img = lessen(img, p.to)
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, &jpeg.Options{Quality: p.quality}); err != nil {
		return err
	}
	k, err := s.open(p.kind)
	if err != nil {
		return err
	}
	k.n++
	p.info["file"], p.info["width"], p.info["height"] = fmt.Sprintf("%05d.jpg", k.n), p.to.X, p.to.Y
	about, err := json.Marshal(p.info)
	if err != nil {
		return err
	}
	for _, f := range []struct {
		ext string
		b   []byte
	}{{"json", about}, {"jpg", jpg.Bytes()}} {
		h := &tar.Header{Name: fmt.Sprintf("%05d.%s", k.n, f.ext), Mode: 0o644, Size: int64(len(f.b)), ModTime: time.Now()}
		if err = k.w.WriteHeader(h); err == nil {
			_, err = k.w.Write(f.b)
		}
		if err == nil {
			err = k.w.Flush()
		}
		if err != nil { // этот файл уже не дописать
			k.f.Close()
			delete(s.packs, p.kind)
			return err
		}
		k.size += int64(len(f.b)) + 1024
	}
	return nil
}

// open отвечает, куда писать kind, и убирает самые старые файлы, если они заняли слишком много.
func (s *sampler) open(kind string) (*pack, error) {
	s.mu.Lock()
	session := s.session
	s.mu.Unlock()
	if k := s.packs[kind]; k != nil {
		if k.size < packBytes && k.of == session {
			return k, nil
		}
		k.w.Close()
		k.f.Close()
		delete(s.packs, kind)
	}
	dir := filepath.Join(s.dir, kind)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if free, ok := freeBytes(dir); ok && free < packFree {
		return nil, fmt.Errorf("на диске мало места")
	}
	old, _ := filepath.Glob(filepath.Join(dir, "20??-??-?? ??-??-??*.tar"))
	slices.Sort(old)
	slices.Reverse(old)
	size := int64(packBytes)
	for _, p := range old {
		if st, err := os.Stat(p); err == nil {
			if size += st.Size(); size > keepBytes[kind] {
				os.Remove(p)
			}
		}
	}
	name := filepath.Join(dir, time.Now().Format("2006-01-02 15-04-05"))
	f, err := os.OpenFile(name+".tar", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if os.IsExist(err) {
		f, err = os.OpenFile(fmt.Sprintf("%s-%03d.tar", name, time.Now().Nanosecond()/1e6), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	}
	if err != nil {
		return nil, err
	}
	if s.packs == nil {
		s.packs = map[string]*pack{}
	}
	s.packs[kind] = &pack{f: f, w: tar.NewWriter(f), of: session}
	return s.packs[kind], nil
}

// moment просит снять это место сейчас, не дожидаясь очереди: угол, приземление, улей.
func (e *Engine) moment(what string) {
	s := &e.samples
	s.mu.Lock()
	s.asked, s.askedAt = what, e.g.Now()
	s.mu.Unlock()
}

// study снимает, пока программа открыта.
func (e *Engine) study() {
	for {
		time.Sleep(e.glean())
	}
}

// glean решает, снимать ли сейчас, и отвечает, когда посмотреть в следующий раз.
func (e *Engine) glean() time.Duration {
	const calm = time.Second
	s, now := &e.samples, e.g.Now()
	if !e.learning() {
		return 3 * calm
	}
	size, open := e.g.Window()
	s.mu.Lock()
	if open && !s.inGame {
		s.session, s.places = now.Format("2006-01-02 15-04-05"), map[string]int{}
	}
	s.inGame = open
	asked := s.asked
	if now.Sub(s.askedAt) > 2*time.Second {
		asked = ""
	}
	session := s.session
	s.mu.Unlock()
	if !open || size.X < 400 || size.Y < 300 {
		return 3 * calm
	}
	if !e.g.Focused() || e.paused() { // чужие окна снимать нельзя
		return calm
	}
	st := e.State()
	info := map[string]any{"version": version, "time": now, "session": session, "mode": st.Mode, "stage": st.At, "field": st.Field, "hive": e.Config().Hive,
		"window": []int{size.X, size.Y}, "speed": st.Speed}
	kind, gap, place, rest := keepPlay, playEvery, "", calm/2
	if st.Mode == "run" || st.Mode == "try" {
		kind, rest = keepRoads, calm/5
		road, ms, leg, fresh := e.box.where(now)
		switch {
		case asked != "":
			gap, place, info["place"] = 0, asked, asked
		case fresh:
			gap, place = roadEvery, fmt.Sprint(road, " ", ms/1000)
		case st.FieldMax > 0:
			gap = fieldEvery
		default: // у улья и в полёте снимать нечего
			return rest
		}
		if fresh {
			info["road"], info["ms"], info["leg"] = road, ms, leg
		}
		if st.FieldMax == 0 {
			info["pitch"] = camPitch
		}
		if at, yaw, _, ok := e.here.now(); ok {
			info["map"] = map[string]any{"x": round1(at.x), "y": round1(at.y), "yaw": yaw}
		}
	}
	if !s.due(kind, now, gap) {
		return rest
	}
	keys := []Key{}
	for _, k := range []Key{KeyW, KeyA, KeyS, KeyD, KeySpace, KeyE, KeyLeft, KeyRight, MouseL, MouseR} {
		if e.g.Pressed(k) {
			keys = append(keys, k)
		}
	}
	info["keys"] = keys
	s.mu.Lock()
	skip := place != "" && s.places[place] >= samePlace
	if kind == keepPlay {
		if s.idle++; len(keys) > 0 {
			s.idle = 0
		}
		skip = s.idle > 3 // человек отошёл или читает: одно и то же снимать незачем
	}
	if !skip && place != "" {
		s.places[place]++
	}
	if asked != "" {
		s.asked = ""
	}
	s.mu.Unlock()
	if skip {
		return rest
	}
	began := time.Now()
	img, err := e.g.Capture(image.Rectangle{Max: size})
	if err != nil || !e.g.Focused() { // пока снимал, поверх могло открыться чужое окно
		return calm
	}
	s.put(sampleShot{kind, img, within(size, shotWide, 0), 85, info})
	return max(rest, 20*time.Since(began)) // на слабом компьютере реже
}

func round1(v float64) float64 { return float64(int(v*10+10000.5)-10000) / 10 }

// where — на какой дороге макрос сейчас и в каком месте записи.
func (b *blackBox) where(now time.Time) (road string, ms, leg int, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.path != "" {
		return b.path, int(now.Sub(b.began).Milliseconds()), 0, true
	}
	if b.road == nil || now.Sub(b.marked) > 600*time.Millisecond {
		return "", 0, 0, false
	}
	return b.road.ID, int(b.pos), b.leg, true
}

// dull — токены, которых и так полно на каждом поле.
var dullTokens = []string{"honey", "bluebomb", "blueboost", "loot", "balloon", "honeymark"}

// frame готовит описание снимка токенов. Его надо собрать до того, как нейросеть начнёт думать: потом всё уже другое.
func (h *gatherer) frame(g glance) map[string]any {
	if !h.e.learning() {
		return nil
	}
	got := 0
	for _, n := range h.got {
		got += n
	}
	return map[string]any{"version": version, "kit": kitVersion, "time": g.at, "field": h.field, "window": []int{g.eye.size.X, g.eye.size.Y}, "pitch": round1(g.eye.pitch),
		"x": round1(g.x), "y": round1(g.y), "yaw": g.yaw, "pattern": h.cfg.pattern(h.field), "size": h.cfg.size(h.field), "keys": g.keys, "collected": got}
}

// keepFrame отдаёт снимок токенов на запись, если пора.
func (e *Engine) keepFrame(info map[string]any, g glance) {
	gap := tokenEvery
	k := float64(within(g.eye.size, 0, tokenHigh).Y) / float64(g.eye.size.Y)
	list := [][]any{}
	for _, t := range slices.Concat(g.list, g.weak) {
		id := "ring"
		if t.ring == nil {
			id = tokenKinds[t.kind].ID
			if t.sure >= .25 && t.sure <= .6 || !slices.Contains(dullTokens, id) {
				gap = tokenSoon
			}
		}
		in := func(v int) int { return int(float64(v)*k + .5) }
		list = append(list, []any{id, []int{in(t.at.Min.X), in(t.at.Min.Y), in(t.at.Max.X), in(t.at.Max.Y)}, float64(int(t.sure*1000+.5)) / 1000})
	}
	if !e.samples.due(keepTokens, g.at, gap) {
		return
	}
	info["found"] = list
	e.samples.put(sampleShot{keepTokens, g.img, within(g.eye.size, 0, tokenHigh), 88, info})
}
