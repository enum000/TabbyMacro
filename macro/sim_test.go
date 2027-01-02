//go:build kit

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// sim — упрощённая игра со своим временем: ходьба, камера, улей в (0,0), поле и рюкзак.
type sim struct {
	mu            sync.Mutex
	spy           func() // подглядывает за каждым шагом
	now           time.Time
	x, z, yaw     float64
	bag           float64
	down          map[Key]bool
	user          func(t time.Duration) map[Key]bool // что «нажимает человек»
	userFrom      time.Time
	making        bool
	going         bool // улей делает мёд и после ресета
	menu          int
	rival         func() bool // рядом чужой игрок, и вместо своей подсказки висит обмен с ним
	rivalPic      *image.RGBA
	shut          bool                  // Roblox вылетел, окна нет
	talk          int                   // столько раз ещё нажать, чтобы разговор кончился
	askNo         func(img *image.RGBA) // вопрос с Yes и No посреди экрана, пока на него не ответят No
	askedYes      bool
	notice        *image.RGBA // окно с кнопкой OK посреди экрана, пока его не закроют
	trades        int         // сколько раз макрос отправил ему заявку
	dead          time.Time
	sold, lost    float64 // сколько рюкзаков сдал и сколько пропало при гибели и ресетах
	low, wall     bool    // камера после гибели стоит низко; wall — и смотрит на ровную стенку улья
	unfocusedTill time.Time
	noHUD         bool
	hiveOff       bool
	sellSec       float64 // за сколько секунд сдаётся полный рюкзак
	hivePress     int
	blur          bool    // цифры в полоске не читаются
	unsold        float64 // с чем ушёл от улья посреди сдачи
	fx, fz        float64
	hx            float64 // где улей; угол стен в (40, 8), рядом пушка
	flying        time.Time
	resets        int
	within        func() bool // стоит ли на поле, если карта настоящая
	walls         bool        // на поле есть угол из двух стенок, в (95, 125)
	shy           bool        // с пыльцой в рюкзаке подсказки у улья не видно
	turned        map[Key]bool
	sight         func() float64           // какая доля вида здесь не та, что в углу у пушки
	askew         func(resets int) float64 // куда смотрит камера после ресета, если не ровно
	popup         image.Rectangle          // окно посреди экрана: над ним колесо не отдаляет камеру, и земли не видно
	mouse         image.Point
	haste         func(time.Duration) int // какой Haste в какое время
	hand          swing                   // на сколько камеру повернул человек
	rounds        bool                    // поворот клавишей округляется до 45°, как в Roblox
	from          time.Time
	cx, cz, reach float64       // где пушка и с какого расстояния она видна
	slick         float64       // ускорение, которого на экране не видно
	menuLag       time.Duration // меню со скоростью открыто и отстаёт на столько; 0 — закрыто
	mute          bool          // пушка без подсказки
	pot           time.Time     // до этого времени рядом горшок со своей подсказкой
	typedAway     int           // нажатия, ушедшие в чужое окно
	onField       time.Duration
	balloon       float64 // сколько секунд пчёлы разбирают шар после рюкзака
	honey         float64
	carry         float64                       // столько секунд пчёлы уже берут пыльцу из шара, а мёд ещё не растёт
	quitEarly     float64                       // сколько шара осталось, когда макрос ушёл
	instant       bool                          // на поле всё сразу становится мёдом, рюкзак пустой
	sameHint      bool                          // надпись у улья всегда одна и та же
	tail          float64                       // сколько секунд пчёлы доносят мёд, когда шара уже нет
	halt          float64                       // при таком остатке шара сдача один раз сама остановится
	hidden        bool                          // числа на шаре не видно
	boxes         []rock                        // препятствия
	lag           func(shot bool) time.Duration // на сколько компьютер запаздывает: со снимком и просто так
	escLag        time.Duration                 // через сколько после Esc меню начинает слушать клавиши
	escAt         time.Time
	prop          bool                                  // когда камера смотрит от улья, сам улей подпирает её сзади: она вплотную, и пола не видно
	vista         func(x, z float64) (color.RGBA, bool) // то же для всего экрана
	tint          func(x, z float64) (color.RGBA, bool) // настоящий цвет земли; false — цветы, их рисует узор
	veil          func() haze                           // цветная пелена поверх всего экрана
	plain         func(x, z float64) bool               // здесь земля полосатая вдоль хода: не видно, идёт персонаж или стоит
	jump          time.Time
	air           time.Duration // сколько длится прыжок
	bumps         int
	drag          time.Time               // до этого времени персонаж еле идёт
	other         func(x, z float64) bool // где земля не такая, как раньше
	wild          bool                    // земля нигде не повторяется, как в игре
	slowHint      time.Duration           // подсказка у улья появляется не сразу
	came          time.Time               // когда подошёл к улью
	homeless      bool                    // своего улья нет: появляется не у него
	free1         func() bool             // стоит у свободного улья
	claim         func()                  // занимает его
	cut           *lostLink               // связь с игрой потеряна
	link          *lostLink               // что будет, если открыть игру заново, хотя связь есть
	dull          bool                    // земля гладкая, по ней ничего не понять
}

// rock — препятствие; через низкое можно перепрыгнуть.
type rock struct {
	x0, z0, x1, z1 float64
	low            bool
}

func (b rock) has(x, z float64) bool { return x > b.x0 && x < b.x1 && z > b.z0 && z < b.z1 }

// free: сюда можно встать. На низком препятствии персонаж стоит, если запрыгнул.
func (s *sim) free(x, z float64) bool {
	for _, b := range s.boxes {
		if b.has(x, z) && !(b.low && (s.now.Before(s.jump.Add(s.air)) || b.has(s.x, s.z))) {
			return false
		}
	}
	return true
}

var (
	groundMaps sync.Map
	simTicks   atomic.Int64
)

// paintGround рисует землю вокруг персонажа: у каждой клетки свой цвет, поэтому видно, как он идёт.
func paintGround(img *image.RGBA, l lens, px, pz, yaw float64, wild bool, other ...func(x, z float64) bool) {
	r := img.Bounds()
	key := fmt.Sprint(r, l)
	at, ok := groundMaps.Load(key)
	if !ok {
		var list [][2]float64
		for y := r.Min.Y; y < r.Max.Y; y += 2 {
			for x := r.Min.X; x < r.Max.X; x += 2 {
				a, b, _ := l.ground(float64(x), float64(y), 0)
				list = append(list, [2]float64{a, b})
			}
		}
		at, _ = groundMaps.LoadOrStore(key, list)
	}
	list, i := at.([][2]float64), 0
	defer func() { // персонаж посередине перебирает ногами
		at := img.PixOffset(r.Min.X+r.Dx()/2, r.Min.Y+r.Dy()/2)
		img.Pix[at] = uint8(simTicks.Add(1))
	}()
	sin, cos := math.Sincos(yaw)
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			a, b := list[i][0], list[i][1]
			i++
			u, v := int(math.Floor((px+b*sin+a*cos)/4)), int(math.Floor((pz+b*cos-a*sin)/4))
			if math.IsInf(pz, 1) {
				v = 0
			}
			h := uint32(u*7349+v*9151+100000) * 2654435761
			if wild { // без узора, который повторяется
				h = (uint32(u)*2654435761 ^ uint32(v)*2246822519) * 3266489917
				h = (h ^ h>>15) * 2246822519
				h ^= h >> 13
			}
			if len(other) > 0 && other[0] != nil && other[0](float64(u*4), float64(v*4)) {
				h = (h ^ 0x5bd1e995) * 2654435761
				h ^= h >> 13
			}
			for d := range 4 {
				if q := image.Pt(x+d%2, y+d/2); q.In(r) {
					img.SetRGBA(q.X, q.Y, color.RGBA{uint8(h >> 8), uint8(h >> 16), uint8(h >> 24), 255})
				}
			}
		}
	}
}

func (s *sim) propped(z float64) bool { return s.prop && math.Cos(s.yaw) < 0 && math.Abs(z) < 6 }

// tintGround закрашивает землю её настоящим цветом там, где он известен.
func tintGround(img *image.RGBA, l lens, px, pz, yaw float64, tint func(x, z float64) (color.RGBA, bool)) {
	r := img.Bounds()
	at, _ := groundMaps.Load(fmt.Sprint(r, l))
	list, i := at.([][2]float64), 0
	sin, cos := math.Sincos(yaw)
	mid := image.Pt(r.Min.X+r.Dx()/2, r.Min.Y+r.Dy()/2)
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			a, b := list[i][0], list[i][1]
			i++
			c, ok := tint(px+b*sin+a*cos, pz+b*cos-a*sin)
			if !ok || image.Pt(x, y).In(image.Rectangle{Min: mid, Max: mid}.Inset(-2)) {
				continue
			}
			for d := range 4 {
				if q := image.Pt(x+d%2, y+d/2); q.In(r) {
					img.SetRGBA(q.X, q.Y, c)
				}
			}
		}
	}
}

// lostLink: игра потеряла связь. Клавиши не работают, на экране ничего не движется, посреди него окно с кнопкой.
type lostLink struct {
	alone, dead bool // кнопка одна; она не помогает
	btn         image.Rectangle
	back        time.Time // когда игра загрузится
	in          func()    // человек появился в игре
	clicks, new int
	late        int // столько первых запусков не загрузятся
}

func (s *sim) Relaunch(string) error {
	defer s.lock()()
	if s.cut == nil {
		s.cut = s.link
	}
	s.cut.new++
	s.shut = false
	if s.cut.back = s.now.Add(40 * time.Second); s.cut.new <= s.cut.late {
		s.cut.back = time.Time{}
	}
	return nil
}

func newSim() *sim {
	return &sim{now: time.Unix(1e9, 0), down: map[Key]bool{}, fx: 60, fz: 90, sellSec: 20, cx: 40, cz: 8, reach: 9, slick: 1, air: 600 * time.Millisecond}
}

func (s *sim) inField() bool {
	if s.within != nil {
		return s.within()
	}
	return math.Abs(s.x-s.fx) < 45 && math.Abs(s.z-s.fz) < 45
}

func (s *sim) step(d time.Duration) {
	for d > 0 {
		q := min(d, 5*time.Millisecond)
		d -= q
		s.now = s.now.Add(q)
		if s.spy != nil {
			s.spy()
		}
		if s.cut != nil {
			if !s.cut.back.IsZero() && s.now.After(s.cut.back) {
				s.cut.in()
				s.cut = nil
			}
			continue
		}
		if !s.dead.IsZero() {
			if s.now.After(s.dead) {
				s.x, s.z, s.yaw, s.dead, s.low = s.hx, 0, 0, time.Time{}, true // камера встаёт ровно, но низко
				s.lost, s.bag = s.lost+s.bag, 0                                // в игре рюкзак после гибели и ресета пустой
				if s.askew != nil {
					s.yaw = s.askew(s.resets)
				}
			}
			continue
		}
		if !s.flying.IsZero() {
			if s.now.After(s.flying) {
				s.x, s.z, s.flying = 60, 60, time.Time{}
			}
			continue
		}
		keys := s.down
		if s.user != nil {
			keys = s.user(s.now.Sub(s.userFrom))
			if keys[KeyE] {
				s.launch()
			}
			for k, a := range map[Key]float64{KeyLeft: -math.Pi / 4, KeyRight: math.Pi / 4} {
				if keys[k] && !s.turned[k] {
					s.yaw += a
				}
			}
			s.turned = keys
		}
		var f, r float64
		if keys[KeyW] {
			f++
		}
		if keys[KeyS] {
			f--
		}
		if keys[KeyD] {
			r++
		}
		if keys[KeyA] {
			r--
		}
		if n := math.Hypot(f, r); n > 0 {
			v := 28 * q.Seconds() / n * level(s.hasty()).speed()
			if s.now.Before(s.drag) {
				v *= .25
			}
			if s.x > 39.9 { // от угла и дальше
				v *= s.slick
			}
			if keys[KeySpace] && s.now.Sub(s.jump) > s.air {
				s.jump = s.now
			}
			x, z := s.x+(f*math.Sin(s.yaw)+r*math.Cos(s.yaw))*v, s.z+(f*math.Cos(s.yaw)-r*math.Sin(s.yaw))*v
			switch { // у препятствия персонаж скользит вдоль него
			case s.free(x, z):
				s.x, s.z = x, z
			case math.Abs(x-s.x) > 1e-6 && s.free(x, s.z):
				s.x = x
				s.bumps++
			case math.Abs(z-s.z) > 1e-6 && s.free(s.x, z):
				s.z = z
				s.bumps++
			default:
				s.bumps++
			}
			if s.z < 9 && s.x < 41 { // стенки: угол в (40, 8)
				s.x, s.z = min(s.x, 40), min(s.z, 8)
			}
			if s.walls && s.z > 20 {
				s.x, s.z = min(s.x, 95), min(s.z, 125)
			}
			if s.making {
				s.unsold, s.quitEarly = s.bag, s.balloon+s.tail
			}
			s.making = false
		}
		if s.inField() {
			s.onField += q
			if keys[MouseL] && s.instant {
				s.honey += q.Seconds() * 1e6
			} else if keys[MouseL] {
				s.bag = min(1, s.bag+q.Seconds()/60)
			}
		}
		if s.making {
			if s.bag > 0 || s.balloon == 0 || s.carry <= 0 {
				s.honey += q.Seconds() * 1e6
			} else {
				s.carry -= q.Seconds()
			}
			if s.bag > 0 {
				was := s.bag
				s.bag = max(0, s.bag-q.Seconds()/s.sellSec)
				s.sold += was - s.bag
			} else if s.balloon > 0 {
				if s.balloon = max(0, s.balloon-q.Seconds()); s.balloon == 0 {
					s.tail = 11
				} else if s.balloon < s.halt {
					s.halt, s.making = 0, false
				}
			} else if s.tail = max(0, s.tail-q.Seconds()); s.tail == 0 {
				s.making = false
			}
		}
	}
}

func (s *sim) hasty() int {
	if s.haste == nil {
		return 0
	}
	return s.haste(s.now.Sub(s.from))
}

func (s *sim) lock() func()                { s.mu.Lock(); return s.mu.Unlock }
func (s *sim) Window() (image.Point, bool) { defer s.lock()(); return image.Pt(1280, 720), !s.shut }
func (s *sim) Focus() bool                 { return true }
func (s *sim) Focused() bool               { defer s.lock()(); return s.now.After(s.unfocusedTill) && !s.shut }
func (s *sim) Beep(bool)                   {}
func (s *sim) CenterMouse()                { s.Point(image.Pt(640, 360)) }
func (s *sim) Point(p image.Point)         { defer s.lock()(); s.mouse = p }
func (s *sim) Wheel(int) {
	defer s.lock()()
	if s.popup.Empty() || !s.mouse.In(s.popup) {
		s.popup = image.Rectangle{}
	}
}
func (s *sim) Now() time.Time        { defer s.lock()(); return s.now }
func (s *sim) Sleep(d time.Duration) { defer s.lock()(); s.step(d + s.late(false)) }
func (s *sim) MoveMouse(dx, dy int) {
	defer s.lock()()
	if s.down[MouseR] {
		s.low = s.low && dy == 0
		s.yaw += float64(dx) * 0.36 * math.Pi / 180
	}
}
func (s *sim) Pressed(k Key) bool {
	defer s.lock()()
	return s.down[k] || s.user != nil && s.user(s.now.Sub(s.userFrom))[k] // как в Windows: свои нажатия тоже видны
}
func (s *sim) Send(k Key, d bool) {
	defer s.lock()()
	if d && !s.now.After(s.unfocusedTill) {
		s.typedAway++
		return
	}
	s.down[k] = d
	if !d {
		return
	}
	if s.cut != nil {
		if k == MouseL && s.mouse.In(s.cut.btn) && s.cut.back.IsZero() {
			if s.cut.clicks++; !s.cut.dead && !s.cut.alone {
				s.cut.back = s.now.Add(25 * time.Second)
			}
		}
		return
	}
	if k == MouseL && s.mouse.In(image.Rect(545, 390, 735, 430)) {
		s.notice = nil
	}
	if k == MouseL && s.askNo != nil {
		if s.mouse.In(image.Rect(680, 380, 800, 430)) {
			s.askNo = nil
		} else if s.mouse.In(image.Rect(480, 380, 600, 430)) {
			s.askNo, s.askedYes = nil, true
		}
	}
	if k == MouseL && s.talk > 0 && s.mouse.Y > 480 {
		s.talk--
	}
	switch k {
	case KeyLeft, KeyRight:
		if s.yaw += math.Pi / 4 * float64(btoi(k == KeyRight)*2-1); s.rounds {
			s.yaw = math.Round(s.yaw/math.Pi*4) * math.Pi / 4
		}
	case KeyEsc:
		s.menu, s.escAt = 1, s.now
	case KeyR:
		if s.menu == 1 && s.now.Sub(s.escAt) >= s.escLag {
			s.menu = 2
		}
	case KeyEnter:
		if s.menu == 2 {
			s.menu, s.resets, s.making = 0, s.resets+1, s.going
			s.dead = s.now.Add(5 * time.Second)
		}
	case KeyE:
		if s.rival != nil && s.rival() {
			s.trades++
			return
		}
		s.launch()
		if s.homeless {
			if s.free1 != nil && s.free1() {
				s.claim()
			}
			return
		}
		if math.Hypot(s.x-s.hx, s.z) < 5 && !s.hiveOff {
			s.making = !s.making
			s.hivePress++
		}
	}
}

func (s *sim) atCannon() bool {
	return s.dead.IsZero() && s.flying.IsZero() && math.Hypot(s.x-s.cx, s.z-s.cz) < s.reach
}

func (s *sim) launch() {
	if s.atCannon() {
		s.flying = s.now.Add(2 * time.Second)
	}
}

// write рисует число образцами знаков.
func write(img *image.RGBA, x, y int, text string) {
	writeIn(img, x, y, text, color.RGBA{250, 250, 250, 255})
}

func writeIn(img *image.RGBA, x, y int, text string, ink color.RGBA) {
	for i := range text {
		for _, g := range samples {
			if g.char != text[i] {
				continue
			}
			w := int(glyphH*g.wide + .5)
			for p := 0; p < w*glyphH; p++ {
				v := float64(g.grid[p/w*glyphW+p%w*glyphW/w]-'a') / 25
				if q := image.Pt(x+p%w, y+p/w); v > .1 && q.In(img.Bounds()) {
					k := (130 + v*120) / 250
					img.SetRGBA(q.X, q.Y, color.RGBA{uint8(float64(ink.R) * k), uint8(float64(ink.G) * k), uint8(float64(ink.B) * k), 255})
				}
			}
			x += w + 2
		}
	}
}

// grey рисует цифру числа на шаре.
func grey(img *image.RGBA, x, y int, char byte) int {
	for _, g := range samples {
		if g.char == char {
			w := int(16*g.wide + .5)
			for p := 0; p < w*16; p++ {
				if q := image.Pt(x+p%w, y+p/w); q.In(img.Bounds()) && g.grid[p/w*glyphH/16*glyphW+p%w*glyphW/w] > 'l' {
					img.SetRGBA(q.X, q.Y, color.RGBA{uint8(balloonInk.r), uint8(balloonInk.g), uint8(balloonInk.b), 255})
				}
			}
			return w
		}
	}
	return 0
}

// drawHaste ставит в ряд четвёртым значок с человечком и числом.
func drawHaste(img *image.RGBA, n int) {
	x0 := int(iconPitch*3 + .5)
	for y := range iconSize {
		for x := range iconSize {
			c := uint8(239 - runner[y][x]*110)
			img.SetRGBA(x0+x, iconTop+y, color.RGBA{c, c, c, 255})
		}
	}
	if n == 1 {
		return
	}
	for y := 26; y < 45; y++ {
		for x := 14; x < 46; x++ {
			img.SetRGBA(x0+x, iconTop+y, color.RGBA{0, 0, 0, 255})
		}
	}
	at := x0 + 44
	for _, c := range []byte{byte('0' + n%10), '1'} {
		if c == '1' && n < 10 {
			break
		}
		for _, g := range samples {
			if g.char != c {
				continue
			}
			w := max(3, int(15*g.wide+.5))
			at -= w
			for p := 0; p < w*15; p++ {
				v := float64(g.grid[p/w*glyphH/15*glyphW+p%w*glyphW/w]-'a') / 25
				if q := uint8(130 + v*120); v > .3 {
					img.SetRGBA(at+p%w, iconTop+29+p/w, color.RGBA{q, q, q, 255})
				}
			}
			at -= 2
		}
	}
}

func (s *sim) Capture(r image.Rectangle) (*image.RGBA, error) {
	defer s.lock()()
	img := image.NewRGBA(r)
	if s.veil != nil && r.Dy() > 200 {
		if h := s.veil(); h.g > 0 {
			defer h.over(img)
		}
	}
	defer func() { s.step(s.late(true)) }()
	if s.cut != nil { // снимок любого места: замершая игра, а поверх неё окно; пока грузится, экран пустой
		if !s.cut.back.IsZero() {
			return img, nil
		}
		all := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		for i := range all.Pix {
			all.Pix[i] = uint8(90 + i/4%1280/9 + i/5120/6)
		}
		s.cut.btn = drawnDialog(all, 500, 300, color.RGBA{57, 59, 61, 255}, s.cut.alone)
		draw.Draw(img, r, all, r.Min, draw.Src)
		return img, nil
	}
	if s.talk > 0 || s.askNo != nil {
		ask, talk := s.askNo, s.talk > 0
		defer func() {
			for i := range img.Pix {
				if i%4 < 3 {
					img.Pix[i] = uint8(int(img.Pix[i]) * 3 / 10)
				}
			}
			if ask != nil {
				ask(img)
			}
			if talk {
				draw.Draw(img, image.Rect(340, 540, 940, 552).Intersect(r), image.NewUniform(color.RGBA{34, 87, 168, 255}), image.Point{}, draw.Src)
				draw.Draw(img, image.Rect(340, 552, 940, 690).Intersect(r), image.NewUniform(color.RGBA{50, 131, 255, 255}), image.Point{}, draw.Src)
			}
		}()
	}
	if s.notice != nil { // всё, кроме окна, темнеет
		defer func() {
			for i := range img.Pix {
				if i%4 < 3 {
					img.Pix[i] = uint8(int(img.Pix[i]) * 3 / 10)
				}
			}
			draw.Draw(img, s.notice.Bounds().Sub(s.notice.Bounds().Min).Add(image.Pt(640-330, 360-185)), s.notice, s.notice.Bounds().Min, draw.Src)
		}()
	}
	if l := (lens{image.Pt(1280, 720), camPitch}); r == groundBox(l) {
		if s.dull || s.low && s.wall { // весь экран стенка не занимает
			return img, nil
		}
		x, z := s.under()
		if !s.flying.IsZero() { // в полёте земля несётся мимо
			x += 40 * s.flying.Sub(s.now).Seconds()
		}
		if s.plain != nil && s.plain(x, z) {
			z = math.Inf(1)
		}
		paintGround(img, l, x, z, s.yaw, s.wild, s.other)
		if !s.popup.Empty() || s.propped(z) {
			tintGround(img, l, x, z, s.yaw, func(x, z float64) (color.RGBA, bool) { return color.RGBA{40, 30, 30, 255}, true })
		} else if s.tint != nil && !math.IsInf(z, 1) {
			tintGround(img, l, x, z, s.yaw, s.tint)
		}
		return img, nil
	}
	if size := image.Pt(1280, 720); r == wholeBox(size) {
		s.paintAll(img, lens{size, camPitch})
		return img, nil
	}
	if r == vistaBox(image.Pt(1280, 720)) { // весь экран: улей здесь не нарисован, только пол перед ним
		if x, z := s.under(); s.vista != nil && s.flying.IsZero() && !s.propped(z) {
			paintGround(img, lens{image.Pt(1280, 720), camPitch}, x, z, s.yaw, false, nil)
			tintGround(img, lens{image.Pt(1280, 720), camPitch}, x, z, s.yaw, s.vista)
		}
		return img, nil
	}
	if r.Min.Y == iconTop {
		if n := s.hasty(); n > 0 {
			drawHaste(img, n)
		}
		return img, nil
	}
	if s.rival != nil && s.rival() && r == hintArea(image.Pt(1280, 720)) {
		draw.Draw(img, r, s.rivalPic, s.rivalPic.Bounds().Min, draw.Src)
		return img, nil
	}
	x0, x1 := 704, 947
	own := !s.homeless && s.dead.IsZero() && math.Hypot(s.x-s.hx, s.z) < 5 && !(s.shy && s.bag > 0)
	if !own {
		s.came = time.Time{}
	} else if s.came.IsZero() {
		s.came = s.now
	}
	own = own && s.now.Sub(s.came) >= s.slowHint
	hint := own || s.atCannon() && !s.mute || s.now.Before(s.pot) || s.homeless && s.dead.IsZero() && s.free1 != nil && s.free1()
	row := make([]uint8, 4*r.Dx())
	far := 0.0
	if s.sight != nil {
		far = s.sight()
	}
	place := uint32(math.Floor(s.x/12))*2654435761 ^ uint32(math.Floor(s.z/12))*2246822519 ^ uint32(math.Round(s.yaw/math.Pi*4))*40503
	for y := r.Min.Y; y < r.Max.Y; y++ {
		if (y-r.Min.Y)%8 == 0 { // вид меняется плавно, считать каждую точку незачем
			for x := r.Min.X; x < r.Max.X; x++ {
				var v float64
				if far > 0 && dice((x-282)/100, (y-94)/88) < far { // этот кусок вида здесь уже другой
					v = 60 + 140*dice(x/24, y/24, int(s.x/4), int(s.z/4), int(math.Round(s.yaw/math.Pi*4)))
				} else if s.wild && s.sight == nil { // вид зависит и от места, и ничего общего с соседним
					h := (place ^ uint32(x/24)*3266489917 ^ uint32(y/24)*668265263) * 2654435761
					h = (h ^ h>>15) * 2246822519
					v = 60 + float64(h>>16%140)
				} else {
					a := s.yaw + float64(x-640)/900
					v = 120 + 40*math.Sin(a+1) + 30*math.Sin(2*a) + 25*math.Sin(5*a+2) + 25*math.Sin(18*a+float64(y)/80)
				}
				p := row[4*(x-r.Min.X):]
				p[0], p[1], p[2], p[3] = uint8(v*.6), uint8(v), uint8(v*.5), 255
			}
		}
		copy(img.Pix[img.PixOffset(r.Min.X, y):], row)
		for x := max(r.Min.X, 601); !s.noHUD && y < 34 && x < min(r.Max.X, 960); x++ {
			c := color.RGBA{250, 250, 250, 255}
			if y > 6 && y < 26 && x >= x0 && x < x1 {
				c = color.RGBA{120, 120, 120, 255}
				if float64(x-x0) < s.bag*float64(x1-x0) {
					c = color.RGBA{90, 200, 80, 255}
				}
				if s.blur && y > 12 && y < 20 && (x*7+y*13+int(s.bag*1e6))%97 == 0 { // цифры, которые не прочитать
					c = color.RGBA{255, 255, 255, 255}
				}
			}
			img.SetRGBA(x, y, c)
		}
		for x := max(r.Min.X, 461); hint && y >= 78 && y < 150 && x < min(r.Max.X, 820); x++ {
			c := color.RGBA{60, 120, 230, 255}
			if s.making && !s.sameHint {
				c = color.RGBA{200, 60, 30, 255}
			}
			if y > 110 && y < 126 && (own && x%20 < 7 || !own && x%34 < 9) { // у улья написано одно, у пушки и горшка другое
				c = color.RGBA{255, 255, 255, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	if s.balloon > 0 && !s.hidden && s.dead.IsZero() && math.Hypot(s.x-s.hx, s.z) < 12 {
		x, digits := 590, fmt.Sprint(int64(s.balloon*1e8))
		for i := range digits { // через каждые три цифры запятая
			if i > 0 && (len(digits)-i)%3 == 0 {
				x += 7
			}
			x += grey(img, x, 400, digits[i]) + 2
		}
	}
	if l := (lens{image.Pt(1280, 720), camPitch}); groundBox(l).In(r) && s.inField() && !s.dull { // земля видна и на большом снимке
		paintGround(img.SubImage(groundBox(l)).(*image.RGBA), l, s.x, s.z, s.yaw, s.wild)
	}
	if s.menuLag > 0 && r.Min.X == 0 && r.Min.Y >= menuTop {
		n := 0
		if s.haste != nil {
			n = s.haste(max(0, s.now.Sub(s.from)-s.menuLag))
		}
		drawSpeed(img, 400, 28*level(n).speed())
	}
	if !s.noHUD && !s.blur {
		room := 445700732 // на поле рюкзак больше, чем у улья
		if !s.inField() {
			room = 128860875
		}
		write(img, x0+4, 9, fmt.Sprintf("%d/%d", int(s.bag*445700732), room))
		writeIn(img, x0-326, 9, fmt.Sprint(44_268_847_160_253+int(s.honey)), color.RGBA{255, 226, 120, 255})
	}
	return img, nil
}

// under — где земля, которую видно под персонажем. Пока камера низко, она не похожа ни на какую.
func (s *sim) under() (x, z float64) {
	if s.low {
		return 9000 + 4*s.x, 9000 + 4*s.z
	}
	return s.x, s.z
}

// paintAll рисует землю на снимке всего экрана.
func (s *sim) paintAll(land *image.RGBA, l lens) {
	if s.dull {
		return
	}
	x, z := s.under()
	if !s.flying.IsZero() {
		x += 40 * s.flying.Sub(s.now).Seconds()
	}
	paintGround(land, l, x, z, s.yaw, s.wild, s.other)
	if s.plain != nil {
		tintGround(land, l, x, z, s.yaw, func(x, z float64) (color.RGBA, bool) { return color.RGBA{50, 90, 220, 255}, s.plain(x, z) })
	}
	if s.tint != nil {
		tintGround(land, l, x, z, s.yaw, s.tint)
	}
	if !s.popup.Empty() || s.propped(z) {
		tintGround(land, l, x, z, s.yaw, func(x, z float64) (color.RGBA, bool) { return color.RGBA{40, 30, 30, 255}, true })
	}
}

// walk: человек летит с пушки и идёт к середине поля: вперёд 30 студов.
func walk(t time.Duration) map[Key]bool {
	ms := t.Milliseconds()
	return map[Key]bool{KeyE: ms > 1000 && ms < 1100, KeyW: ms > 4000 && ms < 5071}
}

// side: человек идёт от улья вправо и упирается в угол.
func side(studs float64) func(time.Duration) map[Key]bool {
	return func(t time.Duration) map[Key]bool {
		end := time.Second + time.Duration(studs/28*float64(time.Second))
		return map[Key]bool{KeyD: t > time.Second && t < end, KeyW: t > end-300*time.Millisecond && t < end+100*time.Millisecond}
	}
}

// takes ведёт одну запись от начала до F2.
func takes(t *testing.T, s *sim, e *Engine, start func() error, user func(time.Duration) map[Key]bool) error {
	t.Helper()
	if err := start(); err != nil {
		return err
	}
	for st := e.State(); st.Phase != "you" && st.Mode == "record"; st = e.State() {
		time.Sleep(50 * time.Microsecond)
	}
	s.mu.Lock()
	s.userFrom, s.user = s.now, user
	s.mu.Unlock()
	for e.State().Mode == "record" {
		s.mu.Lock()
		far := s.now.Sub(s.userFrom) > 7*time.Second
		s.mu.Unlock()
		if far {
			e.Finish()
		}
		time.Sleep(50 * time.Microsecond)
	}
	e.Wait()
	s.mu.Lock()
	s.user = nil
	s.mu.Unlock()
	if m := e.State().Error; m != "" {
		return errorString(m)
	}
	return nil
}

func recorded(t *testing.T, s *sim, walk func(time.Duration) map[Key]bool) (*Engine, error) {
	t.Helper()
	e := newEngine(s, Store{t.TempDir()})
	if err := e.Record("Сосны"); err == nil {
		t.Fatal("поле записывается без дороги до пушки")
	}
	if err := takes(t, s, e, func() error { return e.RecordRoad(1) }, side(40)); err != nil {
		t.Fatal(err)
	}
	return e, takes(t, s, e, func() error { return e.Record("Сосны") }, walk)
}

type errorString string

func (e errorString) Error() string { return string(e) }

func run(t *testing.T, s *sim, e *Engine, until func(State) bool) State {
	t.Helper()
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; e.State().Mode == "run" && !until(e.State()); i++ {
		if i > 120000 { // настоящих секунд: когда рядом идут другие тесты, долгому кругу 30 не хватало
			t.Fatalf("круг не закончился: %v", e.State().Log)
		}
		time.Sleep(time.Millisecond)
	}
	e.Stop()
	e.Wait()
	st := e.State() // до замка: состояние само смотрит на часы игры
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, d := range s.down {
		if d {
			t.Errorf("клавиша %s осталась зажатой", k)
		}
	}
	return st
}

func TestCycle(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	if !s.inField() || math.Hypot(s.x-s.fx, s.z-s.fz) > 3 {
		t.Fatalf("человек дошёл в %.1f %.1f", s.x, s.z)
	}
	base := s.yaw
	for _, off := range []float64{0, math.Pi / 2, 0.3, rand.Float64() * 6} { // камеру между запусками повернули
		s.yaw = base + off
		s.onField = 0
		st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 })
		if st.Cycles < 3 || st.Error != "" {
			t.Fatalf("поворот %.2f: %+v", off, st)
		}
		if s.onField < 2*time.Minute {
			t.Errorf("поворот %.2f: на поле всего %v, %v", off, s.onField, st.Log)
		}
	}
}

func TestPatternsClosed(t *testing.T) {
	for id, p := range patterns {
		if _, ok := natroPatterns()[id]; ok { // рисунки Natro начинаются и кончаются у спринклера, а круг у них не замкнут
			continue
		}
		for size := 1; size <= 5; size++ {
			var x, z, x0, x1, z0, z1 float64
			for _, l := range p.legs(size) {
				var f, r float64
				for _, k := range l.keys {
					f += map[Key]float64{KeyW: 1, KeyS: -1}[k]
					r += map[Key]float64{KeyD: 1, KeyA: -1}[k]
				}
				if n := math.Hypot(f, r); n > 0 {
					x += r / n * l.studs
					z += f / n * l.studs
				}
				x0, x1, z0, z1 = min(x0, x), max(x1, x), min(z0, z), max(z1, z)
			}
			if math.Hypot(x, z) > 0.01 {
				t.Errorf("%s %d: уводит на %.1f %.1f", id, size, x, z)
			}
			if math.Abs(x0+x1) > 0.01 || math.Abs(z0+z1) > 0.01 {
				t.Errorf("%s %d: не по центру: %.1f..%.1f, %.1f..%.1f", id, size, x0, x1, z0, z1)
			}
		}
	}
}

func TestRecordRefusesMouseTurn(t *testing.T) {
	oldRoads(t)
	_, err := recorded(t, newSim(), func(d time.Duration) map[Key]bool {
		return map[Key]bool{KeyW: d > time.Second, MouseR: d > 2*time.Second}
	})
	if err == nil {
		t.Fatal("запись с поворотом мышкой принята")
	}
}

func TestFailures(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	never := func(State) bool { return false }
	s.hiveOff, s.bag = true, .5
	if st := run(t, s, e, never); st.Error == "" {
		t.Error("не заметил, что улей не принимает")
	}
	s.hiveOff, s.noHUD = false, true
	if st := run(t, s, e, never); st.Error == "" {
		t.Error("не заметил, что полоски нет")
	}
	// окно ушло назад посреди работы: ничего не печатаем и потом продолжаем
	s.noHUD, s.bag = false, 0
	lost := false
	st := run(t, s, e, func(x State) bool {
		if !lost && x.FarmSec == 0 && x.RunSec > 30 {
			lost = true
			s.mu.Lock()
			s.unfocusedTill = s.now.Add(20 * time.Second)
			s.mu.Unlock()
		}
		return x.Cycles >= 2
	})
	if !lost || st.Error != "" || st.Cycles < 2 {
		t.Errorf("после потери окна: lost=%v %+v", lost, st)
	}
	if s.typedAway > 1 { // одно нажатие может проскочить между проверкой и отправкой
		t.Errorf("в чужое окно ушло %d нажатий", s.typedAway)
	}
}

// Огромный рюкзак сдаётся долго: второе нажатие E остановило бы сдачу, а сдать надо всё.
func TestSlowSale(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	s.bag, s.sellSec, s.hivePress = .3, 2000, 0
	st := run(t, s, e, func(x State) bool { return x.HiveSec > 400 })
	if st.Error != "" || s.hivePress != 1 || s.unsold > 0 {
		t.Fatalf("нажатий %d, осталось %.3f, %+v", s.hivePress, s.unsold, st)
	}
}

// Сдавать нечего: у улья макрос не стоит и E не жмёт.
func TestEmptyBag(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	for _, blur := range []bool{false, true} {
		s := newSim()
		e, err := recorded(t, s, walk)
		if err != nil {
			t.Fatal(err)
		}
		s.blur, s.bag, s.hivePress = blur, 5000./237462404, 0
		st := run(t, s, e, func(x State) bool { return strings.HasPrefix(x.Text, "Фармлю") })
		if st.Error != "" || s.hivePress != 0 || st.HiveSec > 1 {
			t.Fatalf("размыто %v: нажатий %d, %+v", blur, s.hivePress, st)
		}
	}
}

// Персонаж вышел с поля: макрос замечает это быстро и идёт заново.
func TestLeavesField(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	pushed := false
	before := s.resets
	st := run(t, s, e, func(x State) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !pushed && s.onField > 20*time.Second && s.inField() {
			pushed, s.x = true, 400
			s.onField = 0
		}
		return pushed && s.onField > 20*time.Second
	})
	if !pushed || st.Error != "" || s.resets-before != 2 {
		t.Fatalf("%v %d %+v", pushed, s.resets-before, st)
	}
}

func TestPerField(t *testing.T) {
	c := defaults()
	c.PerField = map[string]FieldSet{"Clover": {Size: 1}, "Rose": {Pattern: "stand"}, "Pepper": {Pattern: "нет", Size: 0}}
	c.fix()
	if len(c.PerField) != 2 || len(c.legs("Rose")) != 1 || len(c.legs("Clover")) >= len(c.legs("Spider")) {
		t.Fatal(c.PerField)
	}
}

// Мелкая ошибка пути пропадает в углу.
func TestCornerPress(t *testing.T) {
	evs := []Event{{200, KeyD, true}, {1500, KeyW, true}, {1900, KeyD, false}, {2000, KeyW, false}}
	if ms := press(evs, 2100); ms != 2900 || evs[2].Ms != 2600 || evs[3].Ms != 2700 {
		t.Fatal(ms, evs)
	}
}

// Поле записано от первого улья, а фармить можно и от другого.
func TestAnyHive(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	s.hx = -70
	if err := takes(t, s, e, func() error { return e.RecordRoad(3) }, side(106)); err != nil {
		t.Fatal(err)
	}
	if e.Config().Hive != 3 || len(e.store.roads()) != 2 || len(e.store.fields()) != 1 || len(e.Config().Routes) != 1 {
		t.Fatalf("%+v", e.Config())
	}
	if err := e.Try(e.Config().Routes[0]); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if d := math.Hypot(s.x-s.fx, s.z-s.fz); d > 3 {
		t.Fatalf("от третьего улья пришёл мимо на %.1f", d)
	}
	s.onField = 0
	if st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 }); st.Cycles < 2 || st.Error != "" || s.onField < 80*time.Second {
		t.Fatalf("%v %+v", s.onField, st)
	}
}

// До пушки нельзя ни стрелять, ни крутить камеру.
func TestRoadRules(t *testing.T) {
	oldRoads(t)
	for _, k := range []Key{KeyE, KeyRight} {
		s := newSim()
		e := newEngine(s, Store{t.TempDir()})
		err := takes(t, s, e, func() error { return e.RecordRoad(2) }, func(d time.Duration) map[Key]bool {
			return map[Key]bool{KeyD: d > time.Second, k: d > 2*time.Second}
		})
		if err == nil || len(e.store.roads()) != 0 {
			t.Errorf("%s: запись принята", k)
		}
	}
}

// Снимки ничего не перезаписывают, а название поля не ломает имя файла.
func TestSnapshots(t *testing.T) {
	oldRoads(t)
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Try(e.State().LastID); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if st := e.State(); st.Last != "tried" || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	for range 2 {
		if err := e.Snap(); err != nil {
			t.Fatal(err)
		}
		s.Sleep(time.Second)
	}
	for pattern, want := range map[string]int{"конец записи Сосны.png": 1, "куда привёл путь Сосны.png": 1, "снимки/*.png": 2} {
		if got, _ := filepath.Glob(filepath.Join(e.store.dir, pattern)); len(got) != want {
			t.Errorf("%s: %d", pattern, len(got))
		}
	}
	if got := fileName(`a/b\c:"?.`); got != "a_b_c____" {
		t.Error(got)
	}
}

func (s *sim) late(shot bool) time.Duration {
	if s.lag == nil {
		return 0
	}
	return s.lag(shot)
}

// dice — случайное, но для тех же чисел всегда одно и то же число от 0 до 1.
func dice(at ...int) float64 {
	h := uint32(2166136261)
	for _, v := range at {
		h = (h ^ uint32(int32(v))) * 2654435761
		h ^= h >> 15
	}
	h *= 2246822519
	return float64((h^h>>13)>>12) / (1 << 20)
}
