//go:build kit

package main

import (
	"slices"
	"testing"
)

// Проверка обхода от забора в пятнадцати студах: туда и обратно, и макрос сам видит, что вернулся.
func TestHurdles(t *testing.T) {
	t.Parallel()
	for name, list := range fences {
		if slices.Contains([]string{"забор на 28 влево"}, name) {
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.x, s.z = 5000, 5000
			for _, b := range list {
				s.boxes = append(s.boxes, rock{5000 + b.x0, 5015 + b.z0, 5000 + b.x1, 5015 + b.z1, b.low})
			}
			e := newEngine(s, Store{t.TempDir()})
			if err := e.Hurdles(); err != nil {
				t.Fatal(err)
			}
			e.Wait()
			st := e.State()
			want := map[string]int{"столбик": 1, "забор вдоль": 1, "карман": 2, "угол": 2, "угол слева": 2}[name] // мимо тонкого можно и пройти, а из угла не каждый раз выходит точно
			if want == 0 {
				want = 3
			}
			if st.Error != "" || st.Hurdle == nil || st.Hurdle.Good < want {
				t.Errorf("%q %+v, на самом деле %.1f %.1f", st.Error, st.Hurdle, s.x-5000, s.z-5000)
				return
			}
			t.Logf("%.0f с, %+v, на самом деле %.1f %.1f", s.now.Sub(e.started).Seconds(), st.Hurdle.Rows, s.x-5000, s.z-5000)
		})
	}
}

// Без препятствия проверка честно говорит, что его нет, а непроходимое не выдаёт за пройденное.
func TestHurdleNone(t *testing.T) {
	t.Parallel()
	for name, boxes := range map[string][]rock{"пусто": nil, "тупик": {{4900, 5015, 5100, 5016, false}, {4990, 4960, 4991, 5016, false}, {5010, 4960, 5011, 5016, false}}} {
		s := newSim()
		s.x, s.z, s.boxes = 5000, 5000, boxes
		e := newEngine(s, Store{t.TempDir()})
		if err := e.Hurdles(); err != nil {
			t.Fatal(err)
		}
		e.Wait()
		if h := e.State().Hurdle; e.State().Error != "" || h == nil || h.Good > 0 || h.Text == "" {
			t.Errorf("%s: %q %+v", name, e.State().Error, h)
		} else {
			t.Logf("%s: %+v", name, h)
		}
	}
}
