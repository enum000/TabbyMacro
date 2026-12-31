package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type SlotTimer struct {
	On  bool `json:"on"`
	Sec int  `json:"sec"`
}

// FieldSet — свои настройки одного поля. Пустой рисунок и нулевой размер значат «как у всех».
type FieldSet struct {
	Pattern string `json:"pattern"`
	Size    int    `json:"size"`
	Reps    int    `json:"reps"` // повторы рисунка Natro, 0 — как задумано
	Loc     string `json:"loc"`  // где спринклер: «вверх влево», «середина»; пусто — как у Natro
	Dist    int    `json:"dist"` // как далеко от середины, 1..10
	Flip    int    `json:"flip"` // 1 — рисунок в другую сторону, -1 — в обычную, 0 — как у Natro
	Min     int    `json:"min"`  // сколько минут стоять здесь самое большее, 0 — как у всех
}

type Config struct {
	Lang       string              `json:"lang"`    // язык программы: ru или en, см. lang.go
	Greeted    bool                `json:"greeted"` // приветствие с выбором языка уже было
	Taught     bool                `json:"taught"`  // первая настройка пройдена, см. web/setup.js
	Field      string              `json:"field"`   // где фармить
	Many       bool                `json:"many"`    // фармить не одно поле, а несколько по очереди
	Routes     []string            `json:"routes"`  // поля для обхода по очереди, id маршрутов
	Hive       int                 `json:"hive"`    // номер улья: 6 у красной пушки, 0 — ещё не выбран
	Built      bool                `json:"built"`   // настройки уже для вложенных дорог, см. settle16
	OnFoot     bool                `json:"onFoot"`  // до всех полей пешком, без пушки
	BlueGun    bool                `json:"blueGun"` // домой с Pine Tree через синюю пушку, нужен включённый Shift Lock
	Pattern    string              `json:"pattern"` // natro — свой рисунок у каждого поля
	Size       int                 `json:"size"`    // 1..5, 0 — как у Natro
	PerField   map[string]FieldSet `json:"perField"`
	Speed      float64             `json:"speed"`     // скорость персонажа без Haste
	BagFull    int                 `json:"bagFull"`   // при скольких процентах идти в улей
	MaxMin     int                 `json:"maxMin"`    // сколько минут стоять на поле самое большее
	Sprinkler  int                 `json:"sprinkler"` // слот спринклера, 0 — не ставить
	SprCount   int                 `json:"sprCount"`
	UseTool    bool                `json:"useTool"`
	Dodge      bool                `json:"dodge"`      // обходить препятствия по дороге
	Share      bool                `json:"share"`      // рассказывать остальным, где застрял и что помогло
	Learn      string              `json:"learn"`      // собирать снимки для обучения: on, off, пусто — как задумано, см. gather.go
	SavePoints bool                `json:"savePoints"` // поправляться по земле на ходу, см. recall.go
	Trail      bool                `json:"trail"`      // рисовать маршрут поверх игры
	Discord    bool                `json:"discord"`    // показывать в профиле Discord, что делает макрос, см. presence.go
	Rejoin     bool                `json:"rejoin"`     // заходить в игру снова и занимать улей, если выкинуло, см. rejoin.go
	Update     bool                `json:"update"`     // ставить новые версии самому, см. update.go
	Balloon    string              `json:"balloon"`    // когда сдавать шар у улья: timer, always, never
	BalloonMin int                 `json:"balloonMin"` // раз во сколько минут
	Respawn    int                 `json:"respawn"`    // сколько секунд ждать появления у улья
	Slots      [7]SlotTimer        `json:"slots"`
	Tokens     bool                `json:"tokens"`     // собирать токены
	TokenCam   bool                `json:"tokenCam"`   // поворачивать камеру, чтобы увидеть закрытые
	TokenLevel map[string]int      `json:"tokenLevel"` // собирать ли токен, если человек поменял это, см. tokens.go
	Planters   PlanterSet          `json:"planters"`   // плантеры, см. planter.go
	Collect    CollectSet          `json:"collect"`    // сбор по таймеру, см. collect.go
	Quests     QuestSet            `json:"quests"`     // квесты, см. quest.go
	TokenOrder []string            `json:"tokenOrder"` // какой токен важнее: чем раньше в списке, тем важнее
}

func defaults() Config {
	c := Config{Built: true, Pattern: "natro", Size: 0, Speed: 28, BagFull: 95, MaxMin: 10, Sprinkler: 1, SprCount: 1, UseTool: true, Dodge: true, Share: true, Trail: true, Discord: true, Update: true, Rejoin: true, SavePoints: true, Balloon: "timer", BalloonMin: 10, Respawn: 8, Routes: []string{}, Tokens: true, TokenCam: true, Planters: planterDefaults(), Collect: collectDefaults(), Quests: questDefaults()}
	for i := range c.Slots {
		c.Slots[i].Sec = 60
	}
	return c
}

const bagLeast = 30 // меньше этого процента ползунок в меню не ставит

func clamp[T int | float64](v, lo, hi T) T { return max(lo, min(hi, v)) }

func (c *Config) fix() {
	c.Lang = langIn(*c)
	if _, ok := patterns[c.Pattern]; !ok {
		c.Pattern = "natro"
	}
	c.Hive = clamp(c.Hive, 0, hives)
	c.Size = clamp(c.Size, 0, 5)
	c.Speed = clamp(c.Speed, 10, 150)
	if c.BagFull < bagLeast { // пусто в файле или случайная клавиша: почти пустой рюкзак домой не носим
		c.BagFull = 95
	}
	c.BagFull = min(c.BagFull, 100)
	c.MaxMin = clamp(c.MaxMin, 1, 600)
	c.Sprinkler = clamp(c.Sprinkler, 0, 7)
	c.SprCount = clamp(c.SprCount, 1, 4)
	if c.Balloon != "always" && c.Balloon != "never" {
		c.Balloon = "timer"
	}
	if c.Learn != "on" && c.Learn != "off" {
		c.Learn = ""
	}
	c.BalloonMin = clamp(c.BalloonMin, 1, 600)
	c.Respawn = clamp(c.Respawn, 3, 60)
	for i := range c.Slots {
		c.Slots[i].Sec = clamp(c.Slots[i].Sec, 1, 86400)
	}
	for name, f := range c.PerField {
		if _, ok := patterns[f.Pattern]; !ok {
			f.Pattern = ""
		}
		f.Size = clamp(f.Size, 0, 5)
		f.Min = clamp(f.Min, 0, 600)
		f.Reps, f.Dist, f.Flip = clamp(f.Reps, 0, 9), clamp(f.Dist, 0, 10), clamp(f.Flip, -1, 1)
		if f.Loc != "середина" && !slices.Contains(natroLocs, f.Loc) {
			f.Loc = ""
		}
		if f == (FieldSet{}) {
			delete(c.PerField, name)
		} else {
			c.PerField[name] = f
		}
	}
	c.Planters.fix()
	c.Collect.fix()
	c.Quests.fix()
	c.TokenOrder, c.TokenLevel = fixTokens(c.TokenOrder, c.TokenLevel)
	if c.PerField == nil {
		c.PerField = map[string]FieldSet{}
	}
	if c.Routes == nil {
		c.Routes = []string{}
	}
}

// clone нужен, чтобы правка копии не меняла настройки, с которыми сейчас работает макрос.
func (c Config) clone() Config {
	c.Routes, c.PerField = append([]string{}, c.Routes...), maps.Clone(c.PerField)
	c.Collect = c.Collect.clone()
	c.TokenLevel, c.TokenOrder = maps.Clone(c.TokenLevel), slices.Clone(c.TokenOrder)
	c.Planters = c.Planters.clone()
	c.Quests = c.Quests.clone()
	return c
}

// tokenLevel — собирать ли токен: как выбрал человек или как задумано.
func (c Config) tokenLevel(id string) int {
	if v, ok := c.TokenLevel[id]; ok {
		return v
	}
	for _, k := range tokenKinds {
		if k.ID == id {
			return k.Level
		}
	}
	return tokNever
}

// natroLocs — где может стоять спринклер.
var natroLocs = []string{"", "вверх влево", "вверх", "вверх вправо", "влево", "вправо", "вниз влево", "вниз", "вниз вправо"}

// legs — рисунок для этого поля.
func (c Config) legs(field string) []leg {
	id := c.pattern(field)
	if _, ok := natroPatterns()[id]; !ok {
		return patterns[id].legs(c.size(field))
	}
	f := c.natroSet(field)
	corner := (field == "Pine Tree" && f.turn == -2 || field == "Pineapple") && strings.HasPrefix(f.loc, "вверх")
	if legs := natroLegs(id, natroSizes[c.size(field)], f.reps, f.turn, f.flip, corner); len(legs) > 0 {
		return legs
	}
	return patterns["stand"].legs(0) // Stationary в Natro просто стоит
}

func (c Config) natroStyle(field string) bool { _, ok := natroPatterns()[c.pattern(field)]; return ok }

// style — рисунок и размер словами, для журнала.
func (c Config) style(field string) string {
	id := c.pattern(field)
	return fmt.Sprintf("%s, размер %d", patterns[id].name, c.size(field))
}

func (c Config) pattern(field string) string {
	id := c.PerField[field].Pattern
	if id == "" {
		id = c.Pattern
	}
	if id == "natro" {
		if id = natroFields[field].pattern; id == "" {
			id = "snake"
		}
	}
	return id
}

func (c Config) size(field string) int {
	for _, n := range []int{c.PerField[field].Size, c.Size, natroFields[field].size} {
		if n > 0 {
			return n
		}
	}
	return 3
}

// Event — одно нажатие или отпускание клавиши в маршруте.
type Event struct {
	Ms   int  `json:"ms"`
	Key  Key  `json:"key"`
	Down bool `json:"down"`
}

const hives = 6

// Route — записанная дорога. Туда: от улья до угла у пушки (Hive — номер улья) и от угла до поля (Hive = 0).
// Back — обратно: от поля до угла у пушки (Hive = 0) и от угла к улью, см. walk.go.
type Route struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Hive   int       `json:"hive"`
	Made   time.Time `json:"made"`
	Ms     int       `json:"ms"`
	Events []Event   `json:"events"`
	Back   bool      `json:"back,omitempty"`
	Part   []Event   `json:"part,omitempty"` // обратно с поля: сначала в угол самого поля
	PartMs int       `json:"partMs,omitempty"`
	Turn   int       `json:"turn,omitempty"` // как камера повёрнута на поле

	Haste     []Pace `json:"haste,omitempty"` // какой Haste был во время записи
	PartHaste []Pace `json:"partHaste,omitempty"`
	From      string `json:"from,omitempty"`  // из каталога: номер пути и версия, «12-3»
	By        string `json:"by,omitempty"`    // кто её записал
	Walls     []Wall `json:"walls,omitempty"` // где человек во время записи упирался
	PartWalls []Wall `json:"partWalls,omitempty"`
	Watched   bool   `json:"watched,omitempty"` // при записи макрос следил за упорами
	PartSeen  bool   `json:"partSeen,omitempty"`
	seen      []mark // земля по дороге: только что записана и ещё не сохранена
	anywhere  bool   // начинается с любого места поля
	bare      bool   // проверка обхода: нужных стенок на ней нет, запоминать о ней нечего
	Cannon    int    `json:"cannon,omitempty"` // видел ли человек подсказку пушки, когда жал E: 1 да, -1 нет, 0 неизвестно
}

// Store хранит настройки и маршруты рядом с программой.
type Store struct{ dir string }

func (s Store) cfgPath() string  { return filepath.Join(s.dir, "настройки.json") }
func (s Store) routeDir() string { return filepath.Join(s.dir, "маршруты") }

func (s Store) routePath(id string) (string, error) {
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return "", fmt.Errorf("нет такого маршрута")
	}
	if p := filepath.Join(s.trialDir(), id+".json"); exists(p) {
		return p, nil
	}
	return filepath.Join(s.routeDir(), id+".json"), nil
}

func save(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (s Store) config() Config {
	c := defaults()
	if b, err := os.ReadFile(s.cfgPath()); err == nil {
		if json.Unmarshal(b, &c) != nil {
			os.Rename(s.cfgPath(), s.cfgPath()+".сломан")
			c = defaults()
		}
	}
	c.fix()
	if c.Field == "" && len(c.Routes) > 0 { // настройки от версий, где поле ещё не выбиралось
		if r, err := s.route(c.Routes[0]); err == nil {
			c.Field = r.Name
		}
	}
	return c
}

// natroMade — дороги Natro. Они вложены в программу, поэтому записывать ничего не нужно: здесь только их названия.
var natroMade = sync.OnceValue(func() (out []Route) {
	for i, f := range fieldNames {
		out = append(out, Route{ID: fmt.Sprint(9001 + i), Name: f, By: "Natro Team"}, Route{ID: fmt.Sprint(9101 + i), Name: f, Back: true, By: "Natro Team"})
	}
	for n := 1; n <= hives; n++ {
		name := fmt.Sprintf("Улей %d", n)
		out = append(out, Route{ID: fmt.Sprint(9200 + n), Name: name, Hive: n, By: "Natro Team"}, Route{ID: fmt.Sprint(9300 + n), Name: name, Hive: n, Back: true, By: "Natro Team"})
	}
	return out
})

func (s Store) route(id string) (*Route, error) {
	for _, r := range natroMade() {
		if r.ID == id {
			return &r, nil
		}
	}
	return nil, fmt.Errorf("маршрут не найден")
}

func (s Store) routes() []Route { return slices.Clone(natroMade()) }

// same: ведут ли дороги из одного места в одно и то же.
func (r Route) same(q Route) bool { return r.Name == q.Name && r.Hive == q.Hive && r.Back == q.Back }

// trialDir — дороги из каталога, пока их проверяют. Свои при этом остаются на месте.
func (s Store) trialDir() string { return filepath.Join(s.routeDir(), "проба") }

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// fields и roads делят дороги на два вида.
func (s Store) fields() []Route {
	out := []Route{}
	for _, r := range s.routes() {
		if r.Hive == 0 && !r.Back {
			out = append(out, r)
		}
	}
	return out
}

func (s Store) roads() map[int]Route {
	out := map[int]Route{}
	for _, r := range s.routes() {
		if r.Hive > 0 && !r.Back {
			out[r.Hive] = r
		}
	}
	return out
}

// backs — дороги от полей до угла у пушки, homes — от угла к ульям.
func (s Store) backs() map[string]Route {
	out := map[string]Route{}
	for _, r := range s.routes() {
		if r.Hive == 0 && r.Back {
			out[r.Name] = r
		}
	}
	return out
}

func (s Store) homes() map[int]Route {
	out := map[int]Route{}
	for _, r := range s.routes() {
		if r.Hive > 0 && r.Back {
			out[r.Hive] = r
		}
	}
	return out
}

// road — дорога от улья до угла.
func (s Store) road(hive int) (*Route, error) {
	if hive == 0 {
		return nil, fmt.Errorf("сначала выбери номер своего улья")
	}
	r, ok := s.roads()[hive]
	if !ok {
		return nil, fmt.Errorf("сначала запиши дорогу от улья %d до угла", hive)
	}
	return s.route(r.ID)
}

// readJSON читает файл, если он есть и целый.
func readJSON(path string, v any) {
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, v)
	}
}
