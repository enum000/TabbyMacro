package main

import (
	"image"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Пока место не готово, на красной подсказке в скобках написано, сколько ждать: «Use the Glue Dispenser (2:23:14)».
// Тогда не надо гадать, когда вернуться.

// timerArea — вся подсказка вместе с краями. Она шире куска hintArea, которого хватает, чтобы узнать цвет.
func timerArea(size image.Point, pct int) image.Rectangle {
	return image.Rect(size.X/2-200*pct/100, 40, size.X/2+200*pct/100, 40+108*pct/100).Intersect(image.Rectangle{Max: size})
}

// redPlate — сама красная плашка на снимке timerArea. Она полупрозрачная, а красное бывает и за ней, как крыша пряничного домика,
// поэтому кроме цвета нужен её край слева или справа: там цвет резко меняется.
func redPlate(img *image.RGBA, pct int) (image.Rectangle, bool) {
	b := img.Bounds()
	mid, half, tall := (b.Min.X+b.Max.X)/2, 176*pct/100, 57*pct/100
	in := image.Rect(mid-half+4, b.Min.Y, mid+half-4, b.Max.Y)
	if in.Min.X-8 < b.Min.X || in.Max.X+8 >= b.Max.X || b.Dy() < tall {
		return image.Rectangle{}, false
	}
	sum := make([]int, b.Dy()+1) // сколько строк плашки выше этой
	for i := range b.Dy() {
		y, red, all := b.Min.Y+i, 0, 0
		for x := in.Min.X; x < in.Max.X; x += 2 {
			c := at(img, x, y)
			red += btoi(c.r >= 120 && c.r-c.g >= 60 && c.r-c.b >= 60)
			all++
		}
		step := func(x, out int) bool {
			p, q := at(img, x, y), at(img, out, y)
			return abs(p.r-q.r)+abs(p.g-q.g)+abs(p.b-q.b) >= 40
		}
		edge := step(in.Min.X, in.Min.X-8) || step(in.Max.X, in.Max.X+8)
		sum[i+1] = sum[i] + btoi(edge && red*100 >= all*45) // остальное белые буквы
	}
	best, top := 0, 0
	for i := 0; i+tall <= b.Dy(); i++ {
		if n := sum[i+tall] - sum[i]; n > best {
			best, top = n, i
		}
	}
	return image.Rect(in.Min.X, b.Min.Y+top+2, in.Max.X, b.Min.Y+top+tall-2), best*100 >= tall*85
}

// timerText: двоеточие мелкое, читалка то видит его, то нет, но цифры вокруг него всегда стоят отдельно.
var timerText = regexp.MustCompile(`^(\d{1,2})[:;., ]{1,2}(\d{2})(?:[:;., ]{1,2}(\d{2}))?(?:[:;., ]{1,2}(\d{2}))?(?: ?[A-Za-z]{4,})?\)`)

var timerDigits = strings.NewReplacer("l", "1", "I", "1", "O", "0", "o", "0")

// parseTimer разбирает «(41:09)», «(2:23:14)» и «(46:47 Playtime)» в конце подсказки.
func parseTimer(text string) (time.Duration, bool) {
	open := strings.LastIndexByte(text, '(')
	if open < 0 {
		return 0, false
	}
	text = strings.TrimSpace(text[open+1:])
	if end := strings.IndexFunc(text, func(c rune) bool { return !strings.ContainsRune("0123456789lIOo:;., ", c) }); end > 0 {
		text = timerDigits.Replace(text[:end]) + text[end:]
	}
	m := timerText.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	var parts []int
	for _, s := range m[1:] {
		if s != "" {
			n, _ := strconv.Atoi(s)
			parts = append(parts, n)
		}
	}
	total := 0
	for i, n := range parts {
		unit := []int{1, 60, 3600, 86400}[len(parts)-1-i]
		if i > 0 && (unit == 3600 && n > 23 || unit < 3600 && n > 59) {
			return 0, false
		}
		total += n * unit
	}
	return time.Duration(total) * time.Second, total > 0
}

const (
	timerCost = .35  // хуже этого буквы не сошлись
	timerSize = 25.0 // кегль подсказки при интерфейсе как у Natro
)

// readTimer читает время на снимке timerArea. Одна неверная цифра хуже, чем никакой, поэтому читает трижды в разном размере, и
// хотя бы два раза должно выйти одно и то же.
func readTimer(img *image.RGBA, pct int) (time.Duration, bool) {
	r, ok := redPlate(img, pct)
	if !ok {
		return 0, false
	}
	var seen []time.Duration
	for _, size := range []float64{timerSize, timerSize + 1, timerSize - 1} {
		text, cost := questText(img, r, true, size*float64(pct)/100, .01)
		if d, ok := parseTimer(text); ok && cost <= timerCost {
			if slices.Contains(seen, d) {
				return d, true
			}
			seen = append(seen, d)
		}
	}
	return 0, false
}

// collectLeft — сколько ещё ждать, если это написано на красной подсказке. Больше, чем место вообще готовится, не бывает.
func (e *Engine) collectLeft(k collectKind) (time.Duration, bool) {
	size, ok := e.g.Window()
	if !ok {
		return 0, false
	}
	pct := e.uiScale()
	img, err := e.g.Capture(timerArea(size, pct))
	if err != nil {
		return 0, false
	}
	left, ok := readTimer(img, pct)
	return left, ok && left <= k.Every*11/10
}

// collectWait: время известно точно, прикидывать не нужно.
func (e *Engine) collectWait(k collectKind, left time.Duration) {
	next := e.g.Now().Add(left + collectSpare)
	e.markCollect(func(m map[string]CollectMark) {
		v := m[k.ID]
		v.Next, v.Misses, v.Early, v.Shut, v.Enough = next, 0, 0, false, false
		m[k.ID] = v
	})
}

// shutSign: на красной подсказке не время, а отговорка: «The Snow Machine is missing some integral parts...». Место откроется,
// когда человек сделает квест, и ходить туда каждый час незачем. Длинные отговорки игра пишет буквами помельче.
func shutSign(img *image.RGBA, pct int) (shut, enough bool) {
	r, ok := redPlate(img, pct)
	if !ok {
		return false, false
	}
	for _, sizes := range [][]float64{{timerSize, timerSize + 1, timerSize - 1}, {timerSize * .72, timerSize * .76}} {
		sure := false
		for _, size := range sizes {
			text, cost := questText(img, r, true, size*float64(pct)/100, .01)
			if cost > .2 {
				continue
			}
			if d := distance(plain(text), plain("You Already Have")); d <= 4 { // «You Already Have 10 or More Ant Passes»
				return false, true
			}
			if strings.ContainsAny(text, "()") || shutDigits.MatchString(text) || len(strings.Fields(text)) < 6 { // время, хоть и не разобрал
				return false, false
			}
			sure = true
		}
		if sure {
			return true, false
		}
	}
	return false, false
}

func distance(text, want string) int {
	d, _ := apart(text, want)
	return d
}

var shutDigits = regexp.MustCompile(`\d[:;., ]?\d`)

const collectShutRest = 6 * time.Hour

// collectShut отмечает место закрытым и откладывает его надолго.
func (e *Engine) collectShut(k collectKind) bool {
	size, ok := e.g.Window()
	if !ok {
		return false
	}
	pct := e.uiScale()
	img, err := e.g.Capture(timerArea(size, pct))
	if err != nil {
		return false
	}
	shut, enough := shutSign(img, pct)
	if !shut && !enough {
		return false
	}
	next := e.g.Now().Add(collectShutRest)
	if enough {
		next = e.g.Now().Add(k.Every)
	}
	e.markCollect(func(m map[string]CollectMark) {
		v := m[k.ID]
		v.Next, v.Misses, v.Early, v.Shut, v.Enough = next, 0, v.Early+1, shut, enough
		m[k.ID] = v
	})
	return true
}
