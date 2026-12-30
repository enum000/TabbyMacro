package main

import "math"

// Дорога ещё не изучена, персонаж упёрся, и непонятно: это стенка, в которую человек упирался при записи, или препятствие.
// Ответ часто знает сама дорога. Она кончается в известном месте: в углу у пушки или у улья. Если бы человек стоял здесь до
// конца нажатия, оставшихся шагов до этого места не хватило бы. Значит, при записи он прошёл дальше, и это надо обойти.
// Так на первом круге терялась дорога домой с Pine Tree: макрос принимал за нужную стенку фургон у Sunflower.

const beyondLeast = 20 // на столько студов счёт пути может ошибаться

// beyond: если считать этот упор нужной стенкой, дорога не дойдёт до своего конца.
func (e *Engine) beyond(r *Route, leg int, since float64) bool {
	t := e.walked
	if !r.Back || r.anywhere || r.bare || leg < 0 || leg >= len(r.Events) || t == nil || t.r != r || len(t.feet) == 0 {
		return false
	}
	// Начало дороги должно быть известно не по ней самой: в угол Blue Flower человек давил, а запись думает, что он шёл.
	if g, ok := e.fieldSpot(r.Name); r.Hive == 0 && !(ok && g.exact) {
		return false
	}
	m := e.mapRoad(r, nil)
	if m == nil {
		return false
	}
	me := m.at[0].add(rotated(t.feet[len(t.feet)-1].at.sub(m.pts[0].spotXY), m.turn)) // по шагам, а не по отметке: стенки уже учтены
	left := m.end().sub(me)
	free := layRoad(newTrailRoad(r, e.Config().Speed, nil), m.turn)
	end := float64(r.Ms) // когда это нажатие кончается
	for _, ev := range r.Events[leg+1:] {
		if isWalk(ev.Key) || ev.Key == KeyLeft || ev.Key == KeyRight || ev.Key == KeyWall {
			end = float64(ev.Ms)
			break
		}
	}
	ahead := free.local(end).sub(free.local(since)) // куда он шёл бы дальше на этом нажатии
	// Сколько самое большее пройдёт потом в ту же сторону. Шаги назад не вычитать: и в них человек мог упираться.
	var rest spotXY
	at := free.local(end)
	for i, p := range free.pts {
		if p.ms <= end {
			continue
		}
		d := free.at[i].sub(at)
		rest.x += max(0, d.x*math.Copysign(1, ahead.x))
		rest.y += max(0, d.y*math.Copysign(1, ahead.y))
		at = free.at[i]
	}
	miss := func(ahead, left, rest float64) bool {
		return math.Abs(ahead) >= stuckMin && left*math.Copysign(1, ahead)-rest > beyondLeast
	}
	return miss(ahead.x, left.x, rest.x) || miss(ahead.y, left.y, rest.y)
}
