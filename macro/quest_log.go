package main

import (
	"image"
	"math"
	"strings"
)

// Журнал квестов на снимке: полоса названия, под ней плашки заданий. Плашка красная, пока задание не сделано, зелёным
// закрашена готовая часть; сделанная целиком другого зелёного цвета.

const (
	questWide = 306 // размеры для обычного интерфейса, под крупный умножаются
	questBox  = 40
	questStep = 50
	questHead = 30
	questGap  = 10

	questHeadL, questHeadR = 44, 279 // слева от названия круглый портрет, справа галочка
)

type boxKind int

const (
	boxNone boxKind = iota
	boxTodo
	boxDone
)

func questBoxAt(c rgb) boxKind {
	switch {
	case sameColor(c, rgb{244, 108, 85}, 14), sameColor(c, rgb{110, 255, 96}, 14):
		return boxTodo
	case abs(c.r-145) <= 20 && abs(c.g-211) <= 16 && abs(c.b-120) <= 38: // плашка просвечивает: на красном (140,210,100), на голубом (150,211,140)
		return boxDone
	}
	return boxNone
}

type questPlate struct {
	r    image.Rectangle
	kind boxKind
	part float64 // какая доля закрашена
}

// questPlates находит плашки, которые видны целиком. pct — масштаб интерфейса.
func questPlates(img *image.RGBA, pct int) (out []questPlate) {
	k := func(v float64) int { return int(math.Round(v * float64(pct) / 100)) }
	b := img.Bounds()
	x := b.Min.X + k(13)
	if x+k(270) >= b.Max.X {
		return nil
	}
	from, kind := 0, boxNone
	for y := b.Min.Y; y <= b.Max.Y; y++ {
		now := boxNone
		if y < b.Max.Y {
			if now = questBoxAt(at(img, x, y)); now != questBoxAt(at(img, x+k(2), y)) {
				now = boxNone
			}
		}
		if now == kind {
			continue
		}
		if h := y - from; kind != boxNone && h >= k(questBox-4) && h <= k(questBox+4) {
			p := questPlate{r: image.Rect(x-k(4), from, x+k(278), y), kind: kind, part: 1}
			if kind == boxTodo { // закрашенная часть видна по верхней кромке, где нет букв
				green, n := 0, 0
				for px := p.r.Min.X; px < p.r.Max.X; px++ {
					c := at(img, px, from+k(4))
					n++
					green += btoi(sameColor(c, rgb{110, 255, 96}, 24))
				}
				p.part = min(.99, float64(green)/float64(n))
			}
			out = append(out, p)
		}
		from, kind = y, now
	}
	return
}

// questGroups раскладывает плашки по квестам: у первой плашки квеста над собой полоса с названием.
func questGroups(img *image.RGBA, pct int) (out [][]questPlate) {
	step := (questStep + questGap/2) * pct / 100
	for _, p := range questPlates(img, pct) {
		if n := len(out); n > 0 {
			last := out[n-1][len(out[n-1])-1]
			if p.r.Min.Y-last.r.Min.Y <= step {
				out[n-1] = append(out[n-1], p)
				continue
			}
		}
		out = append(out, []questPlate{p})
	}
	return
}

// questHeadOf — где название над первой плашкой. light — тёмные буквы на светлом.
func questHeadOf(img *image.RGBA, first questPlate, pct int) (r image.Rectangle, light, ok bool) {
	k := func(v int) int { return v * pct / 100 }
	r = image.Rect(img.Bounds().Min.X+k(questHeadL), first.r.Min.Y-k(questGap+questHead)+1, img.Bounds().Min.X+k(questHeadR), first.r.Min.Y-k(questGap)-1)
	if !r.In(img.Bounds()) {
		return r, false, false
	}
	white, green, n := 0, 0, 0
	for y := r.Min.Y + 2; y < r.Max.Y-2; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 3 {
			c := at(img, x, y)
			n++
			white += btoi(c.min() >= 215)
			green += btoi(c.g >= c.r+50 && c.g >= c.b+40)
		}
	}
	return r, white*2 >= n, white*2 >= n || green*3 >= n
}

// foldText оставляет от надписи буквы, которые нельзя спутать: в этом шрифте I, l и 1 почти одинаковы, O и 0 тоже.
func foldText(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		switch c {
		case 'i', '1', '!', '|', 'j', 't':
			c = 'l'
		case '0', 'c', 'e':
			c = 'o'
		case 'p':
			c = 'f'
		case '8':
			c = 'b'
		case '5':
			c = 's'
		}
		if c >= 'a' && c <= 'z' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// nearText — во сколько ошибок обходится найти what внутри text, на букву. 0 — нашлось точно.
func nearText(text, what string) float64 {
	t, w := foldText(text), foldText(what)
	if w == "" {
		return 1
	}
	row := make([]int, len(t)+1) // начинаться можно с любого места
	for i := range len(w) {
		prev := row[0]
		row[0] = i + 1
		for j := range len(t) {
			was := row[j+1]
			row[j+1] = min(was+1, row[j]+1, prev+btoi(w[i] != t[j]))
			prev = was
		}
	}
	best := len(w)
	for _, v := range row {
		best = min(best, v)
	}
	return float64(best) / float64(len(w))
}

const textNear = .22

func hasText(text, what string) bool { return nearText(text, what) <= textNear }

// questNumber читает первое число в тексте.
func questNumber(s string) int {
	for _, w := range strings.Fields(s) {
		n, ok := 0, len(w) > 0
		for _, c := range strings.Trim(w, ".,") {
			switch {
			case c == 'I' || c == 'l' || c == '!':
				c = '1'
			case c == 'O' || c == 'o':
				c = '0'
			}
			if c == ',' || c == '.' {
				continue
			}
			if c < '0' || c > '9' || n > 1e9 {
				ok = false
				break
			}
			n = n*10 + int(c-'0')
		}
		if ok && n > 0 {
			return n
		}
	}
	return 0
}

// questTask понимает, чего хочет задание. Do пустой, если не понял.
func questTask(text string) QuestTask {
	t := QuestTask{Text: text}
	has := func(w string) bool { return hasText(text, w) }
	switch {
	case has("feed") && has("bees"):
		for _, food := range [][2]string{{"Blueberry", "blueberries"}, {"Strawberry", "strawberries"}} {
			if has(food[1]) {
				t.Do, t.What, t.N = "feed", food[0], questNumber(text)
				return t
			}
		}
	case has("defeat"):
		best := 1.0
		for _, m := range questMobs {
			if d := nearText(text, m.word); d < best && d <= textNear {
				best, t.Do, t.What = d, "kill", m.name
			}
		}
		// «ants» есть и в «mantises»
		if t.Do == "" && nearText(text, " ants") == 0 {
			t.Do = "ants"
		}
		return t
	case has("field booster"):
		for _, c := range []string{"blue", "red"} {
			if hasText(text, c+" field booster") {
				t.Do, t.What = "boost", c
				return t
			}
		}
	case has("bloom petals"), has("puffshroom"):
		return t
	}
	best := .13 // строже: «Sunflower Seeds» не поле
	for _, f := range fieldNames {
		if d := nearText(text, questFieldText[f]); d < best {
			best, t.Do, t.What = d, "gather", f
		}
	}
	if t.Do != "" {
		return t
	}
	for _, c := range []string{"red", "blue", "white"} {
		if nearText(text, c+" pollen") < .15 || nearText(text, "goo from "+c+" flowers") < .15 {
			t.Do, t.What = "gather", c
			return t
		}
	}
	if has("collect") {
		t.Do, t.sure = "any", nearText(text, "tokens") <= .17
	}
	return t
}

// questNamed узнаёт по названию, чей это квест и какой.
func questNamed(title string) (giver, name string) {
	if nearText(title, "honey hunt") <= .12 {
		return "honey", "Honey Hunt"
	}
	best := .16
	for _, g := range questGivers {
		if d := nearText(title, g.title); d < best {
			best, giver = d, g.id
		}
	}
	if giver == "" {
		return "", ""
	}
	if _, rest, ok := strings.Cut(title, ":"); ok {
		name = strings.TrimSpace(rest)
	} else if w := strings.Fields(title); len(w) > 2 {
		name = strings.Join(w[2:], " ")
	}
	// имя может прочитаться с ошибкой, поэтому берётся самое похожее из известных, но только целиком
	near, own := .3, name
	for known := range questLists[giver] {
		d := max(nearText(own, known), nearText(known, own))
		if d < near {
			near, name = d, known
		}
	}
	return giver, name
}
