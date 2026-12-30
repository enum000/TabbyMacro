package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Пути и рисунки Natro Macro написаны на AutoHotkey. Здесь понимается та небольшая часть языка, которая в них встречается:
// ходьба, нажатия, паузы, условия, повторы и счёт. Поэтому файлы Natro лежат в папке natro без правок, и новую версию
// пути достаточно положить на место старой.

type ahkVal any // float64 или string

// ahkGame — что скрипт умеет делать с игрой.
type ahkGame interface {
	key(k Key, down bool) error
	tap(k Key, times int) error
	walk(tiles float64) error
	wait(ms float64) error
	// soon: пауза ms, а сразу после неё двойное нажатие k. Первое нажатие должно прийтись раньше конца паузы.
	soon(ms float64, k Key) error
	call(name string) (known bool, err error)
}

type ahkScript struct {
	name string
	body []ahkDo
}

type ahkDo func(r *ahkRun) error

type ahkRun struct {
	g     ahkGame
	vars  map[string]ahkVal
	steps int
}

const ahkMost = 200000 // столько шагов не бывает ни в одном пути: скрипт зациклился

func (s *ahkScript) run(g ahkGame, vars map[string]ahkVal) error {
	r := &ahkRun{g: g, vars: map[string]ahkVal{}}
	for k, v := range ahkKeys {
		r.vars[k] = v
	}
	for k, v := range vars {
		r.vars[strings.ToLower(k)] = v
	}
	return r.all(s.body)
}

func (r *ahkRun) all(list []ahkDo) error {
	for _, do := range list {
		if r.steps++; r.steps > ahkMost {
			return errors.New("скрипт пути не кончается")
		}
		if err := do(r); err != nil {
			return err
		}
	}
	return nil
}

// ahkKeys — имена клавиш в скриптах Natro.
var ahkKeys = map[string]ahkVal{
	"fwdkey": "w", "backkey": "s", "leftkey": "a", "rightkey": "d", "rotleft": ",", "rotright": ".", "rotup": "pgup", "rotdown": "pgdn",
	"zoomin": "i", "zoomout": "o", "sc_e": "e", "sc_space": "space", "sc_lshift": "lshift", "sc_1": "1",
	"tcfbkey": "w", "afcfbkey": "s", "tclrkey": "a", "afclrkey": "d", "a_keydelay": 10.0, "keydelay": 20.0,
}

var ahkNames = map[string]Key{
	"w": KeyW, "a": KeyA, "s": KeyS, "d": KeyD, "space": KeySpace, "e": KeyE, ",": KeyLeft, ".": KeyRight, "lshift": KeyShift, "shift": KeyShift,
	"1": "1", "2": "2", "3": "3", "4": "4", "5": "5", "6": "6", "7": "7",
}

// --- слова ---

type ahkTok struct {
	kind byte // n число, s строка, i имя, o знак, l конец строки, e конец
	text string
	num  float64
	line int
	gap  bool // перед словом был пробел
}

func ahkLex(src string) (out []ahkTok, err error) {
	src = strings.ReplaceAll(strings.TrimPrefix(src, "\ufeff"), "\r", "")
	c, line, deep := []rune(src), 1, 0
	add := func(t ahkTok) { t.line = line; out = append(out, t) }
	for i := 0; i < len(c); {
		gap := i == 0 || c[i-1] == ' ' || c[i-1] == '\t' || c[i-1] == '\n'
		switch ch := c[i]; {
		case ch == '\n':
			if deep == 0 {
				add(ahkTok{kind: 'l'})
			}
			line++
			i++
		case ch == ' ' || ch == '\t':
			i++
		case ch == ';' && gap:
			for i < len(c) && c[i] != '\n' {
				i++
			}
		case ch == '/' && i+1 < len(c) && c[i+1] == '*' && gap:
			for i < len(c) && !(c[i] == '*' && i+1 < len(c) && c[i+1] == '/') {
				if c[i] == '\n' {
					line++
				}
				i++
			}
			i = min(len(c), i+2)
		case ch == '"' || ch == '\'':
			j := i + 1
			var b strings.Builder
			for ; j < len(c) && c[j] != ch && c[j] != '\n'; j++ {
				if c[j] == '`' && j+1 < len(c) {
					j++
				}
				b.WriteRune(c[j])
			}
			if j >= len(c) || c[j] != ch {
				return nil, fmt.Errorf("строка %d: кавычка не закрыта", line)
			}
			add(ahkTok{kind: 's', text: b.String(), gap: gap})
			i = j + 1
		case unicode.IsDigit(ch) || ch == '.' && i+1 < len(c) && unicode.IsDigit(c[i+1]):
			j := i
			for j < len(c) && (unicode.IsDigit(c[j]) || c[j] == '.') {
				j++
			}
			v, err := strconv.ParseFloat(string(c[i:j]), 64)
			if err != nil {
				return nil, fmt.Errorf("строка %d: непонятное число %s", line, string(c[i:j]))
			}
			add(ahkTok{kind: 'n', num: v, gap: gap})
			i = j
		case unicode.IsLetter(ch) || ch == '_':
			j := i
			for j < len(c) && (unicode.IsLetter(c[j]) || unicode.IsDigit(c[j]) || c[j] == '_') {
				j++
			}
			add(ahkTok{kind: 'i', text: strings.ToLower(string(c[i:j])), gap: gap})
			i = j
		default:
			op := string(ch)
			for _, two := range []string{":=", "**", "//", "<=", ">=", "!=", "==", "&&", "||", "++", "--", "+=", "-=", "*="} {
				if strings.HasPrefix(string(c[i:min(len(c), i+2)]), two) {
					op = two
				}
			}
			switch op {
			case "(":
				deep++
			case ")":
				deep = max(0, deep-1)
			}
			add(ahkTok{kind: 'o', text: op, gap: gap})
			i += len([]rune(op))
		}
	}
	add(ahkTok{kind: 'l'})
	add(ahkTok{kind: 'e'})
	return out, nil
}

// --- разбор ---

type ahkParser struct {
	t []ahkTok
	i int
}

type ahkErr struct{ error }

func ahkParse(name, src string) (s *ahkScript, err error) {
	defer func() {
		if v := recover(); v != nil {
			e, ok := v.(ahkErr)
			if !ok {
				panic(v)
			}
			s, err = nil, fmt.Errorf("%s: %w", name, e.error)
		}
	}()
	t, err := ahkLex(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	p := &ahkParser{t: t}
	return &ahkScript{name, p.block('e')}, nil
}

func (p *ahkParser) fail(text string) {
	panic(ahkErr{fmt.Errorf("строка %d: %s", p.t[p.i].line, text)})
}
func (p *ahkParser) now() ahkTok { return p.t[p.i] }
func (p *ahkParser) is(op string) bool {
	return p.t[p.i].kind == 'o' && p.t[p.i].text == op
}
func (p *ahkParser) word(w string) bool { return p.t[p.i].kind == 'i' && p.t[p.i].text == w }
func (p *ahkParser) eat(op string) bool {
	if p.is(op) {
		p.i++
		return true
	}
	return false
}
func (p *ahkParser) want(op string) {
	if !p.eat(op) {
		p.fail("жду " + op)
	}
}
func (p *ahkParser) lines() {
	for p.now().kind == 'l' {
		p.i++
	}
}

// block — команды до конца файла (end 'e'), до скобки (end '}') или до следующего case (end 'c').
func (p *ahkParser) block(end byte) (out []ahkDo) {
	var hints []ahkHint
	for {
		p.lines()
		switch {
		case end == 'e' && p.now().kind == 'e', end != 'e' && p.is("}"), end == 'c' && (p.word("case") || p.word("default")):
			return ahkPaired(out, hints)
		case p.now().kind == 'e':
			p.fail("скобка { не закрыта")
		}
		do, hint := p.statement()
		out, hints = append(out, do), append(hints, hint)
	}
}

// ahkHint — что за команда, чтобы паузу перед парашютом сделать вместе с ним.
type ahkHint struct{ pause, send ahkExpr }

// ahkPaired соединяет «HyperSleep(925)» и «send "{space 2}"»: на два нажатия нужно время, и берётся оно из паузы.
func ahkPaired(list []ahkDo, hints []ahkHint) []ahkDo {
	for i := range list {
		if i+1 >= len(list) || hints[i].pause == nil || hints[i+1].send == nil {
			continue
		}
		pause, send, one, two := hints[i].pause, hints[i+1].send, list[i], list[i+1]
		twice := func(r *ahkRun) (string, bool) {
			s, ok := send(r).(string)
			rest, found := strings.CutPrefix(strings.ToLower(s), "{space 2}")
			return rest, ok && found
		}
		list[i] = func(r *ahkRun) error {
			if _, ok := twice(r); ok {
				return r.g.soon(ahkNum(pause(r)), KeySpace)
			}
			return one(r)
		}
		list[i+1] = func(r *ahkRun) error {
			if rest, ok := twice(r); ok {
				return r.send(rest)
			}
			return two(r)
		}
	}
	return list
}

func (p *ahkParser) body() []ahkDo {
	p.lines()
	if p.eat("{") {
		b := p.block('}')
		p.want("}")
		return b
	}
	do, _ := p.statement()
	return []ahkDo{do}
}

func (p *ahkParser) statement() (ahkDo, ahkHint) {
	t := p.now()
	if t.kind != 'i' {
		p.fail("непонятная команда " + t.text)
	}
	next := p.t[p.i+1]
	switch {
	case t.text == "if":
		p.i++
		cond, yes, no := p.expr(), p.body(), []ahkDo(nil)
		at := p.i
		if p.lines(); p.word("else") {
			p.i++
			no = p.body()
		} else {
			p.i = at
		}
		return func(r *ahkRun) error {
			if ahkTrue(cond(r)) {
				return r.all(yes)
			}
			return r.all(no)
		}, ahkHint{}
	case t.text == "loop":
		p.i++
		var times ahkExpr
		if p.now().kind != 'l' && !p.is("{") {
			times = p.expr()
		}
		body := p.body()
		if times == nil {
			p.fail("повтор без числа")
		}
		return func(r *ahkRun) error {
			was := r.vars["a_index"]
			defer func() { r.vars["a_index"] = was }()
			for i := 1.0; i <= ahkNum(times(r)); i++ {
				r.vars["a_index"] = i
				if err := r.all(body); err != nil {
					return err
				}
			}
			return nil
		}, ahkHint{}
	case t.text == "switch":
		p.i++
		return p.choose(), ahkHint{}
	case next.kind == 'o' && (next.text == ":=" || next.text == "+=" || next.text == "-="):
		p.i += 2
		v, op := p.expr(), next.text
		p.end()
		return func(r *ahkRun) error {
			x := v(r)
			switch op {
			case "+=":
				x = ahkNum(r.vars[t.text]) + ahkNum(x)
			case "-=":
				x = ahkNum(r.vars[t.text]) - ahkNum(x)
			}
			r.vars[t.text] = x
			return nil
		}, ahkHint{}
	}
	var list []ahkDo
	var hint ahkHint
	for {
		var do ahkDo
		do, hint = p.command()
		list = append(list, do)
		if !p.eat(",") {
			break
		}
	}
	p.end()
	if len(list) == 1 {
		return list[0], hint
	}
	return func(r *ahkRun) error { return r.all(list) }, ahkHint{}
}

func (p *ahkParser) end() {
	if p.now().kind != 'l' && p.now().kind != 'e' && !p.is("}") {
		p.fail("лишнее в конце команды: " + p.now().text)
	}
}

func (p *ahkParser) choose() ahkDo {
	what := p.expr()
	p.lines()
	p.want("{")
	type branch struct {
		is   []ahkExpr
		body []ahkDo
	}
	var list []branch
	for {
		p.lines()
		if p.eat("}") {
			break
		}
		var b branch
		switch {
		case p.word("case"):
			for p.i++; ; {
				b.is = append(b.is, p.expr())
				if !p.eat(",") {
					break
				}
			}
		case p.word("default"):
			p.i++
		default:
			p.fail("жду case")
		}
		p.want(":")
		b.body = p.block('c')
		list = append(list, b)
	}
	return func(r *ahkRun) error {
		v := what(r)
		for _, b := range list {
			for _, c := range b.is {
				if ahkSame(v, c(r)) {
					return r.all(b.body)
				}
			}
		}
		for _, b := range list {
			if b.is == nil {
				return r.all(b.body)
			}
		}
		return nil
	}
}

// command — вызов: «Sleep 100» или «Sleep(100)».
func (p *ahkParser) command() (ahkDo, ahkHint) {
	name := p.now().text
	if p.now().kind != 'i' {
		p.fail("жду команду")
	}
	p.i++
	var args []ahkExpr
	if p.is("(") && !p.now().gap {
		p.i++
		for !p.eat(")") {
			args = append(args, p.expr())
			if !p.is(")") {
				p.want(",")
			}
		}
	} else {
		for p.now().kind != 'l' && p.now().kind != 'e' && !p.is("}") {
			args = append(args, p.expr())
			if !p.eat(",") {
				break
			}
		}
	}
	need := func(from, to int) {
		if len(args) < from || len(args) > to {
			p.fail("у команды " + name + " не то число значений")
		}
	}
	switch name {
	case "nm_walk":
		need(2, 3)
		return func(r *ahkRun) error {
			var keys []Key
			for _, a := range args[1:] {
				k, ok := ahkNames[strings.ToLower(ahkText(a(r)))]
				if !ok {
					return fmt.Errorf("не знаю клавишу %v", a(r))
				}
				keys = append(keys, k)
			}
			for _, k := range keys {
				if err := r.g.key(k, true); err != nil {
					return err
				}
			}
			err := r.g.walk(ahkNum(args[0](r)))
			for _, k := range keys {
				if up := r.g.key(k, false); err == nil {
					err = up
				}
			}
			return err
		}, ahkHint{}
	case "walk": // второе число просит не учитывать слабый Haste. Макрос знает скорость точно, ему это не нужно
		need(1, 2)
		return func(r *ahkRun) error { return r.g.walk(ahkNum(args[0](r))) }, ahkHint{}
	case "sleep", "hypersleep":
		need(1, 1)
		return func(r *ahkRun) error { return r.g.wait(ahkNum(args[0](r))) }, ahkHint{pause: args[0]}
	case "send", "sendinput", "sendevent":
		need(1, 1)
		return func(r *ahkRun) error { return r.send(ahkText(args[0](r))) }, ahkHint{send: args[0]}
	case "setkeydelay":
		return func(*ahkRun) error { return nil }, ahkHint{}
	case "nm_camerarotation":
		need(2, 2)
		return func(r *ahkRun) error {
			k := KeyLeft
			switch strings.ToLower(ahkText(args[0](r))) {
			case "left":
			case "right":
				k = KeyRight
			default: // наклон камеры на ходьбу не влияет
				return nil
			}
			return r.g.tap(k, int(ahkNum(args[1](r))))
		}, ahkHint{}
	case "nm_gotoramp", "nm_gotocannon":
		need(0, 0)
		return func(r *ahkRun) error {
			ok, err := r.g.call(name)
			if !ok {
				return errors.New("здесь нельзя " + name)
			}
			return err
		}, ahkHint{}
	}
	p.i--
	p.fail("не знаю команду " + name)
	return nil, ahkHint{}
}

// send разбирает «{w down}{space 2}».
func (r *ahkRun) send(s string) error {
	for {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			return nil // скобка, оставшаяся от опечатки, ничего не нажимает
		}
		j := strings.IndexByte(s[i:], '}')
		if j < 0 {
			return errors.New("в нажатии нет закрывающей скобки: " + s)
		}
		name, how, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s[i+1:i+j])), "\t", " "), " ")
		s, how = s[i+j+1:], strings.TrimSpace(how)
		k, ok := ahkNames[name]
		if !ok {
			switch name {
			case "fwdkey", "backkey", "leftkey", "rightkey": // опечатка в скрипте: имя переменной внутри кавычек. AutoHotkey такую клавишу не нажимает
				continue
			case "pgup", "pgdn", "i", "o": // наклон и приближение макрос держит сам
				continue
			}
			return errors.New("не знаю клавишу " + name)
		}
		var err error
		switch how {
		case "down", "up":
			err = r.g.key(k, how == "down")
		case "":
			err = r.g.tap(k, 1)
		default:
			n, bad := strconv.Atoi(how)
			if bad != nil || n < 0 || n > 20 {
				return errors.New("непонятное нажатие " + how)
			}
			err = r.g.tap(k, n)
		}
		if err != nil {
			return err
		}
	}
}

// --- счёт ---

type ahkExpr func(r *ahkRun) ahkVal

func ahkNum(v ahkVal) float64 {
	switch v := v.(type) {
	case float64:
		return v
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f
	}
	return 0
}

func ahkText(v ahkVal) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func ahkTrue(v ahkVal) bool {
	if s, ok := v.(string); ok {
		return s != "" && s != "0"
	}
	return ahkNum(v) != 0
}

func ahkSame(a, b ahkVal) bool {
	x, okX := a.(float64)
	y, okY := b.(float64)
	if okX && okY {
		return x == y
	}
	return strings.EqualFold(ahkText(a), ahkText(b))
}

func ahkBool(b bool) ahkVal {
	if b {
		return 1.0
	}
	return 0.0
}

var ahkLevels = [][]string{{"||", "or"}, {"&&", "and"}, {"=", "==", "!="}, {"<", ">", "<=", ">="}, {""}, {"+", "-"}, {"*", "/", "//"}}

func (p *ahkParser) expr() ahkExpr {
	cond := p.level(0)
	if !p.eat("?") {
		return cond
	}
	yes := p.expr()
	p.want(":")
	no := p.expr()
	return func(r *ahkRun) ahkVal {
		if ahkTrue(cond(r)) {
			return yes(r)
		}
		return no(r)
	}
}

func (p *ahkParser) level(n int) ahkExpr {
	if n == len(ahkLevels) {
		return p.power()
	}
	a := p.level(n + 1)
	if ahkLevels[n][0] == "" { // строки склеиваются, если просто стоят рядом
		for t := p.now(); t.gap && (t.kind == 's' || t.kind == 'n' || t.kind == 'i' && t.text != "and" && t.text != "or" || p.is("(")); t = p.now() {
			x, y := a, p.level(n+1)
			a = func(r *ahkRun) ahkVal { return ahkText(x(r)) + ahkText(y(r)) }
		}
		return a
	}
	for {
		op := ""
		for _, s := range ahkLevels[n] {
			if p.is(s) || p.word(s) {
				op = s
			}
		}
		if op == "" {
			return a
		}
		p.i++
		x, y := a, p.level(n+1)
		a = func(r *ahkRun) ahkVal {
			u := x(r)
			switch op {
			case "||", "or":
				return ahkBool(ahkTrue(u) || ahkTrue(y(r)))
			case "&&", "and":
				return ahkBool(ahkTrue(u) && ahkTrue(y(r)))
			}
			v := y(r)
			f, g := ahkNum(u), ahkNum(v)
			switch op {
			case "=", "==":
				return ahkBool(ahkSame(u, v))
			case "!=":
				return ahkBool(!ahkSame(u, v))
			case "<":
				return ahkBool(f < g)
			case ">":
				return ahkBool(f > g)
			case "<=":
				return ahkBool(f <= g)
			case ">=":
				return ahkBool(f >= g)
			case "+":
				return f + g
			case "-":
				return f - g
			case "*":
				return f * g
			case "/":
				return f / g
			}
			return math.Trunc(f / g)
		}
	}
}

func (p *ahkParser) power() ahkExpr {
	a := p.unary()
	if !p.eat("**") {
		return a
	}
	b := p.power()
	return func(r *ahkRun) ahkVal { return math.Pow(ahkNum(a(r)), ahkNum(b(r))) }
}

func (p *ahkParser) unary() ahkExpr {
	switch {
	case p.eat("-"):
		a := p.power()
		return func(r *ahkRun) ahkVal { return -ahkNum(a(r)) }
	case p.is("!") || p.word("not"):
		p.i++
		a := p.unary()
		return func(r *ahkRun) ahkVal { return ahkBool(!ahkTrue(a(r))) }
	case p.eat("("):
		a := p.expr()
		p.want(")")
		return a
	}
	t := p.now()
	p.i++
	switch t.kind {
	case 'n':
		return func(*ahkRun) ahkVal { return t.num }
	case 's':
		return func(*ahkRun) ahkVal { return t.text }
	case 'i':
		if !p.is("(") || p.now().gap {
			return func(r *ahkRun) ahkVal {
				if v, ok := r.vars[t.text]; ok {
					return v
				}
				return ""
			}
		}
		p.i++
		var args []ahkExpr
		for !p.eat(")") {
			args = append(args, p.expr())
			if !p.is(")") {
				p.want(",")
			}
		}
		f, ok := ahkMath[t.text]
		if !ok || len(args) < 1 || len(args) > 2 {
			p.fail("не знаю " + t.text)
		}
		return func(r *ahkRun) ahkVal {
			v := []float64{0, 0}
			for i, a := range args {
				v[i] = ahkNum(a(r))
			}
			return f(v[0], v[1])
		}
	}
	p.i--
	p.fail("непонятное значение " + t.text)
	return nil
}

var ahkMath = map[string]func(a, b float64) float64{
	"sqrt": func(a, _ float64) float64 { return math.Sqrt(a) }, "abs": func(a, _ float64) float64 { return math.Abs(a) },
	"floor": func(a, _ float64) float64 { return math.Floor(a) }, "ceil": func(a, _ float64) float64 { return math.Ceil(a) },
	"round": func(a, _ float64) float64 { return math.Round(a) }, "mod": math.Mod, "min": math.Min, "max": math.Max,
	"sin": func(a, _ float64) float64 { return math.Sin(a) }, "cos": func(a, _ float64) float64 { return math.Cos(a) },
}
