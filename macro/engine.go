package main

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	errStop  = errors.New("остановлено")
	errFocus = errors.New("окно Roblox не впереди")
)

type State struct {
	Mode       string    `json:"mode"` // idle, run, record, try
	Text       string    `json:"text"`
	Error      string    `json:"error"`
	Bag        float64   `json:"bag"` // -1 — не видно
	Field      string    `json:"field"`
	Cycles     int       `json:"cycles"`
	FarmSec    int       `json:"farmSec"`
	HiveSec    int       `json:"hiveSec"`
	RunSec     int       `json:"runSec"`
	Phase      string    `json:"phase"` // чья очередь: macro, you, wait
	Last       string    `json:"last"`  // что только что закончилось: recorded, tried
	LastID     string    `json:"lastID"`
	LastName   string    `json:"lastName"`
	LastHive   int       `json:"lastHive"` // если это была дорога от улья до угла
	Hive       int       `json:"hive"`     // от какого улья сейчас записывается или проверяется дорога до угла
	LastBack   bool      `json:"lastBack"` // это была дорога домой
	Whole      bool      `json:"whole"`    // последняя запись была целиком, все этапы подряд
	Step       int       `json:"step"`     // какой этап дороги домой записывает человек
	Haste      int       `json:"haste"`
	Speed      float64   `json:"speed"`   // студов в секунду, 0 — ещё не смотрели
	Move       string    `json:"move"`    // что персонаж делает прямо сейчас
	At         int       `json:"at"`      // какой этап дороги идёт, см. stages.go
	Shared     bool      `json:"shared"`  // дороги между ульем и пушкой только берутся, записать свои нельзя
	Walls      int       `json:"walls"`   // сколько стенок отмечено за запись
	OneWall    bool      `json:"oneWall"` // в угол поля упёрся только одной стороной, макрос просит дойти до второй стенки
	Retry      bool      `json:"retry"`   // сорвалась запись, её можно повторить
	Want       string    `json:"want"`    // что макрос прямо сейчас ищет на экране: hint, speed, corner
	LastAt     int       `json:"lastAt"`  // этап, который записан, проверен или остановлен последним
	ground     string    // узнаёт ли землю под ногами
	stoodAt    time.Time // когда отпущена последняя клавиша ходьбы
	RecSec     int       `json:"recSec"`
	Honey      int       `json:"honey"`      // сколько секунд пчёлы доделывают мёд с пустым рюкзаком
	Full       bool      `json:"full"`       // сдаётся ещё и шар
	Balloon    int64     `json:"balloon"`    // сколько в шаре осталось, 0 — не видно
	BalloonEta int       `json:"balloonEta"` // сколько секунд его ещё сдавать
	BalloonIn  int       `json:"balloonIn"`  // через сколько секунд сдавать шар, -1 — не по времени
	Log        []string  `json:"log"`
	Rev        int       `json:"rev"` // меняется, когда изменились маршруты

	Made    int64   `json:"made"`    // сколько мёда прибавилось с начала работы
	PerHour int64   `json:"perHour"` // мёд в час, 0 — ещё рано считать
	Graph   []int64 `json:"graph"`   // то же по отрезкам в полминуты

	Paused   bool `json:"paused"`   // человек нажал паузу; стоит макрос, когда Phase — pause
	Halting  bool `json:"halting"`  // человек нажал стоп, макрос доделывает последнее движение
	FieldSec int  `json:"fieldSec"` // сколько секунд уже на этом поле
	FieldMax int  `json:"fieldMax"` // сколько самое большее там пробудет, 0 — сейчас не на поле

	Stuck int `json:"stuck"` // сколько раз застревал по дороге с начала работы
	Saved int `json:"saved"` // и сколько раз сбился, но вернулся на дорогу сам

	Exam   *Exam   `json:"exam,omitempty"`   // последний экзамен дорог
	Hurdle *Hurdle `json:"hurdle,omitempty"` // последняя проверка обхода
	Super  *Super  `json:"super,omitempty"`  // последний супер-чек, см. super.go

	Errand string `json:"errand"` // каким делом занят вместо фарма: planters, collect, quests

	Task     string   `json:"task"`     // то же дело словами: «Собираю плантер на Rose»
	Act      string   `json:"act"`      // что делает в эту минуту
	Hitch    string   `json:"hitch"`    // заминка: обходит препятствие, ищет дорогу
	Homing   bool     `json:"homing"`   // возвращается ресетом
	Selling  bool     `json:"selling"`  // сдаёт пыльцу
	Leaving  bool     `json:"leaving"`  // время на поле вышло, доделывает рисунок
	LeaveIn  int      `json:"leaveIn"`  // через сколько секунд уйдёт с поля
	LeaveWhy string   `json:"leaveWhy"` // и почему: time, balloon, bag
	Next     []string `json:"next"`     // что будет дальше, по порядку, см. ahead.go
	Check    string   `json:"check"`    // какая идёт проверка: super, exam

	Collect   map[string]CollectMark `json:"collect"`   // сбор по таймеру: что когда взял, см. collect.go
	Boost     string                 `json:"boost"`     // какое поле усилено бустером
	BoostTill time.Time              `json:"boostTill"` // и до какого времени

	Tokens map[string]int `json:"tokens"` // сколько каких токенов собрано с начала работы
}

type Engine struct {
	turns       queue           // чей ход из полей, см. ahead.go
	job         string          // каким делом занят, чтобы не назвать его ещё раз в «Дальше»
	sells       bool            // после этого дела будет ресет и сдача
	errandsFrom time.Time       // когда начал дела этого круга
	planter     planterEye      // плантеры, см. planter.go
	slips       map[string]slip // какие дела не вышли, см. errand.go
	boost       boostOn         // какое поле усилил бустер, см. collect.go
	mouse       mouseLook       // на сколько наклоняет камеру одна точка мыши, см. level.go
	trod        *[]natroStep    // последняя пройденная дорога Natro
	ink         *inkWalk        // какой линией на карте показать следующую дорогу
	quest       questEye        // квесты, см. quest.go
	natroMiss   map[string]int  // сколько раз пришёл на поле, а пыльцы нет
	natroBad    map[string]int  // сколько раз подряд не дошёл домой с этого поля
	overran     bool            // пробегал мимо своего улья: дальше ищет его медленно с первого раза
	fieldYaw    int             // как стояла камера, когда пришёл на поле
	g           Game
	store       Store

	mu        sync.Mutex
	st        State
	cfg       Config
	stop      chan struct{}
	done      chan struct{}
	aloft     bool      // летит из пушки: паузу пока не ставить
	skipped   int       // сколько раз игра пропустила поворот камеры
	finish    bool      // F2 во время записи
	balloonAt time.Time // когда шар у улья сдан полностью
	started   time.Time
	again     func() error // повторить последнюю запись
	eye       bagEye       // где на экране полоска рюкзака

	// только для рабочего потока
	held   map[Key]bool
	slotAt [7]time.Time
	guard  bool      // следить, чтобы человек не двигал персонажа
	text   []bool    // цифры в полоске рюкзака
	textAt time.Time // когда пыльца менялась последний раз
	from   *Route    // поле, на котором сейчас стоит персонаж после фарма

	haste      level
	icon       int       // что было на значке Haste в прошлый раз
	hasteAt    time.Time // с какого времени на нём это
	oneWall    bool      // при записи человек упёрся на поле только в одну стенку
	lates      []late    // когда скорость была не той, что считал макрос
	noHaste    int       // сколько раз подряд значка Haste не видно
	paceAt     time.Time
	paceOn     *wideShot // снимок, по которому скорость уже прочитана
	menuAt     time.Time // когда просматривали меню игры целиком
	rowAt      int       // где в нём строка Movespeed
	noMenu     int       // сколько раз подряд меню не открылось
	speed      float64   // какая скорость сейчас
	meter      speedo
	seen       bool // она прочитана в меню игры, а не посчитана по Haste
	views      album
	cornerSeen bool   // угол у пушки хоть раз совпал со снимком
	offs       int    // сколько раз подряд он пришёл от улья совсем не в тот угол
	facing     string // что после ресета показал пол у улья, для записи о сбое
	floorless  bool   // у улья пола не видно, и поправить это не вышло
	partFrom   struct {
		at, corner spotXY // откуда вышел в угол поля и где этот угол
		known      bool
	}
	stretch    float64 // на сколько студов продлил отрезок до стенки поля
	drift      float64 // на сколько студов последний проход увёл вправо от хода
	wide       float64 // на сколько студов в сторону пришлось отойти в последнем обходе
	hintFull   bool    // подсказку у улья видно и с пыльцой в рюкзаке
	snags      map[string][]Snag
	likeness   float64     // насколько вид в углу у пушки похож на записанный, 0 — не сравнивал
	doubt      bool        // в прошлый раз угол был не похож
	cannonSeen bool        // подсказка у пушки хоть раз была видна
	gaze       float64     // сколько секунд уходит на взгляд под ноги
	newCorner  *image.RGBA // вид в углу у пушки, если снимка его ещё нет
	owed       []passed    // дороги, про которые ещё не ясно, туда ли они привели
	stoodAt    time.Time   // когда на поле персонаж долго стоял, какие клавиши ни нажимай
	halts      []time.Time // когда на поле персонаж не смог сдвинуться
	vigil      vigil       // не погиб ли персонаж по дороге домой
	reborn     bool        // погиб, и макрос это заметил
	fieldDeath bool        // погиб ещё на поле
	withered   string      // что было видно, когда пыльца перестала расти, см. faded
	knocks     []knock     // упоры на поле, которые ещё не записаны
	veil       haze        // последняя пелена, сквозь которую макрос узнал землю
	fits       int64       // сколько влезает в рюкзак; на поле обычно больше, чем у улья
	have       int64       // сколько пыльцы было в прошлый раз
	readAt     time.Time   // когда число пыльцы удалось прочитать
	blind      time.Time   // с какого времени оно не читается
	full       bool        // ушёл с поля, потому что рюкзак набился
	income     income
	rest       time.Duration // простоял на паузе, см. pause.go
	slowMenu   bool          // меню игры открывается медленно, клавиши ресета нажимать с паузами
	slowTried  bool          // медленные нажатия не помогли, больше не пробовать
	blinked    bool          // подсказка своего улья пропадала после клавиш ресета
	noBlink    bool          // она не пропадает никогда, и по ней не понять, был ли ресет
	faced      bool          // по полу ясно видно, что камера смотрит на улей
	swings     int           // сколько раз возвращал камеру, которую повернули мышкой
	respites   int           // сколько раз подряд передохнул вместо остановки
	stood      int           // сколько раз вставал на паузу
	farmed     bool          // после прошлой сдачи был фарм

	gate    func() error                         // можно ли сейчас работать, см. access.go
	chief   func() bool                          // создатель ли это: только он пишет дороги между ульем и пушкой
	ended   func(mode string, at int, err error) // работа закончилась
	oops    func(Trouble)                        // случился сбой, см. usage.go
	tried   []string                             // что пробовал в последнем обходе
	lessons []*lesson                            // примеры, которые ждут конца дороги, см. lessons.go
	slides  map[string][]Wall                    // где скользить вдоль стенки надо, см. slide.go
	mends   map[string]*Mend                     // починки дорог, см. mend.go
	ran     func(from string, r runData)         // пройден круг по дороге из каталога
	told    func(s Spot, ok bool)                // на дороге из каталога пришлось обходить препятствие

	common atomic.Pointer[spotMap] // где застревают остальные, см. common.go

	walls      map[string]roadWalls // нужные упоры, которые макрос узнал сам
	touched    map[Key]time.Time    // когда клавишу в прошлый раз нажали или отпустили
	outToo     bool                 // для проверок: обходить препятствия и от улья к пушке
	passed     []passed             // дороги, про которые ещё не ясно, туда ли они привели
	fails      map[string]int       // сколько раз подряд дорога привела не туда
	jumped     time.Time            // когда был прыжок
	swung      swing                // на сколько камеру повернул человек
	righting   bool                 // макрос как раз возвращает её
	rising     bool                 // персонаж появляется после ресета, и камеру вот-вот поставит ровно сама игра
	hands      int                  // сколько раз возвращал
	noFree     int                  // сколько раз подряд не нашёл и свободного улья, см. rejoin.go
	basics     []string             // какие настройки Roblox мешают, см. basics.go
	othersSeen int                  // сколько незнакомых подсказок встретил, пока искал свободный улей
	joins      int                  // сколько раз подряд заходил в игру снова, см. rejoin.go
	numb       bool                 // чужие движения мыши от своих не отличить
	turnedAt   time.Time            // когда поворачивалась камера

	finder                 tokenFinder                      // кто находит токены; nil — фармить просто рисунком
	posts                  func(*image.RGBA, lens) []spotXY // кто находит спринклеры, nil — место на поле только по счёту
	whole                  atomic.Pointer[wideShot]
	samples                sampler       // снимки для обучения
	finderNow              bool          // ждать его ответа на месте, нужно симуляции
	finderTook, finderRest time.Duration // сколько в симуляции занимает взгляд и отдых после него
	screen                 gameScreen    // окно игры, под которое он сейчас подстроен
	screenAt               time.Time     // когда его проверял
	flipTurn               bool          // клавиши поворота камеры работают наоборот
	noTurn                 bool          // клавиши камеру не поворачивают совсем

	examFor   time.Duration     // во время экзамена: сколько стоять на поле
	examSells bool              // у улья уже сдаётся пыльца
	examBag   int64             // и сколько процентов рюкзака там набрать
	proofs    map[string]bool   // что во время супер-чека видно на экране, см. super.go
	box       blackBox          // последние секунды, см. blackbox.go
	trail     trail             // линия маршрута поверх игры
	here      locator           // где персонаж на карте, см. place.go
	zones     zoneBook          // куда не ходить, см. zones.go
	guess     float64           // сколько студов последнего прохода посчитано только по часам
	traces    map[string]*trace // память дорог, см. recall.go
	rescues   int               // сколько раз за круг спасался, см. rescue.go
	unsaved   [8]int            // сколько раз подряд не вышло, по этапам
	strays    int               // сколько раз подряд земля говорила, что угол не тот
	vain      int               // сколько раз подряд осматривался по дороге зря
	pushed    []Key             // во что упёрся, когда застрял
	walked    *tracker          // последняя дорога, по которой шёл
	fell      spotXY            // сел раньше поля, и поле в той стороне
	notEdge   int               // сколько раз подряд земля говорила, что угол поля не тот
	sureEdge  map[string]bool   // дороги домой, у которых угол поля верный, хоть земля в нём и стала другой
	went      spotXY            // сколько всего прошёл шагами и дожимая в стенки, по карте
	pad       *plate            // земля у своего улья после ресета, когда камера точно стояла ровно
	signs     []*sign           // что бывает написано на подсказке у своего улья
	signed    bool              // у своего улья уже читал подсказку, и её текст есть в signs
	cut       cutAt             // где сейчас на записанной дороге, см. reborn.go
	paces     []pace            // куда шёл последние секунды
	fixAll    bool              // для проверок: поправляться на ходу на всех дорогах
	sure      bool              // в конце последней дороги земля была знакомая
	early     int               // стоит ли персонаж там, где раньше шёл дальше: 1 — да, -1 — раньше он тоже здесь упирался, 0 — неизвестно
	yaw       int               // на сколько шагов вправо повёрнута камера после ресета
}

func newEngine(g Game, s Store) *Engine {
	// в игре «Make Honey» видно и с полным рюкзаком: проверено на снимке 27 декабря
	e := &Engine{g: g, store: s, cfg: s.config(), hintFull: true, held: map[Key]bool{}, views: album{}, st: State{Mode: "idle", Text: "Готов", Bag: -1, Log: []string{}}}
	english.Store(e.cfg.Lang == "en")
	e.st.Collect = s.collected()
	e.trail.here = &e.here
	e.zones.path = s.zonesPath()
	e.overran = s.ranPastLately()
	return e
}

func (e *Engine) State() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.st
	s.Shared = e.shared()
	s.Log = append([]string{}, e.st.Log...)
	s.Graph = append([]int64{}, e.st.Graph...)
	s.BalloonIn = -1
	if !s.stoodAt.IsZero() && e.g.Now().Sub(s.stoodAt) > 500*time.Millisecond {
		s.Move = "Стою"
	}
	if s.Mode == "run" {
		s.RunSec = int(e.g.Now().Sub(e.started).Seconds())
		if e.cfg.Balloon == "timer" {
			s.BalloonIn = max(0, e.cfg.BalloonMin*60-int(e.g.Now().Sub(e.balloonAt).Seconds()))
		}
	}
	return s
}

func (e *Engine) set(f func(*State)) { e.mu.Lock(); f(&e.st); e.mu.Unlock() }

func (e *Engine) phase(p string) { e.set(func(s *State) { s.Phase = p }) }

// Dismiss убирает последнее сообщение с острова.
func (e *Engine) Dismiss() {
	e.set(func(s *State) { s.Error, s.Last, s.LastAt, s.LastBack = "", "", 0, false })
}

func (e *Engine) say(format string, a ...any) {
	t := fmt.Sprintf(format, a...)
	line := e.g.Now().Format("15:04:05") + "  " + t
	e.note(t)
	e.mu.Lock()
	e.st.Text = t
	e.st.Log = append(e.st.Log, line)
	if len(e.st.Log) > 60 {
		e.st.Log = e.st.Log[len(e.st.Log)-60:]
	}
	e.mu.Unlock()
}

// note дописывает строку в журнал на диске.
func (e *Engine) note(t string) {
	e.box.line(e.g.Now(), "журнал: "+t)
	if f, err := os.OpenFile(filepath.Join(e.store.dir, "журнал.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintln(f, e.g.Now().Format("2006-01-02 15:04:05  ")+t)
		i, err := f.Stat()
		f.Close()
		if err == nil && i.Size() > logMost { // за недели работы журнал не должен расти без конца
			os.Rename(f.Name(), filepath.Join(e.store.dir, "журнал старый.txt"))
		}
	}
}

// logMost — после этого размера журнал начинается заново, а прежний лежит рядом. Это больше суток работы.
const logMost = 4 << 20

func (e *Engine) Config() Config { e.mu.Lock(); defer e.mu.Unlock(); return e.cfg.clone() }

func (e *Engine) SetConfig(c Config) error {
	c.fix()
	e.mu.Lock()
	defer e.mu.Unlock()
	english.Store(c.Lang == "en")
	if was := e.cfg; c.Field != was.Field || c.Hive != was.Hive || c.Many != was.Many || !slices.Equal(c.Routes, was.Routes) {
		e.st.Rev++ // поле и улей меняют и на островке, а в меню оставались прежние
	}
	e.cfg = c
	return save(e.store.cfgPath(), c)
}

// --- запуск и остановка ---

func (e *Engine) begin(mode string, work func() error) error {
	if e.gate != nil {
		if err := e.gate(); err != nil {
			return err
		}
	}
	e.mu.Lock()
	if e.st.Mode != "idle" {
		e.mu.Unlock()
		return errors.New("макрос уже работает")
	}
	e.st.Mode, e.st.Error, e.st.Phase, e.st.Last, e.st.LastAt, e.st.Retry, e.st.Whole = mode, "", "macro", "", 0, false, false
	if mode == "run" {
		e.st.Cycles, e.st.FarmSec, e.st.HiveSec, e.st.Stuck, e.st.Tokens = 0, 0, 0, 0, nil
		e.st.Made, e.st.PerHour, e.st.Graph = 0, 0, nil
		e.income = income{}
	}
	e.st.Next, e.st.Check, e.turns, e.job = nil, "", queue{}, ""
	e.stop, e.done, e.finish, e.started = make(chan struct{}), make(chan struct{}), false, e.g.Now()
	done := e.done
	e.mu.Unlock()
	go func() {
		defer close(done)
		e.passed, e.noMenu = nil, 0 // в прошлый раз меню могло не открыться, но это не навсегда
		e.aloft, e.skipped = false, 0
		e.full = false // остановили по дороге домой: в новом запуске это уже не «не дошёл до улья»
		if mode != "record" {
			go e.watch20(done)
		}
		err := work()
		e.releaseAll() // сначала отпустить клавиши, снимки и записи потом
		at := e.State().At
		if errors.Is(err, errStop) && (at > 0 || mode == "run") {
			e.spill("остановил человек")
		} else if err != nil && !errors.Is(err, errStop) && mode != "record" {
			e.spill("макрос остановился")
		}
		if errors.Is(err, errStop) {
			text := ""
			if at == stOut { // остановил по дороге к пушке: может быть, персонаж шёл не туда
				text = e.facing + ". " + e.gait()
			}
			e.mishap("left", true, text)
		} else if err != nil {
			e.mishap("stop", false, err.Error())
		}
		e.releaseAll()
		e.set(func(s *State) {
			if s.At > 0 && errors.Is(err, errStop) && s.Mode != "record" { // человек остановил посреди дороги: предложим её переписать
				s.Last, s.LastAt, s.LastName = "stopped", s.At, s.Field
			}
			s.Mode, s.Phase, s.Field, s.Hive, s.Step, s.At, s.Move, s.Honey, s.Full, s.Balloon = "idle", "", "", 0, 0, 0, "", 0, false, 0
			s.Paused, s.Halting, s.FieldSec, s.FieldMax = false, false, 0, 0
			s.Task, s.Act, s.Hitch, s.Next, s.Check = "", "", "", nil, ""
			s.Homing, s.Selling, s.Leaving, s.LeaveIn, s.LeaveWhy = false, false, false, 0, ""
		})
		e.lessonsDone("неизвестно")
		if err != nil && !errors.Is(err, errStop) {
			e.keep("остановка.png")
			e.say("Остановился: %v", err)
			e.set(func(s *State) { s.Error, s.Retry = err.Error(), mode == "record" })
			e.g.Beep(false)
		} else if errors.Is(err, errStop) {
			e.say("Остановлен")
		}
		if e.ended != nil {
			e.ended(mode, at, err)
		}
	}()
	return nil
}

func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.st.Mode == "idle" {
		return
	}
	select {
	case <-e.stop:
	default:
		close(e.stop)
		e.st.Halting = true
		go e.note("Нажали стоп") // по времени видно, сразу ли макрос остановился
	}
}

// brisk считает что-то долгое так, чтобы стоп не ждал конца. Брошенный счёт доделается сам, поэтому f не трогает состояние макроса.
func (e *Engine) brisk(f func()) error {
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
		return nil
	case <-e.stop:
		return errStop
	}
}

func (e *Engine) Wait() {
	e.mu.Lock()
	d := e.done
	e.mu.Unlock()
	if d != nil {
		<-d
	}
}

func (e *Engine) stopped() bool {
	select {
	case <-e.stop:
		return true
	default:
		return false
	}
}

// --- клавиши ---

func (e *Engine) sleep(d time.Duration) error { return e.until(e.g.Now().Add(d)) }

// doze — короткая пауза на поле. Пройденное там считается по часам, поэтому просыпаться точно незачем.
func (e *Engine) doze(d time.Duration) error {
	if g, ok := e.g.(interface{ Doze(time.Duration) }); ok && !e.guard && !e.stopped() {
		g.Doze(d)
		return nil
	}
	return e.sleep(d)
}

func (e *Engine) until(t time.Time) error {
	for {
		if e.stopped() {
			return errStop
		}
		if e.guard {
			for _, k := range []Key{KeyW, KeyA, KeyS, KeyD, KeySpace} {
				if !e.held[k] && e.g.Pressed(k) { // свои нажатия Windows показывает так же, как чужие
					return errMoved
				}
			}
		}
		left := t.Sub(e.g.Now())
		if e.vigil.peek(e, left); e.vigil.home && !e.alive() {
			return errReborn
		}
		if left = t.Sub(e.g.Now()); left <= 0 {
			return nil
		}
		e.g.Sleep(min(left, 50*time.Millisecond))
	}
}

// press нажимает только в окно Roblox: если впереди другое окно, макрос ничего в него не напечатает.
func (e *Engine) press(k Key, down bool) error {
	if !down {
		if e.held[k] {
			e.paced()
			e.g.Send(k, false)
			delete(e.held, k)
			e.touch(k)
			e.box.line(e.g.Now(), "отпустил "+string(k))
			e.motion(k, false)
		}
		return nil
	}
	if e.stopped() {
		return errStop
	}
	if k != KeySpace { // прыжок и планер ждать не могут
		if err := e.away(); err != nil {
			return err
		}
	} else if _, err := e.behind(awayMost); err != nil {
		return err
	}
	e.paced()
	e.g.Send(k, true)
	e.held[k] = true
	e.touch(k)
	e.box.line(e.g.Now(), "нажал "+string(k))
	switch k {
	case KeySpace:
		e.jumped = e.g.Now()
	case KeyLeft, KeyRight:
		e.turnedAt = e.g.Now()
		if e.yaw++; (k == KeyLeft) != e.flipTurn {
			e.yaw -= 2
		}
	}
	e.motion(k, true)
	return nil
}

// overWalk — на сколько студов можно пройти лишнего у поворота, не возвращаясь.
const overWalk = 3.0

// tapLeast — короче этого нажатие игра может и не заметить. Когда компьютер запнулся, макрос догоняет запись, и пробел
// нажимался и отпускался в один миг: планер после пушки не открывался, и персонаж падал далеко за полем.
const tapLeast = 50 * time.Millisecond

func (e *Engine) touch(k Key) {
	if e.touched == nil {
		e.touched = map[Key]time.Time{}
	}
	e.touched[k] = e.g.Now()
}

// spaced ждёт, пока с прошлого нажатия или отпускания этой клавиши пройдёт хоть немного времени.
func (e *Engine) spaced(k Key) error {
	at, ok := e.touched[k]
	if d := tapLeast - e.g.Now().Sub(at); ok && !isWalk(k) && d > 0 {
		return e.sleep(d)
	}
	return nil
}

func (e *Engine) tap(k Key) error {
	if err := e.press(k, true); err != nil {
		return err
	}
	err := e.sleep(70 * time.Millisecond)
	e.press(k, false)
	if err != nil {
		return err
	}
	return e.sleep(90 * time.Millisecond)
}

func (e *Engine) releaseAll() {
	e.paced()
	for k := range e.held {
		e.g.Send(k, false)
		delete(e.held, k)
	}
}

func slotKey(n int) Key { return Key(fmt.Sprint(n)) }

// --- глаза ---

// wideShot — снимок всего окна, который сделал сбор токенов.
type wideShot struct {
	img *image.RGBA
	at  time.Time
}

const wideFresh = 250 * time.Millisecond

func (e *Engine) wideNow() *image.RGBA {
	if w := e.whole.Load(); w != nil && e.g.Now().Sub(w.at) < wideFresh {
		return w.img
	}
	return nil
}

// glimpse — кусок окна. Снимать экран для Windows дорого, поэтому, если на поле только что снято всё окно, кусок берётся оттуда.
// Подходит только для того, что может опоздать на четверть секунды.
func (e *Engine) glimpse(r image.Rectangle) (*image.RGBA, error) {
	if w := e.wideNow(); w != nil && !r.Empty() && r.In(w.Rect) {
		return w.SubImage(r).(*image.RGBA), nil
	}
	return e.g.Capture(r)
}

func (e *Engine) look() (float64, bool) {
	size, ok := e.g.Window()
	if !ok || size.X < 400 || size.Y < 300 {
		return 0, false
	}
	img, err := e.glimpse(bagStrip(size))
	if err != nil {
		return 0, false
	}
	e.mu.Lock()
	bar, ok := e.eye.see(img, size)
	proven, rect, running := e.eye.proven, e.eye.rect, e.st.Mode == "run"
	e.mu.Unlock()
	if proven && running {
		e.count(rect)
	}
	now := e.g.Now()
	switch {
	case bar.read:
		if e.readAt, e.blind = now, (time.Time{}); bar.have != e.have {
			e.have, e.textAt = bar.have, now
		}
		e.fits = bar.room
	case proven && e.blind.IsZero(): // цифры закрыло на мгновение, цвету в это время не верим
		e.blind, ok = now, false
	case proven && now.Sub(e.blind) < 5*time.Second:
		ok = false
	case ok: // число не читается, тогда хотя бы видно, что цифры меняются
		if t := digits(img, bar.rect); differ(t, e.text) > 4 {
			e.text, e.textAt = t, now
		}
	}
	e.set(func(s *State) {
		if ok {
			s.Bag = bar.fill
		} else {
			s.Bag = -1
		}
	})
	return bar.fill, ok
}

// --- шаги ---

func (e *Engine) ready() error {
	size, ok := e.g.Window()
	if !ok {
		if g, ok := e.g.(interface{ Running() bool }); ok && g.Running() {
			return errors.New("Roblox запущен, но его окна не вижу. Дождись, пока игра загрузится, и нажми старт ещё раз")
		}
		return errors.New("не нашёл окно Roblox. Открой Bee Swarm и нажми старт ещё раз")
	}
	if size.X < 400 || size.Y < 300 {
		return errors.New("окно Roblox свёрнуто или слишком маленькое")
	}
	e.g.Focus()
	for i := 0; !e.g.Focused(); i++ {
		if i == 0 {
			e.say("Кликни по окну Roblox")
			e.phase("wait")
			defer e.phase("macro")
		}
		if i > 60 {
			return errors.New("окно Roblox так и не вышло вперёд")
		}
		if err := e.sleep(500 * time.Millisecond); err != nil {
			return err
		}
	}
	return e.roomy()
}

// window — размер окна игры в настоящих точках экрана. Сам макрос меряет игру иначе, см. fit.go.
func (e *Engine) window() (image.Point, bool) {
	size, ok := e.g.Window()
	if g, on := e.g.(interface{ Screen() (image.Point, int) }); ok && on {
		size, _ = g.Screen()
	}
	return size, ok
}

// pushedOff: сразу после ресета персонажа могли столкнуть с места, и подсказки улья уже не видно. Ищет её в паре шагов вокруг
// и останавливается на r левее и на r впереди от места, где начал.
func (e *Engine) pushedOff(p *prowl, r float64) (bool, error) {
	for _, s := range []struct {
		k     Key
		studs float64
	}{{KeyA, r}, {KeyS, r}, {KeyD, 2 * r}, {KeyW, 2 * r}, {KeyA, 2 * r}} {
		if ok, err := p.step(e, s.k, s.studs); ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}

// prowl — поиск шагами. Шаг выходит то длиннее, то короче, чем надо, и следующий в ту же сторону это исправляет.
type prowl struct{ at, to spotXY }

func (p *prowl) step(e *Engine, k Key, studs float64) (bool, error) {
	dx, dy := way([]Key{k})
	p.to = p.to.add(spotXY{dx, dy}.times(studs))
	left := p.to.sub(p.at)
	ok, went, err := e.stepTo(k, left.x*dx+left.y*dy)
	p.at = p.at.add(spotXY{dx, dy}.times(went))
	return ok, err
}

// reset возвращает персонажа к улью через меню Roblox и ставит камеру в одно и то же положение.
func (e *Engine) reset(cfg Config) error {
	e.releaseAll()
	e.stage(0)
	e.set(func(s *State) { s.Homing = true })
	defer e.set(func(s *State) { s.Homing = false })
	e.yaw = 0 // после ресета игра ставит камеру ровно
	clear(e.sureEdge)
	e.set(func(s *State) {
		s.Move, s.stoodAt = "Жду, пока персонаж появится у улья", time.Time{}
	})
	if err := e.respawn(cfg); err != nil {
		return err
	}
	found := e.want("hint")
	defer found()
	slow, cleared := 0, 0                                 // сколько раз уже нажимал ресет медленнее и сколько окон закрыл
	for i := 0; e.hint() == noHint && !e.trading(); i++ { // у улья вверху синяя подсказка или красная, если он уже делает мёд
		clear := e.dismiss
		if i%4 == 3 && cleared < 5 { // остальные окна редкие, а искать их дольше
			clear = e.clearWay
		}
		if closed, err := clear(); err != nil {
			return err
		} else if closed {
			cleared++
			continue
		}
		if i == 12 {
			// подсказку с пыльцой в рюкзаке раньше не удалось найти: тогда улей проверится по тому, убывает ли пыльца
			if v, ok := e.look(); ok && v >= 0.01 && !e.hintFull {
				break
			}
			if near, err := e.pushedOff(&prowl{}, 5); err != nil {
				return err
			} else if near {
				break
			}
			// Может быть, ресета и не было. Сначала всё-таки ищет улей рядом: если с него столкнули, ещё один ресет стоил бы всей пыльцы
			if slow == 2 || e.slowTried {
				if slow > 0 { // медленно тоже не вышло, дело в другом
					e.slowTried, e.slowMenu = true, false
				}
				return errHome
			}
			slow++ // дважды, потому что Esc мог и закрыть меню, которое открылось с опозданием
			e.slowMenu = true
			e.say("Ресет не сработал, нажимаю ещё раз медленнее")
			if err := e.respawn(cfg); err != nil {
				return err
			}
			i = -1
			continue
		}
		if err := e.sleep(500 * time.Millisecond); err != nil {
			return err
		}
	}
	found()
	if slow > 0 && e.slowMenu {
		e.mishap("errand", true, fmt.Sprintf("Ресет сработал с %d-го раза, нажал медленнее. %s", slow+1, e.gait()))
	}
	return e.settle()
}

// respawn — сам ресет: меню Roblox и ожидание, пока персонаж появится.
//
// На медленном компьютере меню открывается не сразу, и R с Enter до него не доходят: персонаж остаётся, где стоял, и камера не
// выравнивается. Видно это у своего улья: при настоящем ресете подсказка на время пропадает. Тогда макрос нажимает ещё раз, медленнее.
func (e *Engine) respawn(cfg Config) error {
	e.rising = true
	defer func() { e.rising = false }()
	for again := false; ; again = true {
		was := e.hiveHint() != noHint
		e.forgetSwing()
		gap := 350 * time.Millisecond
		if e.slowMenu {
			gap = 900 * time.Millisecond
		}
		for _, k := range []Key{KeyEsc, KeyR, KeyEnter} {
			if err := e.tap(k); err != nil {
				return err
			}
			if err := e.sleep(gap); err != nil {
				return err
			}
		}
		e.blinked = false
		if err := e.comeBack(was, time.Duration(cfg.Respawn)*time.Second); err != nil {
			return err
		}
		if !was || e.blinked || e.noBlink {
			if again && was {
				e.mishap("errand", true, "Ресет не сработал с первого раза, нажал медленнее. "+e.gait())
			}
			return nil
		}
		if again { // и медленно не пропала: значит, у этого человека по подсказке не понять
			e.noBlink, e.slowMenu = true, false
			e.mishap("errand", false, "Подсказка улья не пропадает при ресете. "+e.gait())
			return nil
		}
		e.slowMenu = true
		e.say("Ресет не сработал, нажимаю ещё раз медленнее")
	}
}

// settle: персонаж только что появился у улья после ресета. Ставит камеру и открывает меню со скоростью.
func (e *Engine) settle() error {
	e.atHive()
	e.mouse.calm = true
	err := e.camera()
	if e.mouse.calm = false; err != nil {
		return err
	}
	return e.steady(true)
}

// steady проверяет камеру, которая уже отъехала. straight значит, что это после ресета и она стоит ровно: такую землю макрос
// запоминает, чтобы после гибели сверить по ней камеру.
func (e *Engine) steady(straight bool) error {
	if !straight {
		if _, _, err := e.square(); err != nil {
			return err
		}
	}
	if err := e.faceHive(); err != nil {
		return err
	}
	if straight {
		if s, h := e.signNow(); h != noHint && !e.trading() { // у улья может стоять гость, и надпись тогда не про улей
			e.learnSign(s)
			e.pad = e.groundNow(camPitch).plate()
		}
	}
	return e.openStats()
}

var errHome = errors.New("после ресета не вижу подсказку у улья. Займи улей и попробуй ещё раз")

// home: стоит ли персонаж у своего улья. Подсказка обмена с другим игроком не считается.
func (e *Engine) home() bool {
	size, ok := e.g.Window()
	if !ok {
		return false
	}
	img, err := e.g.Capture(hintArea(size))
	return err == nil && hasHint(img) && !isTrade(img)
}

// camera: отдалить до упора, наклонить до упора и вернуть на одну и ту же высоту, см. level.go.
// По сторонам не крутит: после ресета игра сама ставит камеру ровно напротив улья.
func (e *Engine) camera() error { return e.cameraAt(0) }

// cameraAt отдаляет камеру и ставит обычный наклон. side — насколько держать мышь правее середины окна, в долях ширины:
// над окном, которое открылось в игре, колесо не работает.
func (e *Engine) cameraAt(side float64) error {
	if !e.g.Focused() {
		return errFocus
	}
	e.g.CenterMouse()
	if size, ok := e.g.Window(); ok && side != 0 {
		e.g.Point(image.Pt(int(float64(size.X)*(.5+side)), size.Y/2))
	}
	for i := 0; i < 25; i++ {
		e.g.Wheel(-1)
		if err := e.sleep(15 * time.Millisecond); err != nil {
			return err
		}
	}
	defer func() { e.vigil.last = nil }() // теперь та же земля выглядит иначе
	return e.incline()
}

// play повторяет дорогу. Время шагов подгоняется под скорость: если Haste сейчас не такой, как был при записи,
// шаг становится короче или длиннее, а пройденный путь остаётся тем же.
func (e *Engine) play(r *Route) error { return e.playFrom(r, 0) }

// playFrom — то же с середины дороги: персонаж уже стоит там, где он был на отметке start, и камера повёрнута как там.
func (e *Engine) playFrom(r *Route, start float64) error {
	defer func() { e.early, e.aloft = 0, false; e.sees("") }()
	defer e.releaseAll()
	air := flights(r.Events)
	pos, last := start, e.g.Now() // где мы в записи, мс
	base := e.Config().Speed
	e.pace()
	e.setOut(r)
	walls, _ := e.roadKnown(r)
	e.trail.start(r, base, walls)
	e.box.follow(r)
	if !r.bare {
		e.onRoad(r)
	}
	around := e.skirtsNow(r, walls)
	press, early := e.mended(r, walls, base)
	defer e.trail.stop()
	eyes, leg := e.feeler(), 0 // leg — последнее нажатие ходьбы
	dodges, stretched := 0, -1
	skirted := start       // досюда обошёл зону: повороты до этого места уже позади
	repaid := start - 1000 // где последний раз вернул потерянное, пока кто-то стоял на дороге
	keysAt := last         // с какого времени нажаты нынешние клавиши
	track, hops, backs := e.tracker(r, base, walls), 0, 0
	e.passed[len(e.passed)-1].track = track
	e.walked = track
	var glide glider
	var again []Key // отпущенные, пока возвращался: какие из них ещё нужны, станет ясно после следующего нажатия
	e.cut = cutAt{r: r, ms: start, went: e.went}
	to := func(ms int) error {
		for {
			e.aloft = flying(air, pos)
			e.vigil.flies(flying(air, pos) || r.Name != "" && float64(r.Ms)-pos < deadFar)
			now := e.g.Now()
			if !flying(air, pos) && (!e.g.Focused() || e.swayed() || e.pausing()) {
				if err := e.away(); err != nil {
					return err
				}
				now = e.g.Now()
				last, keysAt = now, now
				eyes.reset()
				track.moved(now)
			}
			rate := 1.0
			if e.walking() && !flying(air, pos) {
				rate = e.speed / paceAt(r.Haste, pos, base)
				pos += e.lateBy(keysAt) / paceAt(r.Haste, pos, base) * 1000
			} else {
				e.lates = nil
			}
			pos += now.Sub(last).Seconds() * 1000 * rate
			last = now
			e.cut.ms, e.cut.went = pos, e.went
			e.trail.move(now, pos, rate)
			e.box.mark(now, pos, leg, eyes.still, e.speed)
			for len(around) > 0 && pos >= around[0].from { // впереди зона, куда не ходить
				s := around[0]
				around = around[1:]
				if pos > s.to || eyes.still > 0 {
					continue
				}
				var err error
				if pos, err = e.skirt(r, walls, s, pos); err != nil {
					return err
				}
				skirted = pos
				eyes.reset()
				last = e.g.Now()
				keysAt = last
			}
			if i := slices.IndexFunc(early, func(s ahead) bool { return s.Leg == leg && pos >= s.from }); i >= 0 {
				s := early[i]
				early = slices.Delete(early, i, i+1)
				if pos < float64(s.Ms) && eyes.still == 0 {
					var err error
					if pos, err = e.dodgeEarly(r, walls, s, pos, base); err != nil {
						return err
					}
					eyes.reset()
					track.moved(e.g.Now())
					last = e.g.Now()
					keysAt = last
				}
			}
			left := (float64(ms) - pos) / rate
			// похоже, застрял у самого поворота: сначала разобраться, потом поворачивать
			if e.early = 0; eyes.still > 0 && !flying(air, pos) {
				e.early = track.early(r, leg, eyes.since)
			}
			if leg != stretched {
				stretched, e.stretch = leg, 0
			}
			hold := left <= 35 && eyes.still > 0 && !eyes.mute && !flying(air, pos) && (e.alien(r, leg, eyes.since) || e.unsure(r, leg, eyes.since))
			if hold {
				pos, left = min(pos, float64(ms)), 20
			} else if left < .3 && !flying(air, pos) && e.short(r, leg, float64(ms), eyes) {
				e.stretch += max(0, pos-float64(ms)) / 1000 * paceAt(r.Haste, pos, base)
				pos, left, hold = float64(ms), 20, true
			} else if left < .3 { // остаток учтётся в следующем шаге
				over := -left * rate / 1000 * paceAt(r.Haste, pos, base)
				if over < overWalk || float64(ms) < skirted || eyes.still > 0 || flying(air, min(pos, float64(ms))) || lastPush(r, leg) || e.g.Now().Sub(e.jumped) < time.Second || slices.ContainsFunc(walls, func(w Wall) bool { return w.Leg == leg }) {
					return nil
				}
				keys := e.walkKeys(func(k Key) bool { return e.held[k] })
				if len(keys) == 0 {
					return nil
				}
				// компьютер запнулся, и клавиши были нажаты дольше, чем надо: вернуться, иначе дорога дальше пойдёт со сдвигом
				for _, k := range keys {
					e.press(k, false)
				}
				dx, dy := way(keys)
				if _, err := e.goBy(spotXY{-dx * over, -dy * over}); err != nil {
					return err
				}
				again = keys
				eyes.reset()
				track.moved(e.g.Now())
				pos, last, keysAt = float64(ms), e.g.Now(), e.g.Now()
				return nil
			}
			still := 0
			if (left > 35+2000*eyes.cost.Seconds() || hold) && !flying(air, pos) {
				still = eyes.feel(e.walkKeys(func(k Key) bool { return e.held[k] }), pos)
			}
			if lost := eyes.lost; lost > 0 {
				eyes.lost = 0
				this := func(w Wall) bool { return w == Wall{leg, int(eyes.since)} } // стенки тут нет, раз пошёл дальше
				road := &e.passed[len(e.passed)-1]
				real := slices.DeleteFunc(slices.Clone(walls), this)
				if lost*paceAt(r.Haste, pos, base)/1000 > 1.5 && eyes.since > repaid+500 && !expected(real, leg, eyes.since) {
					repaid = eyes.since // одно и то же место второй раз не проходит
					road.walls, walls = slices.DeleteFunc(road.walls, this), real
					pos = max(pos-lost, eyes.since) // пока стоял, запись шла дальше
					track.moved(e.g.Now())
					continue
				}
			}
			if eyes.last != nil {
				track.halted = still > 0
				track.see(eyes.last, eyes.at, eyes.mark)
				if studs := track.owes(); studs > 0 && still == 0 && !flying(air, pos) {
					// игра тормозит, а запись шла дальше: этот кусок надо пройти ещё раз
					was := pos
					pos = max(pos-studs/paceAt(r.Haste, pos, base)*1000, float64(r.Events[leg].Ms))
					track.again(was - pos)
				}
			}
			if still == 0 && !flying(air, pos) {
				was, turned := pos, e.g.Now()
				var err error
				if pos, err = e.steer(track, r, walls, leg, pos, float64(ms), base); err != nil {
					return err
				}
				if pos != was || track.after.After(turned) || track.after.Equal(turned) {
					eyes.reset()
				}
				if track.after.After(turned) { // пока сходил вбок, прошло время
					last, keysAt = e.g.Now(), e.g.Now()
				}
				if pos != was {
					continue
				}
			}
			if still == feelTouch {
				road := &e.passed[len(e.passed)-1]
				road.walls = append(road.walls, Wall{leg, int(eyes.since)})
				walls = append(walls, Wall{leg, int(eyes.since)})
				e.trail.touch(r, base, walls)
			}
			if eyes.skid.n > 0 || eyes.skid.over {
				if moved, err := e.sliding(r, walls, eyes, leg, &pos, base, left); err != nil {
					return err
				} else if moved {
					eyes.reset()
					track.moved(e.g.Now())
					last = e.g.Now()
					keysAt = last
					continue
				}
			}
			if still > 0 {
				e.early = track.early(r, leg, eyes.since)
			}
			if still >= feelStill || still == feelStill-1 && e.snag(r, leg, eyes.since).Cure != "" {
				if at := cannonAt(r); pos < at && e.home() { // упёрся, а подсказка пушки уже видна: идти больше некуда
					return errHop{place{r: r, m: mark{ms: at - 1, yaw: track.yawAt(at - 1)}}}
				}
				if e.queued(r, leg, eyes.since) {
					through, err := e.queue(r, leg, &pos, eyes.since, base)
					if err != nil {
						return err
					}
					eyes.reset()
					eyes.mute = !through
					track.moved(e.g.Now())
					last = e.g.Now()
					keysAt = last
					if through {
						continue
					}
				}
				eyes.mute = true
				was, pushed := pos, e.walkKeys(func(k Key) bool { return e.held[k] })
				var err error
				if pos, err = e.blocked(r, leg, eyes.since, pos, base); errors.Is(err, errStuck) && track.known() {
					if p := e.groundNow(camPitch).plate(); p != nil { // пока искал обход, ушёл в сторону: прошлые снимки не годятся
						track.last, track.before, track.lastPos = p, p, [2]float64{was, was}
					}
					if h, ok := e.elsewhere(track, r, was); ok {
						return h
					}
					e.pushed = pushed
					return err
				} else if errors.Is(err, errStuck) {
					e.pushed = pushed
					return err
				} else if err != nil {
					return err
				}
				if pos != was { // обошёл: здесь была не стенка, и дальше на этом отрезке можно и сверяться с землёй, и возвращаться
					walls = slices.DeleteFunc(slices.Clone(walls), func(w Wall) bool { return w.Leg == leg && float64(w.Ms) <= was })
				}
				if pos != was && dodges < 6 { // дальше на этом отрезке может быть ещё одно
					eyes.mute = false
					dodges++
				}
				eyes.reset()
				track.moved(e.g.Now())
				last = e.g.Now()
				keysAt = last                       // пока обходил, путь считался иначе
				if pos == was && lastPush(r, leg) { // персонаж уже упёрся туда, куда надо
					pos = float64(ms)
					return nil
				}
				continue
			}
			if left > idleRest && !flying(air, pos) {
				if quiet, err := e.quiet(); err != nil {
					return err
				} else if quiet { // человек при записи просто стоял
					pos, last = float64(ms), e.g.Now()
					return nil
				}
			}
			if left > 35 {
				if !flying(air, pos) { // в полёте скорость не нужна, а лишний снимок может задержать парашют
					e.pace()
				}
				left = min(left-5, 30)
			}
			if err := e.sleep(time.Duration(left * float64(time.Millisecond))); err != nil {
				e.cut.ms = min(pos+e.g.Now().Sub(last).Seconds()*1000*rate, float64(ms))
				return err
			}
		}
	}
	// jump продолжает дорогу с отметки ms: нажимает то, что там было нажато, и говорит, какое событие следующее.
	jump := func(ms float64) (int, error) {
		i := 0
		down := map[Key]bool{}
		for ; i < len(r.Events) && float64(r.Events[i].Ms) <= ms; i++ {
			if ev := r.Events[i]; isWalk(ev.Key) {
				down[ev.Key], leg = ev.Down, i
			}
		}
		for _, k := range e.walkKeys(func(k Key) bool { return down[k] }) {
			if err := e.press(k, true); err != nil {
				return i, err
			}
		}
		pos, last, keysAt = ms, e.g.Now(), e.g.Now()
		eyes.reset()
		eyes.mute = false
		track.moved(last)
		around = slices.DeleteFunc(around, func(s skirt) bool { return s.from < ms })
		return i, nil
	}
	// hop встаёт на место p и продолжает дорогу оттуда. i — событие, до которого дошли.
	hop := func(p place, i int) (int, error) {
		track.unsee()
		track.sureAt = p.m.ms
		e.releaseAll()
		if err := e.turn(p.m.yaw - turns(r.Events[:i])); err != nil {
			return 0, err
		}
		if _, err := e.goBy(p.at.times(-1)); err != nil {
			return 0, err
		}
		return jump(p.m.ms)
	}
	i := 0
	if start > 0 {
		var err error
		if i, err = jump(start); err != nil {
			return err
		}
	}
	for ; i <= len(r.Events); i++ {
		until := r.Ms
		if i < len(r.Events) {
			until = r.Events[i].Ms
		}
		err := to(until)
		if err == nil && i < len(r.Events) && !e.walking() && !flying(air, pos) { // стоял и подвис: следующий шаг от этого короче не станет
			pos = min(pos, max(float64(until), skirted))
		}
		if err == nil && i == len(r.Events) {
			if err := e.landing(&glide, r); err != nil {
				return err
			}
			err = e.align(track, r, float64(r.Ms), true)
		}
		if err != nil {
			var h errHop
			if !errors.As(err, &h) {
				return err
			}
			if track.behind(h.m.ms) {
				backs++
			}
			if hops++; hops > hopsAll || backs > hopsBack {
				return errStuck
			}
			n, err := hop(h.place, i)
			if err != nil {
				return err
			}
			i = n - 1
			continue
		}
		if i == len(r.Events) {
			break
		}
		ev := r.Events[i]
		if ev.Key == KeyWall {
			if err := e.lean(r.Events[:i], ev.Ms); err != nil {
				return err
			}
			last = e.g.Now() // дожим в стенку в дорогу не считается
			continue
		}
		if press > 0 && isWalk(ev.Key) && slices.ContainsFunc(walls, func(w Wall) bool { return w.Leg == leg }) && !lastPush(r, leg) && !flying(air, pos) && e.walking() {
			if err := e.sleep(press); err != nil { // дорога починена: у стенки дожимает дольше, чем в записи
				return err
			}
			last = e.g.Now()
		}
		cannon := ev.Key == KeyE && r.Name != "" && r.Hive == 0 && !r.Back && r.Cannon >= 0
		if cannon && ev.Down {
			if err := e.align(track, r, float64(ev.Ms), false); err != nil {
				return err
			}
			if h, ok := e.undershot(track, r, float64(ev.Ms)); ok && hops < hopsAll { // до пушки ещё не дошёл
				hops++
				n, err := hop(h, i)
				if err != nil {
					return err
				}
				i = n - 1
				continue
			}
			if err := e.findCannon(r, r.Events[:i]); err != nil {
				return err
			}
			last = e.g.Now()
		}
		if err := e.spaced(ev.Key); err != nil {
			return err
		}
		if flying(air, float64(ev.Ms)) && !e.g.Focused() { // без клавиш полёт уже не тот
			return errFocus
		}
		rest, was := e.rest, e.walkKeys(func(k Key) bool { return e.held[k] })
		if err := e.press(ev.Key, ev.Down); err != nil {
			return err
		}
		if e.rest != rest { // пришлось ждать, пока закроют другое окно
			last, keysAt = e.g.Now(), e.g.Now()
		}
		for _, k := range again {
			if k != ev.Key {
				if err := e.press(k, true); err != nil {
					return err
				}
			}
		}
		if len(again) > 0 {
			again, last, keysAt = nil, e.g.Now(), e.g.Now()
		}
		if cannon && ev.Down {
			glide.fired()
			pos, last = float64(ev.Ms), e.g.Now()
		} else if glide.fly {
			now := e.g.Now()
			pos, last = pos+now.Sub(last).Seconds()*1000, now
			pos += glide.did(r, i, pos-float64(ev.Ms), was, e.walkKeys(func(k Key) bool { return e.held[k] }))
		}
		if isWalk(ev.Key) {
			leg, keysAt = i, e.g.Now()
		}
		if cannon && !ev.Down && e.cannonSeen {
			still, err := e.stillHere()
			if err != nil {
				return err
			}
			if still { // пушка не сработала
				if err := e.tap(KeyE); err != nil {
					return err
				}
				last = e.g.Now()
			}
		}
	}
	e.cut.ms, e.cut.went = float64(r.Ms), e.went
	return nil
}

const idleRest = 250 // мс записи: такую паузу проще выждать

// quiet: ничего не нажато, и персонаж уже твёрдо стоит на земле, не летит и не падает.
func (e *Engine) quiet() (bool, error) {
	now := e.g.Now()
	if e.walking() || now.Before(e.jumped.Add(feelJump)) || now.Before(e.turnedAt.Add(feelTurn)) {
		return false, nil
	}
	old := e.groundNow(camPitch)
	if err := e.sleep(100 * time.Millisecond); err != nil {
		return false, err
	}
	img := e.groundNow(camPitch)
	return old != nil && img != nil && old.eye == img.eye && !old.frozen(img) && sameGround(old.dots(0, 0), img.dots(0, 0)) >= groundSame, nil
}

func (e *Engine) walking() bool {
	return e.held[KeyW] || e.held[KeyA] || e.held[KeyS] || e.held[KeyD]
}

// lean дожимает персонажа в стенку, которую человек отметил по дороге: здесь мелкие ошибки пути пропадают.
func (e *Engine) lean(before []Event, ms int) error {
	const more = 900 * time.Millisecond
	if !e.walking() {
		return e.hold(sides(before, ms-1500), more)
	}
	e.leaning(true)
	defer e.leaning(false)
	return e.sleep(more)
}

// toCorner ведёт от улья в угол у красной пушки. В угол персонаж всегда упирается одинаково,
// поэтому дальше дорога до поля одинакова для всех ульев.
func (e *Engine) toCorner(cfg Config) error {
	err := e.walkCorner(cfg)
	if errors.Is(err, errOff) {
		e.offs++
	}
	if errors.Is(err, errOff) || errors.Is(err, errStuck) {
		if saved, stop := e.rescue(cfg, false); stop != nil {
			return stop
		} else if saved {
			return nil
		}
	}
	return err
}

func (e *Engine) walkCorner(cfg Config) error {
	r, err := e.store.road(cfg.Hive)
	if err != nil {
		return err
	}
	e.stage(stOut)
	if err := e.play(r); err != nil {
		return err
	}
	if err := e.sleep(400 * time.Millisecond); err != nil { // персонаж должен остановиться
		return err
	}
	err = e.inCorner(r, sides(r.Events, 0))
	if err != nil && !errors.Is(err, errOff) {
		return err
	}
	// у улья персонаж каждый раз стоит чуть иначе, и до стенки, вдоль которой идёт к пушке, может не хватить пары шагов
	if e.likeness >= slotLike || e.likeness == 0 && err == nil && e.groundCorner() > 0 {
		return err
	}
	was, again := e.likeness, e.slipOut
	if err != nil { // это совсем не угол: могли толкнуть в нишу между столбами ульев, оттуда на пару шагов назад мало
		again = func() error { return e.alongHives(float64(max(6-r.Hive, 0))*hiveStep + 50) }
	}
	if err := again(); err != nil {
		return err
	}
	if err = e.inCorner(r, sides(r.Events, 0)); err == nil {
		e.settled(e.likeness)
		e.note(fmt.Sprintf("Встал в угол ровнее: было похоже на %.0f%%, стало на %.0f%%", was*100, e.likeness*100))
	}
	return err
}

// convert сдаёт пыльцу в улье. selling — E уже нажата и пыльца убывает.
func (e *Engine) convert(cfg Config, selling bool) (err error) {
	t0 := e.g.Now()
	defer func() { sec := int(e.g.Now().Sub(t0).Seconds()); e.set(func(s *State) { s.HiveSec += sec }) }()
	defer e.set(func(s *State) { s.Selling = false })
	e.act("Проверяю рюкзак")
	e.blind = time.Time{}
	v, ok := e.look()
	for i := 0; !ok && i < 14; i++ { // после появления полоску может что-то закрывать
		if err := e.sleep(500 * time.Millisecond); err != nil {
			return err
		}
		v, ok = e.look()
	}
	if !ok {
		return errBar
	}
	e.full = false
	written, h := e.signNow()
	e.hintFull = e.hintFull || v >= .01 && h == canSell
	e.keep("у улья.png")
	if e.blind.IsZero() && !e.readAt.IsZero() {
		e.note(fmt.Sprintf("У улья в рюкзаке %d, это %.1f%%", e.have, v*100))
	}
	farmed, full := e.farmed, e.wholeBalloon(cfg)
	e.farmed = false
	defer func() {
		if err == nil {
			e.income.sale(e.g.Now(), farmed)
		}
	}()
	if v < 0.01 { // нечего сдавать: лишние крохи останутся в рюкзаке до следующего раза
		// с поля можно прийти и пустым, если всё сразу стало мёдом, а у улья всё равно висит шар
		full = full && (farmed || cfg.Balloon == "timer")
		if !full && !selling {
			return nil
		}
		if !selling {
			if err := e.alone(); err != nil {
				return err
			}
			if err := e.tap(KeyE); err != nil {
				return err
			}
		}
		return e.finishHoney(&hiveWatch{}, t0, full)
	}
	e.set(func(s *State) { s.Selling = true })
	if full {
		e.foresee(cfg, atHive, "сдать шар")
	} else {
		e.foresee(cfg, atHive)
	}
	if e.blind.IsZero() && !e.readAt.IsZero() {
		e.say("Сдаю пыльцу: %d, это %.0f%% рюкзака", e.have, v*100)
	} else {
		e.say("Сдаю пыльцу: рюкзак полон на %.0f%%, число не читается", v*100)
	}
	// Большой рюкзак сдаётся долго и полоска почти стоит, зато цифры в ней меняются всё время.
	// Лишний раз E нажимать нельзя: второе нажатие останавливает сдачу.
	tries, moved, empty := 0, 0, time.Time{}
	hive := hiveWatch{}
	press := func() error {
		if err := e.alone(); err != nil {
			return err
		}
		tries++
		e.textAt = e.g.Now()
		return e.tap(KeyE)
	}
	if selling {
		tries, e.textAt = 1, e.g.Now()
	} else {
		if err := press(); err != nil {
			return err
		}
	}
	for {
		if err := e.sleep(500 * time.Millisecond); err != nil {
			return err
		}
		if d, err := e.awayFor(awayHive); err != nil {
			return err
		} else if d > 0 {
			hive.shift(d)
			empty = later(empty, d)
		}
		if left, err := e.leaveShop(); err != nil {
			return err
		} else if left {
			return errHive
		}
		e.watchHive(&hive)
		v, ok := e.look()
		now := e.g.Now()
		still := now.Sub(e.textAt)
		if ok && v < 0.01 {
			if empty.IsZero() {
				empty = now
			}
			left := time.Minute // остаток досдаётся
			if now.Sub(e.readAt) > time.Second {
				left = 15 * time.Second // число не прочиталось, ждать нечего
			} else if e.have == 0 {
				break
			}
			if still > 3*time.Second || now.Sub(empty) > left {
				break
			}
			continue
		}
		if still > 3*time.Second && moved < 3 && e.hintFull && e.hint() == noHint {
			if closed, err := e.dismiss(); err != nil {
				return err
			} else if closed {
				continue
			}
			moved++
			e.note("Пыльца не сдаётся, и подсказки улья не видно: похоже, столкнули с места. Ищу её рядом")
			var p prowl
			r := [3]float64{5, 12, 19}[moved-1] // кругами, каждый раз шире
			near, err := e.pushedOff(&p, r)
			for _, k := range []Key{KeyD, KeyS} {
				if near || err != nil {
					break
				}
				near, err = p.step(e, k, r)
			}
			if err != nil {
				return err
			}
			if near && e.hint() == canSell {
				tries = 0
				if err := press(); err != nil {
					return err
				}
			}
			continue
		}
		if still > 12*time.Second && (hive.hint != isSelling || still > 40*time.Second) {
			if tries >= 3 {
				return errHive
			}
			if err := press(); err != nil {
				return err
			}
		}
	}
	e.note(fmt.Sprintf("В рюкзаке ноль через %.0f с", e.g.Now().Sub(t0).Seconds()))
	if v >= .01 { // пыльцу приняли, значит, это точно свой улей
		e.learnSign(written)
	}
	return e.finishHoney(&hive, t0, full)
}

var errHive = errors.New("пыльца в улье не сдаётся")

// stale — сколько пыльца может не меняться, пока это не значит, что персонаж вышел с поля.
const stale = 15 * time.Second

// respawned: рюкзак вдруг стал меньше, как у улья, и видна подсказка. Значит, персонаж погиб и появился дома, а макрос ещё
// думает, что он на поле: по рисунку оттуда можно уйти куда угодно. Подсказку проверяет дважды, стоя на месте, и читает:
// такая же, но с другим текстом, бывает у горшка на поле.
func (e *Engine) respawned() (bool, error) {
	if e.hiveHint() == noHint {
		return false, nil
	}
	keys := e.walkKeys(func(k Key) bool { return e.held[k] })
	for _, k := range keys {
		e.press(k, false)
	}
	if err := e.sleep(120 * time.Millisecond); err != nil {
		return false, err
	}
	if e.hiveHint() != noHint {
		e.note("На поле видна подсказка улья: персонаж погиб и появился дома")
		e.missedDeath()
		return true, nil
	}
	for _, k := range keys {
		if err := e.press(k, true); err != nil {
			return false, err
		}
	}
	return false, nil
}

// byHive: рюкзак вдруг стал меньше, но подсказки улья не видно. Может быть, персонаж погиб, появился дома и уже отошёл от улья,
// а может быть, только шагнул за край поля. Делает небольшой круг и, если улья рядом нет, возвращается на место.
func (e *Engine) byHive() (bool, error) {
	from := e.g.Now()
	keys := e.walkKeys(func(k Key) bool { return e.held[k] })
	for _, k := range keys {
		e.press(k, false)
	}
	const r = 8
	var p prowl
	near, err := e.pushedOff(&p, r)
	for _, k := range []Key{KeyD, KeyS} {
		if near || err != nil {
			break
		}
		near, err = p.step(e, k, r)
	}
	if err != nil || near && e.hiveHint() != noHint { // у горшка на поле подсказка похожая
		return near, err
	}
	for _, k := range keys {
		if err := e.press(k, true); err != nil {
			return false, err
		}
	}
	e.rest += e.g.Now().Sub(from)
	return false, nil
}

// halt: персонаж на поле не сдвинулся с места, хотя клавиши нажаты.
func (e *Engine) halt() {
	now := e.g.Now()
	e.halts = append(slices.DeleteFunc(e.halts, func(t time.Time) bool { return now.Sub(t) > deadLong }), now)
}

// froze: недавно несколько секунд не мог сдвинуться ни в какую сторону. Так выглядят секунды от гибели до появления у улья.
func (e *Engine) froze() bool {
	now, n := e.g.Now(), 0
	if now.Sub(e.stoodAt) < 2*deadLong {
		return true
	}
	for _, t := range e.halts {
		n += btoi(now.Sub(t) <= deadLong)
	}
	return n >= 3
}

const (
	deadLong  = 9 * time.Second
	deadStill = 2500 * time.Millisecond
)

// carries: пыльца, которую он собрал, всё ещё при нём. Гибель и ресет опустошают рюкзак целиком, так было в журналах каждый
// раз. Значит, с полным рюкзаком персонаж точно жив, а лишний ресет стоил бы ему всей этой пыльцы. most — сколько её было.
func (e *Engine) carries(most int64) bool {
	return e.blind.IsZero() && e.g.Now().Sub(e.readAt) < 2*time.Second && e.have*2 >= most && most*20 >= e.fits && e.fits > 0
}

// farm ходит по полю, пока не наполнится рюкзак.
func (e *Engine) farm(cfg Config, field string) error {
	long := func(cfg Config) time.Duration {
		if e.examFor > 0 {
			return e.examFor
		}
		if m := e.questMinutes(cfg, field); m > 0 {
			return time.Duration(m) * time.Minute
		}
		return time.Duration(cfg.minutes(field)) * time.Minute
	}
	t0, most := e.g.Now(), long(cfg)
	e.rest = 0
	e.act("")
	in, why := e.leaving(cfg, 0, most, 0, false)
	e.set(func(s *State) {
		s.FieldSec, s.FieldMax, s.Leaving, s.LeaveIn, s.LeaveWhy = 0, int(most.Seconds()), false, int(in.Seconds()), why
	})
	defer e.set(func(s *State) { s.FieldSec, s.FieldMax, s.Leaving, s.Act = 0, 0, false, "Иду к ульям" })
	e.foresee(cfg, onField)
	var pace bagPace
	var foreseen time.Time
	defer func() { // по этому снимку видно, куда персонажа снесло за время фарма
		if e.g.Now().Sub(t0) > 20*time.Second {
			e.keep("конец фарма " + fileName(field) + ".png")
		}
	}()
	defer e.releaseAll()
	defer func() { sec := int(e.g.Now().Sub(t0).Seconds()); e.set(func(s *State) { s.FarmSec += sec }) }()
	if cfg.UseTool {
		e.g.CenterMouse()
		if err := e.press(MouseL, true); err != nil {
			return err
		}
	}
	lastLook, coverAt, full, seenAt := time.Time{}, time.Time{}, 0, e.g.Now()
	var honey hiveWatch
	e.textAt = e.g.Now()
	roomy, roomNow, same := int64(0), int64(0), 0 // самый большой рюкзак, который здесь видел
	gained := int64(0)                            // больше всего пыльцы в рюкзаке за это время
	worked, asked := false, false                 // пыльца на этом поле уже собиралась; у улья ли он, уже проверял
	alive := false                                // рюкзак стал меньше, а пыльца осталась: про это уже написал
	tick := func() (bool, error) {
		cfg := e.Config() // ползунок и минуты можно поменять, не дожидаясь следующего круга
		if m := long(cfg); m != most {
			most = m
			e.set(func(s *State) { s.FieldMax = int(most.Seconds()) })
		}
		was := e.rest
		if err := e.standBy(); err != nil {
			return false, err
		}
		if err := e.away(); err != nil {
			return false, err
		}
		now := e.g.Now()
		if d := e.rest - was; d > 0 {
			t0, seenAt = t0.Add(d), now
			pace = bagPace{}
			if back, err := e.respawned(); err != nil { // пока игра стояла, персонаж мог погибнуть
				return false, err
			} else if back {
				return false, errKnocked
			}
		}
		if now.Sub(t0) > most || e.examFor > 0 && worked && e.have*100 >= e.examBag*e.fits {
			e.say("Время на поле вышло")
			return true, nil
		}
		for i, s := range cfg.Slots {
			if s.On && now.Sub(e.slotAt[i]) >= time.Duration(s.Sec)*time.Second {
				e.slotAt[i] = now
				if err := e.tap(slotKey(i + 1)); err != nil {
					return false, err
				}
			}
		}
		if now.Sub(lastLook) < 400*time.Millisecond {
			return false, nil
		}
		lastLook = now
		e.knocked(deadLong)
		bag, bagOK := time.Duration(0), false
		if v := e.State().Bag; v >= 0 {
			bag, bagOK = pace.eta(now, v, min(float64(cfg.BagFull), 99.5)/100)
		}
		in, why := e.leaving(cfg, now.Sub(t0), most, bag, bagOK)
		e.set(func(s *State) { s.FieldSec, s.LeaveIn, s.LeaveWhy = int(now.Sub(t0).Seconds()), int(in.Seconds()), why })
		if now.Sub(foreseen) >= 2*time.Second {
			foreseen = now
			e.foresee(cfg, onField)
		}
		if in, ok := e.balloonIn(e.Config()); ok && in <= 0 && e.examFor == 0 && now.Sub(t0) > 45*time.Second {
			e.say("Пора сдать шар, иду к улью")
			return true, nil
		}
		if !e.g.Focused() {
			return false, errFocus
		}
		if cfg.UseTool && !e.g.Pressed(MouseL) { // человек кликнул и отпустил кнопку
			e.g.CenterMouse()
			e.g.Send(MouseL, true)
		}
		v, ok := e.look()
		if !ok {
			if now.Sub(seenAt) > 700*time.Millisecond && now.Sub(coverAt) > 3*time.Second { // рюкзака не видно, когда экран закрыло окно игры
				if coverAt = now; func() bool { _, ok := e.covering(); return ok }() {
					return false, e.stand("Экран закрыло окно игры, закрываю его", "Закрыл окно, фармлю дальше", func() error {
						_, err := e.dismiss()
						return err
					})
				}
			}
			if now.Sub(seenAt) > 25*time.Second {
				return false, errGone
			}
			return false, nil
		}
		seenAt = now
		if e.readAt.Equal(now) || now.Sub(e.readAt) < 50*time.Millisecond {
			gained = max(gained, e.have)
		}
		if same++; e.fits != roomNow { // одну неверно прочитанную цифру не считать
			roomNow, same = e.fits, 0
		}
		if same >= 3 {
			roomy = max(roomy, e.fits)
		}
		froze := e.froze()
		if froze && same >= 1 && e.fits*100 < roomy*85 { // у улья рюкзак меньше, чем на поле
			if back, err := e.respawned(); err != nil {
				return false, err
			} else if back {
				return false, errKnocked
			}
		}
		if v*100 >= min(float64(cfg.BagFull), 99.5) {
			full++
		} else {
			full = 0
		}
		// Рюкзак был не пустой, а теперь и он пуст, и места в нём столько, сколько у улья: персонаж погиб и только что появился.
		// Ресет не нужен, улей в паре шагов, а дорога домой с него и начнёт.
		if same >= 1 && e.blind.IsZero() && e.fits*10 < roomy*7 && gained*20 >= roomy && e.have*10 < gained {
			e.note(fmt.Sprintf("Рюкзак опустел, было %d: персонаж погиб", gained))
			e.missedDeath()
			return true, nil
		}
		if shrunk := e.fits*10 < roomy*7 && now.Sub(t0) > 5*time.Second; shrunk && (froze && same >= 2 || !asked && (full >= 3 || same >= 5)) {
			dead := froze
			if e.carries(gained) {
				dead = false // если погибнет потом, рюкзак опустеет, и проверка ещё понадобится
				if !alive {
					alive = true
					e.note("Рюкзак вмещает меньше, но пыльца на месте, значит, персонаж жив и просто вышел за край поля")
				}
			} else if !dead { // просто вышел за край поля или кончился бонус: проверить один раз за всё время на поле
				asked = true
				var err error
				if dead, err = e.byHive(); err != nil {
					return false, err
				}
			}
			if dead {
				e.full = full >= 3
				e.note(fmt.Sprintf("Рюкзак стал меньше, %d вместо %d: похоже, персонаж погиб", e.fits, roomy))
				e.missedDeath()
				return false, errKnocked
			}
		}
		enough := 3
		if e.fits*10 < roomy*7 && e.carries(gained) { // вышел за край поля на пару шагов: там рюкзак меньше, а вернётся, и место ещё будет
			enough = 20
		}
		if full >= enough {
			e.full = true
			e.say("Рюкзак полон на %.0f%%, пора домой: %d", v*100, e.have)
			return true, nil
		}
		// Когда пчёлы сразу переделывают всё в мёд, в рюкзаке всегда ноль, зато растёт число Honey.
		if e.watchHive(&honey); (honey.grew || e.textAt.Sub(t0) > time.Second) && now.Sub(t0) > 10*time.Second {
			worked = true
			e.prove("pollen")
			e.proven() // пыльца собирается, значит, дорога привела на поле
		}
		if honey.grew && now.Sub(honey.honeyAt) <= stale {
			return false, nil
		}
		if now.Sub(e.textAt) > stale { // замерло и то и другое, значит персонаж не на поле
			if worked && e.carries(gained) {
				e.say("Пыльца перестала прибавляться, но она при мне, значит, персонаж жив. Несу её домой")
				return true, nil
			}
			e.withered = e.faded(field, worked, gained, roomy, now.Sub(t0))
			if worked && now.Sub(t0) > time.Minute {
				return false, errKnocked
			}
			e.mishap("errand", false, e.withered)
			return false, errLost
		}
		return false, nil
	}
	look := tick
	tick = func() (bool, error) {
		done, err := look()
		if done {
			e.set(func(s *State) { s.Leaving = true })
		}
		return done, err
	}
	spot := e.onField(field)
	legs := cfg.legs(field)
	if e.canGather(cfg) || cfg.smart(field) || e.fenced(spot, legs) {
		return e.gather(cfg, field, tick)
	}
	eyes, run := e.feeler(), 0.0
	var offX, offY float64 // на сколько персонаж не дошёл из-за препятствий
	var at spotXY          // сколько прошёл от начала, для линии на земле
	defer e.trail.stop()
	whole, ended := cfg.natroStyle(field), false // рисунок Natro доводит до конца: их дороги домой начинаются оттуда
	for {
		if ended {
			return nil
		}
		for _, l := range legs {
			dx, dy := way(l.keys)
			back := 0.0
			if !cfg.natroStyle(field) { // рисунки Natro сами выравниваются об угол поля, им это нельзя
				back = min(l.studs, max(0, offX*dx+offY*dy)) // сюда он и так ближе, чем по рисунку
			}
			offX, offY = offX-dx*back, offY-dy*back
			if l.studs -= back; l.studs <= 0 {
				continue
			}
			for _, k := range l.keys {
				if err := e.press(k, true); err != nil {
					return err
				}
			}
			last, left := e.g.Now(), l.studs
			for left > 0 { // с Haste тот же отрезок проходится быстрее
				speed := e.pace()
				e.trail.farm(trailStepAt{last, at.x, at.y, dx * speed, dy * speed}, trailField{pitch: camPitch})
				if err := e.doze(min(time.Duration(left/speed*float64(time.Second))+time.Microsecond, 30*time.Millisecond)); err != nil {
					return err
				}
				now := e.g.Now()
				left -= now.Sub(last).Seconds() * speed
				run += now.Sub(last).Seconds() * speed
				at = spotXY{at.x + dx*speed*now.Sub(last).Seconds(), at.y + dy*speed*now.Sub(last).Seconds()}
				last = now
				if !cfg.natroStyle(field) && eyes.feel(l.keys, run) >= feelStill { // упёрся: дальше по рисунку, но помнит, сколько не дошёл
					e.halt()
					miss := run - eyes.since + left
					offX, offY = offX-dx*miss, offY-dy*miss
					e.bumped(spot, at.x-dx*(run-eyes.since), at.y-dy*(run-eyes.since), dx, dy)
					eyes.reset()
					break
				}
				if left <= 0 { // упёрся в самом конце отрезка
					eyes.now = true
					if eyes.feel(l.keys, run); eyes.still > 0 {
						offX, offY = offX-dx*(run-eyes.since), offY-dy*(run-eyes.since)
					}
					eyes.now = false
				}
				if whole && e.vigil.gone(e, deadPeek) && ended { // погиб, когда рюкзак почти наполнился: он уже у улья
					return nil
				}
				if ended {
					if err := e.away(); err != nil {
						return err
					}
				} else if done, err := tick(); err != nil || done && !whole {
					return err
				} else {
					ended = done
				}
				last = last.Add(e.rested())
			}
			for _, k := range l.keys {
				e.press(k, false)
			}
			if left <= 0 && eyes.still == 0 { // на слабом компьютере отрезок выходит длиннее, и рисунок уползает с поля
				extra := e.g.Now().Sub(last).Seconds() * e.speed
				at = at.add(spotXY{dx, dy}.times(extra))
				offX, offY = offX+dx*(extra-left), offY+dy*(extra-left)
			}
		}
	}
}

// --- главный круг ---

// plan — поля, по которым сейчас нужно ходить: выбранное или несколько по очереди.
func (e *Engine) plan(cfg Config) []*Route {
	if !cfg.Many {
		if r := e.fieldRoute(cfg.Field); r != nil {
			return []*Route{r}
		}
		return nil
	}
	var out []*Route
	for _, id := range cfg.Routes {
		if r, err := e.store.route(id); err == nil && r.Hive == 0 && !r.Back {
			out = append(out, r)
		}
	}
	return out
}

// Choose выбирает одно поле, на котором фармить.
func (e *Engine) Choose(field string) error {
	c := e.Config()
	c.Field, c.Many = field, false
	return e.SetConfig(c)
}

// Farm начинает фармить на поле, которое только что проверили.
func (e *Engine) Farm(field string) error {
	if r := e.fieldRoute(field); r != nil {
		c := e.Config()
		if c.Field = field; c.Many && !slices.Contains(c.Routes, r.ID) {
			c.Routes = append(c.Routes, r.ID)
		}
		if err := e.SetConfig(c); err != nil {
			return err
		}
	}
	return e.Start()
}

func (e *Engine) Start() error {
	cfg := e.Config()
	if _, err := e.store.road(cfg.Hive); err != nil {
		return err
	}
	if len(e.plan(cfg)) == 0 {
		if cfg.Many {
			return errors.New("сначала выбери поля, по которым ходить")
		}
		if cfg.Field == "" {
			return errors.New("сначала выбери поле")
		}
		return errors.New("сначала запиши путь до поля " + cfg.Field)
	}
	return e.begin("run", func() error {
		e.turns.on = true
		e.slotAt, e.from, e.noTurn = [7]time.Time{}, nil, false
		e.mu.Lock()
		if e.balloonAt.IsZero() {
			e.balloonAt = e.g.Now()
		}
		e.mu.Unlock()
		if err := e.ready(); err != nil {
			return err
		}
		e.checkBasics()
		badHive, badField, lost, badBar := 0, 0, 0, 0
		for n := 0; ; {
			cfg := e.Config()
			routes := e.plan(cfg) // поле можно поменять на ходу: макрос перейдёт на него со следующего круга
			if len(routes) == 0 {
				return errors.New("сначала запиши путь до поля " + cfg.Field)
			}
			r := routes[n%len(routes)]
			e.turns.n, e.turns.guest = n, false
			before := e.tally()
			queued := r
			err := e.circle(cfg, &r)
			if err != nil && !errors.Is(err, errStop) && !errors.Is(err, errFocus) {
				e.spill(err.Error())
			}
			e.report(r, before, err)
			if errors.Is(err, errOff) || errors.Is(err, errCannon) || errors.Is(err, errLost) || errors.Is(err, errStuck) {
				e.failed()
			}
			if errors.Is(err, errGone) { // полоска пропала уже на поле: либо пропала связь, либо её что-то закрыло, как и до поля
				back := e.cameBack(cfg, err)
				if back != nil && !errors.Is(back, errGone) {
					err = back
				} else if err = errBar; back == nil {
					badBar = 0
					continue
				}
			}
			if badField > 0 && badField%3 == 2 && (errors.Is(err, errCannon) || errors.Is(err, errStuck) || errors.Is(err, errLost)) && len(routes) > 1 {
				e.say("Дорога на %s не получается, иду на другое поле", r.Name)
				n++
			}
			switch {
			case errors.Is(err, errShut):
				if err := e.reopen(cfg); err != nil {
					return err
				}
				badHive = 0
			case err == nil:
				badHive, badField, lost, badBar, e.joins, e.respites, e.noFree = 0, 0, 0, 0, 0, 0, 0
				if r == queued { // поле по желанию квеста очередь не двигает
					n++
				}
				e.set(func(s *State) { s.Cycles++ })
			case errors.Is(err, errFocus):
				e.releaseAll()
				if lost++; lost > 10 {
					return errors.New("окно Roblox всё время теряется")
				}
				if err := e.comeForward(cfg); err != nil {
					return err
				}
			case errors.Is(err, errHive):
				if badHive++; badHive >= maxBad {
					return errors.New("пыльца в улье не сдаётся. Проверь, что персонаж появляется у своего улья")
				}
				e.keep("улей не принял.png")
				e.say("Улей не принял пыльцу, пробую ещё раз")
			case errors.Is(err, errHome):
				if badHive++; badHive >= maxBad || e.noFree >= freeTries {
					e.noFree = 0
					if err := e.anew(cfg, err); errors.Is(err, errFocus) || errors.Is(err, errMoved) {
						e.releaseAll()
						if err := e.comeForward(cfg); err != nil {
							return err
						}
					} else if errors.Is(err, errHome) { // игра не загрузилась: может, у неё самой перерыв или пропал интернет
						if err := e.respite(err); err != nil {
							return err
						}
						e.joins = 0
					} else if err != nil {
						return err
					}
					badHive = 0
					break
				}
				e.keep("после ресета.png")
				if badHive == 1 || badHive == maxBad-1 {
					e.mishap("nohome", false, e.scene())
				}
				if cfg.Rejoin {
					if err := e.regain(cfg, badHive > 1); errors.Is(err, errFocus) || errors.Is(err, errMoved) {
						e.releaseAll()
						if err := e.comeForward(cfg); err != nil {
							return err
						}
					} else if err != nil {
						return err
					}
				}
				e.say("Ресет не сработал, пробую ещё раз")
			case errors.Is(err, errOff):
				e.say("Пришёл не в тот угол, начинаю круг заново")
			case errors.Is(err, errBar): // полоску могло закрыть окно игры, и новый ресет его часто убирает
				if badBar++; badBar == 1 {
					e.keep("не вижу полоску.png")
					e.mishap("errand", false, fmt.Sprintf("Не вижу полоску Pollen. Мешающих настроек Roblox %d. %s", len(e.basics), e.scene()))
				}
				if badBar >= maxBlind {
					if err := e.respite(err); err != nil {
						return err
					}
					badBar = maxBlind - 2
					break
				}
				e.say("Не вижу полоску Pollen, пробую ещё раз")
			case errors.Is(err, errCannon):
				if badField++; badField >= maxBad {
					if err := e.respite(err); err != nil {
						return err
					}
					badField = maxBad - 2
					break
				}
				e.say("Пушку не нашёл, начинаю круг заново")
			case errors.Is(err, errStuck):
				if badField++; badField >= maxBad {
					if err := e.respite(err); err != nil {
						return err
					}
					badField = maxBad - 2
					break
				}
				e.say("Не смог обойти препятствие, начинаю круг заново")
			case errors.Is(err, errKnocked): // дорога ни при чём: раз пыльца собиралась, работать можно дальше
				badHive, badField, lost = 0, 0, 0
				e.mishap("death", false, e.withered)
				e.fieldDeath, e.knocks, e.withered = true, nil, ""
				e.keep("пыльца не прибавляется.png")
				e.say("Пыльца перестала прибавляться, похоже, персонаж погиб. Начинаю круг заново")
			case errors.Is(err, errAskew): // ресет поставит камеру ровно
				badHive, badField, lost = 0, 0, 0
				e.say("Не уверен, куда смотрит камера. Начинаю круг с ресета")
			case errors.Is(err, errLost):
				if badField++; badField >= maxBad {
					if err := e.respite(errors.New("пыльца на поле «" + r.Name + "» не прибавляется. Проверь путь кнопкой «Проверить»")); err != nil {
						return err
					}
					badField = maxBad - 2
					break
				}
				e.keep("пыльца не прибавляется.png")
				e.say("Пыльца не прибавляется, начинаю круг заново")
			default:
				if back := e.cameBack(cfg, err); back != nil {
					return back
				}
			}
		}
	})
}

// awaitGame ждёт, пока Roblox снова выйдет вперёд.
func (e *Engine) awaitGame() error {
	e.say("Впереди другое окно, жду Roblox")
	e.phase("wait")
	for !e.g.Focused() {
		if err := e.sleep(500 * time.Millisecond); err != nil {
			return err
		}
		if _, ok := e.g.Window(); !ok {
			return errShut
		}
	}
	e.phase("macro")
	return e.adapt()
}

const (
	respiteMost = 12 // это почти два часа. Если и тогда не вышло, нужен человек
	respiteLong = 10 * time.Minute
)

// respite: поле раз за разом не выходит. Если в этом запуске круги уже удавались, путь верный, а мешает что-то временное: моб, который
// убивает персонажа, или другой игрок. Тогда макрос ждёт и пробует снова, а не стоит до утра. Если не вышло ни разу, отдаёт ошибку.
func (e *Engine) respite(err error) error {
	if e.State().Cycles == 0 || e.respites >= respiteMost {
		return err
	}
	e.respites++
	wait := min(time.Duration(2*e.respites)*time.Minute, respiteLong)
	e.mishap("errand", false, "Передышка вместо остановки: "+err.Error())
	e.releaseAll()
	e.say("Не получается несколько кругов подряд, пробую снова через %d мин", int(wait.Minutes()))
	defer e.hitch("Жду и попробую снова")()
	return e.sleep(wait)
}

// maxBad — сколько неудачных кругов подряд терпеть. Макрос с каждым разом меняет то, что не помогло, поэтому попыток несколько.
const maxBad = 6

// maxBlind — сколько кругов подряд терпеть, что полоски Pollen не видно. Если её не видно с самого начала, человеку лучше узнать об этом скорее.
const maxBlind = 3

var (
	errLost    = errors.New("пыльца не прибавляется")
	errBar     = errors.New("не вижу полоску Pollen вверху экрана. Открой настройки и нажми «Проверить экран»")
	errKnocked = errors.New("пыльца перестала прибавляться")
	errGone    = errors.New("полоска Pollen пропала. Похоже, игра вылетела или открыто меню")
	errShut    = errors.New("окно Roblox закрылось")
)

// circle — один круг: домой с прошлого поля, пыльца, дела, новое поле. at — поле по очереди, квест может его поменять.
func (e *Engine) circle(cfg Config, at **Route) error {
	r := *at
	here, selling, from := false, false, e.from
	e.from, e.passed = nil, nil // после любой ошибки круг начнётся с ресета
	e.rescues = 0
	if from != nil {
		e.foresee(cfg, goingIn)
		e.set(func(s *State) { s.Field = from.Name }) // домой идём ещё с прошлого поля
		var err error
		walk := func() (bool, bool, error) { return e.natroHome(cfg, from.Name) }
		lost := func(place) (bool, bool, error) { return false, false, nil }
		if here, selling, err = e.guarded(walk, lost); errors.Is(err, errStuck) { // к улью вернёт ресет
			e.failed()
			e.spill("не обошёл препятствие по дороге домой")
			e.say("Не смог обойти препятствие по дороге домой")
			here, selling = false, false
		} else if err != nil {
			return err
		}
	}
	e.set(func(s *State) { s.Field = r.Name })
	if e.fieldDeath {
		e.fieldDeath = false
		here, selling = false, false // к улью вернёт ресет
	}
	e.vigil = vigil{}
	if !here {
		if e.full {
			e.mishap("nohome", false, e.gait())
			e.say("До улья не дошёл. Возвращаюсь ресетом, рюкзак при этом опустеет")
		} else {
			e.say("Возвращаюсь к улью")
		}
		if err := e.reset(cfg); err != nil {
			return err
		}
	}
	if moved, err := e.garland(cfg); err != nil {
		return err
	} else if moved {
		selling = false
	}
	if err := e.convert(cfg, selling); err != nil {
		return err
	}
	if err := e.doErrands(cfg); err != nil {
		return err
	}
	var wish *Route
	if wishField != nil {
		wish = wishField(e, cfg)
	}
	if wish == nil {
		wish = e.boostRoute(cfg)
	}
	if wish != nil && wish.Name != r.Name {
		r, *at = wish, wish
		e.turns.guest = true
	}
	e.set(func(s *State) { s.Field = r.Name }) // дела могли его сбросить
	e.foresee(cfg, goingOut)
	if err := e.natroOut(cfg, r.Name); err != nil {
		return err
	}
	if err := e.natroPlace(cfg, r.Name); err != nil {
		return err
	}
	e.say("Фармлю: %s", r.Name)
	e.vigil = vigil{on: true, field: true}
	if err := e.farm(cfg, r.Name); err != nil {
		if errors.Is(err, errLost) {
			if e.natroMiss == nil {
				e.natroMiss = map[string]int{}
			}
			e.natroMiss[r.Name]++
		}
		return err
	}
	if !e.natroSwap(cfg, r.Name) { // попал с пушки: промахи забыты
		delete(e.natroMiss, r.Name)
	}
	e.from, e.farmed = r, true
	return nil
}

// Try проходит одну дорогу без фарма, чтобы посмотреть, куда она приводит. Дорога домой проверяется вместе с дорогой туда.
func (e *Engine) Try(id string) error {
	r, err := e.store.route(id)
	if err != nil {
		return err
	}
	cfg := e.Config()
	if _, err := e.store.road(cfg.Hive); err != nil {
		return err
	}
	if r.Hive > 0 {
		return errNatro
	}
	return e.begin("try", func() error {
		if err := e.ready(); err != nil {
			return err
		}
		e.set(func(s *State) { s.Field, s.Hive = r.Name, r.Hive })
		e.say("Пробный проход: %s", r.Name)
		if err := e.reset(cfg); err != nil {
			return err
		}
		if err := e.natroOut(cfg, r.Name); err != nil {
			return err
		}
		if r.Back {
			cfg.Sprinkler = 0
			if err := e.natroPlace(cfg, r.Name); err != nil {
				return err
			}
			if here, _, err := e.natroHome(cfg, r.Name); err != nil {
				return err
			} else if !here {
				return errFar
			}
		}
		e.g.Beep(true)
		e.keep("куда привёл путь " + fileName(r.Name) + ".png")
		e.set(func(s *State) {
			s.Last, s.LastID, s.LastName, s.LastHive, s.LastBack, s.LastAt = "tried", r.ID, r.Name, r.Hive, r.Back, 0
		})
		e.say("Дошёл")
		return nil
	})
}

var errNatro = errors.New("дороги до всех полей уже есть, записывать ничего не нужно")

// --- запись маршрута ---

// Record записывает дорогу от угла до поля: до угла персонажа доводит сам макрос.
func (e *Engine) Record(name string) error {
	if natroOnly {
		return errNatro
	}
	name, err := fieldName(name)
	if err != nil {
		return err
	}
	if _, err := e.store.road(e.Config().Hive); err != nil {
		return err
	}
	return e.record(name, 0)
}

func fieldName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("напиши название поля")
	}
	if len([]rune(name)) > 40 {
		return "", errors.New("название слишком длинное")
	}
	return name, nil
}

var errShared = errors.New("дороги от улья до пушки и обратно общие для всех, записывать их не нужно. Они приходят сами")

// shared — человек пользуется общими дорогами между ульем и пушкой, а записывает только поля.
func (e *Engine) shared() bool { return e.chief != nil && !e.chief() }

// RecordRoad записывает дорогу от улья до угла.
func (e *Engine) RecordRoad(hive int) error {
	if natroOnly {
		return errNatro
	}
	if hive < 1 || hive > hives {
		return errors.New("ульев всего шесть")
	}
	if e.shared() { // улей всё равно запоминается: дорога от него придёт сама
		c := e.Config()
		c.Hive = hive
		if err := e.SetConfig(c); err != nil {
			return err
		}
		return errShared
	}
	return e.record(fmt.Sprintf("Улей %d", hive), hive)
}

func (e *Engine) record(name string, hive int) error {
	e.retry(func() error { return e.record(name, hive) })
	return e.begin("record", func() error {
		if hive > 0 { // улей с этого момента считается своим
			c := e.Config()
			c.Hive = hive
			if err := e.SetConfig(c); err != nil {
				return err
			}
		}
		if err := e.ready(); err != nil {
			return err
		}
		e.set(func(s *State) { s.Field, s.Hive = name, hive })
		if err := e.prepare(hive == 0); err != nil {
			return err
		}
		e.keep("вид при записи.png")
		e.g.Beep(true)
		if hive > 0 {
			e.say("Запись идёт. Упрись в угол у пушки и нажми F2")
		} else {
			e.say("Запись идёт. Дойди до середины поля и нажми F2")
		}
		e.set(func(s *State) { s.Phase, s.RecSec, s.Walls = "you", 0, 0 })
		got, err := e.capture(hive > 0)
		e.phase("macro")
		if err != nil {
			return err
		}
		e.keep("конец записи " + fileName(name) + ".png")
		if hive > 0 {
			got.Ms = press(got.Events, got.Ms)
		}
		r, err := e.saveRoad(name, hive, got)
		if err != nil {
			return err
		}
		e.set(func(s *State) {
			s.Rev++
			s.Last, s.LastID, s.LastName, s.LastHive, s.LastBack, s.LastAt = "recorded", r.ID, name, hive, false, 0
		})
		e.g.Beep(true)
		e.say("Дорога «%s» записана: %.1f с", name, float64(got.Ms)/1000)
		return nil
	})
}

// saveRoad сохраняет дорогу туда. Новая запись заменяет прежнюю и встаёт на её место в очереди полей.
func (e *Engine) saveRoad(name string, hive int, got take) (Route, error) {
	return e.keepRoad(Route{Name: name, Hive: hive, Ms: got.Ms, Events: got.Events, Haste: got.Haste, Cannon: got.Cannon, Walls: got.Walls, Watched: true, seen: got.marks})
}

func (e *Engine) keepRoad(r Route) (Route, error) {
	old, err := e.putRoad(&r)
	if err != nil || r.Hive > 0 {
		return r, err
	}
	c := e.Config()
	list, put := []string{}, false
	for _, id := range c.Routes {
		if !old[id] {
			list = append(list, id)
		} else if !put {
			list, put = append(list, r.ID), true
		}
	}
	if len(old) == 0 { // поле записано впервые, значит на нём и хотят фармить
		c.Field, list = r.Name, append(list, r.ID)
	}
	c.Routes = list
	return r, e.SetConfig(c)
}

// press продлевает последние шаги: персонаж дожимается в угол, и мелкая ошибка пути там пропадает.
func press(evs []Event, ms int) int {
	const more = 700
	last := 0
	for _, ev := range evs {
		if !ev.Down && isWalk(ev.Key) {
			last = max(last, ev.Ms)
		}
	}
	for i := range evs {
		if !evs[i].Down && isWalk(evs[i].Key) && evs[i].Ms >= last-300 {
			evs[i].Ms += more
		}
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].Ms < evs[j].Ms })
	return max(ms, last+more+200)
}

func isWalk(k Key) bool { return k == KeyW || k == KeyA || k == KeyS || k == KeyD }

var errMoved = errors.New("персонажа сдвинули")

// prepare делает ресет перед записью. Если человек в это время нажал ходьбу, начинает заново:
// иначе дорога записалась бы не от улья. corner — ещё и довести персонажа до угла.
func (e *Engine) prepare(corner bool) error {
	for try := 0; ; try++ {
		e.say("Делаю ресет и ставлю камеру")
		e.guard = true
		err := e.reset(e.Config())
		e.guard = false
		if err == nil && corner {
			err = e.toCorner(e.Config())
		}
		switch {
		case err == nil:
			return nil
		case errors.Is(err, errHome) && try < 2:
			e.say("Ресет не сработал, пробую ещё раз")
		case errors.Is(err, errMoved) && try < 5:
			e.say("Ты нажал клавишу ходьбы. Отпусти всё, начну заново")
			if err := e.sleep(2 * time.Second); err != nil {
				return err
			}
		case errors.Is(err, errFocus) && try < 5:
			e.releaseAll()
			if err := e.ready(); err != nil {
				return err
			}
		case errors.Is(err, errMoved):
			return errors.New("не получилось сделать ресет: кто-то всё время жмёт ходьбу")
		default:
			return err
		}
	}
}

func (e *Engine) Finish() { e.mu.Lock(); e.finish = true; e.mu.Unlock() }

func (e *Engine) finishing() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.finish }

// take — записанный кусок дороги.
type take struct {
	Events []Event
	Ms     int
	Haste  []Pace
	Cannon int
	Walls  []Wall
	marks  []mark // земля по дороге, см. recall.go
}

var errStayed = errors.New("ты никуда не пошёл, маршрут пустой")

// then — запись t и сразу за ней запись next, начатая с того же места.
func (t take) then(next take) take {
	for _, ev := range next.Events {
		ev.Ms += t.Ms
		t.Events = append(t.Events, ev)
	}
	for _, p := range next.Haste {
		p.Ms += t.Ms
		t.Haste = append(t.Haste, p)
	}
	for _, w := range next.Walls {
		t.Walls = append(t.Walls, Wall{w.Leg + len(t.Events) - len(next.Events), w.Ms + t.Ms})
	}
	t.Ms, t.marks = t.Ms+next.Ms, nil
	return t
}

// capture записывает нажатия человека. road — дорога в угол или к улью: камера и персонаж должны закончить её
// всегда одинаково, поэтому повороты и E на ней нельзя.
func (e *Engine) capture(road bool) (take, error) {
	e.mu.Lock()
	e.finish = false
	e.mu.Unlock()
	down := map[Key]bool{}
	for _, k := range recordKeys { // то, что зажато до начала, не считается
		down[k] = e.g.Pressed(k)
	}
	var evs []Event
	var haste []Pace
	cannon := 0
	var walls []Wall
	var marks []mark
	eyes, leg := e.feeler(), 0
	var start, turnAt, hasteAt, hintAt time.Time
	wall := e.g.Pressed(KeyF1)
	began, shown := e.g.Now(), -1
	for {
		if e.stopped() {
			return take{}, errStop
		}
		if !e.g.Focused() {
			// Roblox без фокуса отпускает клавиши, персонаж стоит: это время в маршрут не идёт
			away := e.g.Now()
			for _, k := range recordKeys {
				if pressedIn(evs, k) {
					evs = append(evs, Event{int(away.Sub(start).Milliseconds()), k, false})
				}
			}
			e.phase("wait")
			for !e.g.Focused() && !e.finishing() {
				if err := e.sleep(100 * time.Millisecond); err != nil {
					return take{}, err
				}
			}
			e.phase("you")
			start = start.Add(e.g.Now().Sub(away))
			for _, k := range recordKeys {
				down[k] = e.g.Pressed(k)
			}
			began = e.g.Now()
		}
		now := e.g.Now()
		if sec := int(now.Sub(began).Seconds()); sec != shown {
			shown = sec
			e.set(func(s *State) { s.RecSec = sec })
		}
		for _, k := range recordKeys {
			p := e.g.Pressed(k)
			if p == down[k] {
				continue
			}
			down[k] = p
			if !road && p && k == KeyE && cannon == 0 {
				if cannon = -1; now.Sub(hintAt) < 600*time.Millisecond || e.home() {
					cannon = 1
				}
			}
			if road && p && k == KeyE {
				return take{}, errors.New("здесь E не нажимай, просто дойди и жми F2. Запиши ещё раз")
			}
			if road && p && (k == KeyLeft || k == KeyRight) {
				return take{}, errors.New("здесь камеру не поворачивай, иди боком. Запиши ещё раз")
			}
			if len(evs) == 0 {
				if !p {
					continue
				}
				start = now.Add(-200 * time.Millisecond)
			}
			evs = append(evs, Event{int(now.Sub(start).Milliseconds()), k, p})
			switch {
			case isWalk(k):
				leg = len(evs) - 1
			case p && k == KeySpace:
				e.jumped = now
			case p && (k == KeyLeft || k == KeyRight):
				e.turnedAt = now
			}
		}
		if p := e.g.Pressed(KeyF1); p != wall {
			if wall = p; p && len(evs) > 0 {
				evs = append(evs, Event{int(now.Sub(start).Milliseconds()), KeyWall, true})
				e.set(func(s *State) { s.Walls++ })
			}
		}
		if now.Sub(hasteAt) > 200*time.Millisecond {
			hasteAt = now
			if !road && cannon == 0 && e.home() { // после E подсказка сразу пропадает, поэтому смотреть надо заранее
				hintAt = now
			}
			e.pace()
			if len(evs) > 0 && eyes.feel(e.walkKeys(func(k Key) bool { return down[k] }), float64(now.Sub(start).Milliseconds())) >= feelTouch {
				eyes.mute = true
				walls = append(walls, Wall{leg, int(eyes.since)})
			}
			if eyes.last != nil && len(evs) > 0 && (len(marks) == 0 || marks[len(marks)-1].ms < eyes.mark) {
				if p := eyes.last.plate(); p.many >= plateLeast {
					marks = append(marks, mark{ms: eyes.mark, yaw: turns(evs), p: p, good: 1}) // человек прошёл здесь сам
				}
			}
			if n := len(haste); n == 0 || haste[n-1].Haste != e.haste || haste[n-1].Speed > 0 && haste[n-1].Speed != e.speed {
				ms := 0
				if len(evs) > 0 {
					ms = int(now.Sub(start).Milliseconds())
				}
				p := Pace{Ms: ms, Haste: e.haste}
				if e.meter.base > 0 {
					p.Speed = e.speed
				}
				haste = append(haste, p)
			}
		}
		if e.g.Pressed(MouseR) || e.g.Pressed(KeyTurnL) || e.g.Pressed(KeyTurnR) {
			if turnAt.IsZero() {
				turnAt = now
			} else if now.Sub(turnAt) > 150*time.Millisecond {
				return take{}, errors.New("камеру повернули мышкой или стрелками, такой поворот не повторить. Поворачивай клавишами , и . (на русской раскладке Б и Ю) и запиши ещё раз")
			}
		} else {
			turnAt = time.Time{}
		}
		if e.finishing() {
			if len(evs) == 0 {
				return take{}, errStayed
			}
			ms := int(now.Sub(start).Milliseconds())
			for _, k := range recordKeys {
				if down[k] && pressedIn(evs, k) {
					evs = append(evs, Event{ms, k, false})
				}
			}
			if p := e.groundNow(camPitch).plate(); p != nil && p.many >= plateLeast { // человек стоит там, куда дорога ведёт
				marks = append(marks, mark{ms: float64(ms + 200), yaw: turns(evs), p: p, good: 1, end: true})
			}
			e.yaw += turns(evs)
			return take{evs, ms + 200, haste, cannon, walls, marks}, nil
		}
		if now.Sub(began) > 5*time.Minute {
			return take{}, errors.New("запись длиннее пяти минут")
		}
		e.g.Sleep(time.Millisecond)
	}
}

func pressedIn(evs []Event, k Key) bool {
	last := false
	for _, ev := range evs {
		if ev.Key == k {
			last = ev.Down
		}
	}
	return last
}

// --- проверка экрана ---

type Check struct {
	Found   bool    `json:"found"`
	W       int     `json:"w"`
	H       int     `json:"h"`
	Bag     float64 `json:"bag"`
	BagSeen bool    `json:"bagSeen"`
	Speed   float64 `json:"speed"` // Movespeed из открытого меню игры, уже без Haste, 0 — не видно
	Error   string  `json:"error"`
}

// Look снимает верх окна Roblox и рисует рамку там, где макрос видит рюкзак.
func (e *Engine) Look() Check {
	size, ok := e.g.Window()
	if !ok {
		return Check{Error: "Окно Roblox не найдено. Открой игру."}
	}
	c := Check{Found: true, W: size.X, H: size.Y}
	if size.X < 400 || size.Y < 300 {
		c.Error = "Окно Roblox свёрнуто или слишком маленькое."
		return c
	}
	if e.State().Mode == "idle" { // окно макроса не должно закрывать игру
		e.g.Focus()
		e.g.Sleep(400 * time.Millisecond)
		defer e.g.Beep(true)
	}
	if g, ok := e.g.(interface{ Screen() (image.Point, int) }); ok {
		real, pct := g.Screen()
		c.W, c.H = real.X, real.Y
		if c.Error = cramped(real, pct); c.Error != "" {
			return c
		}
	}
	img, err := e.g.Capture(image.Rectangle{Max: size})
	if err != nil {
		c.Error = "Не смог снять экран: " + err.Error()
		return c
	}
	strip := bagStrip(size)
	part := img.SubImage(strip).(*image.RGBA)
	e.mu.Lock()
	bar, ok := e.eye.see(part, size)
	e.mu.Unlock()
	if ok {
		c.Bag, c.BagSeen = bar.fill, true
		frame(img, bar.rect.Inset(-4))
	}
	c.Speed = bareSpeed(img, size)
	e.shot("проверка.png", img)
	return c
}

// Snap — снимок по кнопке на острове или F4: складывается в папку «снимки» и ничего не перезаписывает.
func (e *Engine) Snap() error {
	size, ok := e.g.Window()
	if !ok || size.X < 400 || size.Y < 300 {
		return errors.New("окно Roblox не найдено. Открой игру")
	}
	if e.State().Mode == "idle" && !e.g.Focused() {
		e.g.Focus()
		e.g.Sleep(400 * time.Millisecond)
	}
	img, err := e.g.Capture(image.Rectangle{Max: size})
	if err != nil {
		return fmt.Errorf("не смог снять экран: %w", err)
	}
	seen := "рюкзак не вижу"
	e.mu.Lock()
	bar, ok := e.eye.see(img.SubImage(bagStrip(size)).(*image.RGBA), size)
	e.mu.Unlock()
	if bar.read {
		seen = fmt.Sprintf("пыльцы %d, это %.0f%% рюкзака", bar.have, bar.fill*100)
	} else if ok {
		seen = fmt.Sprintf("рюкзак полон на %.0f%%, число не читается", bar.fill*100)
	}
	name := e.g.Now().Format("2006-01-02 15-04-05") + ".png"
	if err := e.shot(filepath.Join("снимки", name), img); err != nil {
		return fmt.Errorf("снимок не сохранился: %w", err)
	}
	e.g.Beep(true)
	e.set(func(s *State) { s.Error, s.Last, s.LastName = "", "snapped", seen })
	e.say("Снимок сохранён, %s", seen)
	return nil
}

func (e *Engine) shot(name string, img image.Image) error {
	p := filepath.Join(e.store.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.Create(p)
	if err != nil {
		return err
	}
	err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img)
	return errors.Join(err, f.Close())
}

// fileName убирает из названия поля знаки, которых не может быть в имени файла.
func fileName(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*.`, r) {
			return '_'
		}
		return r
	}, s)
}

// keep сохраняет весь вид игры: по этим снимкам видно, почему макрос не узнал место.
func (e *Engine) keep(name string) {
	if size, ok := e.g.Window(); ok {
		if img, err := e.g.Capture(image.Rectangle{Max: size}); err == nil {
			e.shot(name, img)
		}
	}
}

func frame(img *image.RGBA, r image.Rectangle) {
	r = r.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if x-r.Min.X < 3 || r.Max.X-x <= 3 || y-r.Min.Y < 3 || r.Max.Y-y <= 3 {
				i := img.PixOffset(x, y)
				copy(img.Pix[i:], []byte{255, 0, 200, 255})
			}
		}
	}
}
