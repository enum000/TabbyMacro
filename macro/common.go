package main

import (
	"slices"
	"strconv"
	"strings"
)

// Общая память застреваний. На дороге из каталога у всех одни и те же нажатия, поэтому место, где застрял один,
// мешает и остальным. Программа отправляет только место на дороге и способ, который помог или подвёл.
// Сервер раздаёт место, когда один способ помог нескольким разным людям.
// Своя память важнее: чужой совет нужен, только пока у самого макроса здесь ничего не получилось,
// и только когда он уже упёрся. Поэтому даже плохой совет стоит одной попытки.

const mostWide = 36.0 // дальше в сторону around не отходит

// Spot — место на дороге из каталога.
type Spot struct {
	Path   string  `json:"path"`
	N      int     `json:"n"`
	Back   bool    `json:"back"`
	Leg    int     `json:"leg"`
	Ms     int     `json:"ms"`
	Cure   Cure    `json:"cure"`
	Wide   float64 `json:"wide"`
	People int     `json:"people"`
}

type roadEnd struct {
	from string
	back bool
}

type spotMap map[roadEnd][]Spot

func sortSpots(list []Spot) *spotMap {
	m := spotMap{}
	for _, s := range list {
		if s.Leg < 0 || s.Ms < 0 || s.Ms > longest || s.People < 2 || !(s.Wide >= 0) || !slices.Contains([]Cure{byHop, byRight, byLeft}, s.Cure) {
			continue
		}
		s.Wide = min(s.Wide, mostWide)
		k := roadEnd{s.Path + "-" + itoa(s.N), s.Back}
		m[k] = append(m[k], s)
	}
	return &m
}

// common — номер дороги в каталоге. Пусто, если дорога своя или начинается с любого места поля.
func (r *Route) common() string {
	if r.anywhere || strings.Contains(r.ID, partMark) {
		return ""
	}
	return r.From
}

// advice добавляет к своему опыту чужой, если своего ещё нет.
func (e *Engine) advice(r *Route, own Snag, leg int, since float64) Snag {
	all, from := e.common.Load(), r.common()
	if own.Cure != "" || all == nil || from == "" {
		return own
	}
	for _, s := range (*all)[roadEnd{from, r.Back}] {
		if (Snag{Leg: s.Leg, Ms: s.Ms}).at(leg, since) && !slices.Contains(own.Bad, s.Cure) {
			own.Cure, own.Wide, own.people = s.Cure, s.Wide, s.People
			break
		}
	}
	return own
}

// tell рассказывает, чем кончился обход. ok — дорога после него привела куда надо.
func (e *Engine) tell(p passed, s Snag, ok bool) {
	if e.told == nil || p.from == "" || !e.Config().Share {
		return
	}
	path, v, _ := strings.Cut(p.from, "-")
	n, err := strconv.Atoi(v)
	if err != nil {
		return
	}
	if s.last == byHop {
		s.wide = 0
	}
	e.told(Spot{Path: path, N: n, Back: p.back, Leg: s.Leg, Ms: s.Ms, Cure: s.last, Wide: min(s.wide, mostWide)}, ok)
}

// told отправляет место на сервер. Не вышло — не страшно: застрянет там снова, расскажет ещё раз.
func (c *Catalog) told(s Spot, ok bool) {
	if !c.a.ok() {
		return
	}
	go c.a.hub.post("spot", map[string]any{"path": s.Path, "n": s.N, "back": s.Back, "leg": s.Leg, "ms": s.Ms, "cure": s.Cure, "wide": s.Wide, "ok": ok}, nil)
}
