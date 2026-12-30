//go:build kit

package main

import (
	"fmt"
	"slices"
	"testing"
)

// logged записывает, что макрос нажимает.
type logged struct {
	*sim
	sent []string
}

func (l *logged) Send(k Key, down bool) {
	l.sent = append(l.sent, fmt.Sprint(l.Now().UnixMilli(), " ", k, " ", down))
	l.sim.Send(k, down)
}

// Карта неточная, и макрос по ней ничего не решает: с картой, где всё стоит не на своих местах, и с зонами на ней он нажимает то же самое.
func TestMapBlind(t *testing.T) {
	w := bssWorld(t)
	real := theMap()
	defer func() { theMap = func() gameMap { return real } }()
	walk := func() []string {
		s := newSim()
		s.from, s.sellSec = s.now, 5
		m := settle(t, s, w, 3)
		p, _ := w.Place("field", "Bamboo")
		s.within = func() bool {
			return m.b.At.R > p.Box[0]-6 && m.b.At.R < p.Box[2]+6 && m.b.At.A > p.Box[1]-6 && m.b.At.A < p.Box[3]+6
		}
		l := &logged{sim: s}
		e := newEngine(l, Store{t.TempDir()})
		if _, err := e.zones.add(Zone{X0: -340, Y0: -400, X1: -320, Y1: -370}); err != nil {
			t.Fatal(err)
		}
		cfg := e.Config()
		cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 3, "Bamboo", 1
		if err := e.SetConfig(cfg); err != nil {
			t.Fatal(err)
		}
		if st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 }); st.Cycles < 2 {
			t.Fatal(st.Log)
		}
		return l.sent
	}
	right := walk()
	theMap = func() gameMap {
		bad := real
		bad.Fields = map[string][4]float64{}
		for name, f := range real.Fields {
			bad.Fields[name] = [4]float64{f[0] + 150, f[1] + 90, f[0] + 170, f[1] + 110}
		}
		for i := range bad.Hives {
			bad.Hives[i] = [2]float64{50, float64(-300 * i)}
		}
		return bad
	}
	wrong := walk()
	n := min(len(right), len(wrong)) - 20 // концы обрываются, когда проверка заметила второй круг
	if n < 100 || !slices.Equal(right[:n], wrong[:n]) {
		t.Fatalf("с другой картой макрос идёт иначе, нажатий %d и %d", len(right), len(wrong))
	}
	t.Logf("одинаковых нажатий %d", n)
}

// Место по дороге: туда она кончается на поле, а домой у ульев.
func TestNatroInked(t *testing.T) {
	e := newEngine(newSim(), Store{t.TempDir()})
	cfg := e.Config()
	cfg.Hive = 2
	if err := e.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	for _, foot := range []bool{false, true} {
		cfg.OnFoot = foot
		for _, f := range fieldNames {
			area, _ := theMap().field(f)
			out, home := e.natroInked(cfg, f, false), e.natroInked(cfg, f, true)
			if out == nil || home == nil {
				t.Fatalf("%s: дороги нет", f)
			}
			for out.next != nil {
				out = out.next
			}
			out.gone, home.gone = out.long, home.long
			if !area.has(out.at()) || home.at().far(theMap().hive(hives)) > 2 {
				t.Errorf("%s: дороги кончаются в %v и %v", f, out.at(), home.at())
			}
		}
	}
}
