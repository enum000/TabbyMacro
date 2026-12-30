package main

import (
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/image/font/opentype"
)

// Проверяет, что у каждой надписи программы есть английский перевод. Надписи собирает сам: из Go, из скриптов меню и из index.html.

var (
	verbs  = regexp.MustCompile(`%[-+#0-9.]*[a-zA-Z]`)
	holes  = regexp.MustCompile(`(%s)+`)
	markup = regexp.MustCompile(`(?s)<!--.*?-->|<[^>]*>`)
	attr   = regexp.MustCompile(`(?:title|aria-label|placeholder|alt)="([^"]*)"`)
)

// phrase приводит надпись к виду из словаря: вместо подставляемого стоит %s.
func phrase(s string) string {
	return strings.TrimSpace(holes.ReplaceAllString(s, "%s"))
}

type said struct{ at, text string }

func goPhrases(t *testing.T, file string) (out []said) {
	set := gotoken.NewFileSet()
	f, err := parser.ParseFile(set, file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	add := func(n ast.Node, s string) {
		if cyrillic(s) {
			out = append(out, said{file + ":" + strconv.Itoa(set.Position(n.Pos()).Line), phrase(s)})
		}
	}
	lit := func(e ast.Expr) (string, bool) {
		b, ok := e.(*ast.BasicLit)
		if !ok || b.Kind != gotoken.STRING {
			return "", false
		}
		s, _ := strconv.Unquote(b.Value)
		return strings.ReplaceAll(verbs.ReplaceAllString(strings.ReplaceAll(s, "%%", "\x00"), "%s"), "\x00", "%"), true
	}
	var walk func(n ast.Node) bool
	walk = func(n ast.Node) bool {
		switch e := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.CallExpr: // журнал на диске и чёрный ящик человек в меню не видит
			if f, ok := e.Fun.(*ast.SelectorExpr); ok && slices.Contains([]string{"note", "line"}, f.Sel.Name) {
				return false
			}
		case *ast.BinaryExpr:
			if e.Op != gotoken.ADD {
				return true
			}
			text, any := "", false
			var flat func(x ast.Expr)
			flat = func(x ast.Expr) {
				if b, ok := x.(*ast.BinaryExpr); ok && b.Op == gotoken.ADD {
					flat(b.X)
					flat(b.Y)
				} else if s, ok := lit(x); ok {
					text, any = text+s, true
				} else {
					text += "%s"
					ast.Inspect(x, walk)
				}
			}
			flat(e)
			if any {
				add(e, text)
			}
			return false
		case *ast.BasicLit:
			if s, ok := lit(e); ok {
				add(e, s)
			}
		}
		return true
	}
	ast.Inspect(f, walk)
	return out
}

// jsPhrases — короткий разбор скрипта: строки, шаблоны со вложенными выражениями, а примечания и регулярные выражения мимо.
func jsPhrases(file, src string) (out []said) {
	r := []rune(src)
	line := func(i int) string { return file + ":" + strconv.Itoa(1+strings.Count(string(r[:i]), "\n")) }
	var code func(i int, inner bool) int
	add := func(i, end int, s string, before rune) {
		if before == '+' {
			s = "%s" + s
		}
		for end < len(r) && unicode.IsSpace(r[end]) {
			end++
		}
		if end < len(r) && r[end] == '+' {
			s += "%s"
		}
		if cyrillic(s) {
			out = append(out, said{line(i), phrase(s)})
		}
	}
	code = func(i int, inner bool) int {
		before, depth := rune('('), 0
		for i < len(r) {
			c := r[i]
			switch {
			case unicode.IsSpace(c):
				i++
				continue
			case c == '/' && r[i+1] == '/':
				for i < len(r) && r[i] != '\n' {
					i++
				}
				continue
			case c == '/' && r[i+1] == '*':
				for !(r[i] == '*' && r[i+1] == '/') || r[i-1] == '/' {
					i++
				}
				i += 2
				continue
			case c == '/' && strings.ContainsRune("(,=[:!&|?{;>", before):
				for i++; r[i] != '/'; i++ {
					if r[i] == '\\' {
						i++
					} else if r[i] == '[' {
						for r[i] != ']' {
							i++
						}
					}
				}
			case c == '\'' || c == '"':
				from, s := i, ""
				for i++; r[i] != c; i++ {
					if r[i] == '\\' {
						i++
					}
					s += string(r[i])
				}
				add(from, i+1, strings.ReplaceAll(s, "$1", "%s"), before)
			case c == '`':
				from, s := i, ""
				for i++; r[i] != '`'; i++ {
					if r[i] == '$' && r[i+1] == '{' {
						i = code(i+2, true)
						s += "%s"
						continue
					}
					s += string(r[i])
				}
				add(from, i+1, s, before)
			case c == '{':
				depth++
			case c == '}':
				if depth == 0 && inner {
					return i
				}
				depth--
			}
			before = r[i]
			i++
		}
		return i
	}
	code(0, false)
	return out
}

func htmlPhrases(file, src string) (out []said) {
	add := func(s string) {
		if cyrillic(s) {
			out = append(out, said{file, strings.Join(strings.Fields(s), " ")})
		}
	}
	for _, m := range attr.FindAllStringSubmatch(src, -1) {
		add(m[1])
	}
	for _, s := range markup.Split(src, -1) {
		add(s)
	}
	return out
}

func allPhrases(t *testing.T) (out []said) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			out = append(out, goPhrases(t, f)...)
		}
	}
	files, _ = filepath.Glob("web/*.js")
	files = append(files, "web/index.html")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(f, ".js") {
			out = append(out, jsPhrases(f, string(b))...)
		} else {
			out = append(out, htmlPhrases(f, string(b))...)
		}
	}
	slices.SortStableFunc(out, func(a, b said) int { return strings.Compare(filepath.Dir(a.at), filepath.Dir(b.at)) })
	return out
}

// quiet — надписи, которые человек в программе не видит: имена файлов и папок, метки в чёрном ящике.
var quiet = []string{"маршруты", "проба", "Данные макроса", "Данные макроса Natro", "чёрный ящик", "без входа", "со входом", "снимки", "дороги", "токены", "сам играю",
	"для обучения", "застревания", "дожим", "дожим2", "память", "улей", "-поле", "Набор записан:", "новая.exe", "прежняя.exe", "обновление", "Русский", "и", "до", "на"}

var onDisk = regexp.MustCompile(`\.(png|jpg|json|txt|dat|сломан|удалён|новый|старый)$`)

// TestEnglish: у каждой надписи есть перевод, в переводе столько же подстановок и нет русских букв.
func TestEnglish(t *testing.T) {
	d := theWords()
	for _, s := range allPhrases(t) {
		text := strings.TrimRight(s.text, "\u200b")
		if slices.Contains(quiet, text) || onDisk.MatchString(text) {
			continue
		}
		if _, ok := d.words[text]; !ok {
			t.Errorf("%s: нет перевода, допиши в web/en.json: %q", s.at, text)
		}
	}
	paths := []string{"“Данные макроса”", "“для обучения”", "“застрял.png”", "“проверка.png”"} // так они лежат на диске
	english.Store(true)
	defer english.Store(false)
	for from, to := range d.words {
		if _, own := d.words[upper(from)]; own {
			continue
		}
		if from = strings.ReplaceAll(from, "%s", "7"); tr(upper(from)) != upper(strings.ReplaceAll(to, "%s", "7")) {
			t.Errorf("с большой буквы переводится иначе: %q: %q", upper(from), tr(upper(from)))
		}
	}
	for from, to := range d.words {
		left := to
		for _, p := range paths {
			left = strings.ReplaceAll(left, p, "")
		}
		if cyrillic(left) {
			t.Errorf("в переводе остался русский: %q", to)
		}
		if strings.Count(from, "%s") != strings.Count(to, "%s") {
			t.Errorf("подстановок не поровну: %q и %q", from, to)
		}
	}
}

func TestTr(t *testing.T) {
	english.Store(true)
	defer english.Store(false)
	for from, to := range map[string]string{
		"Pine Tree":            "Pine Tree",
		"Ещё 5:00, рюкзак 40%": "5:00 left, backpack 40%",
		"214,6 млрд":           "214.6B",
		"Этап 2 из 5. От пушки до поля Pine Tree": "Stage 2 of 5. From the cannon to Pine Tree",
		"Не запустился: сначала выбери поле":      "Didn't start: choose a field first",
		"Сначала выбери поле":                     "Choose a field first",
		"Token Link, Мёд ×3, Добыча":              "Token Link, Honey ×3, Loot",
		"Упрись в обе стенки. Камера только на Б и Ю\n0:12 · Задел стенку? Жми F1 · Отмечено 3": "Press against both walls. Turn the camera only with , and .\n0:12 · Bumped a wall? Hit F1 · Marked 3",
		"Сбор: не вышло, Клей: инвентарь не открылся. Попробую позже":                           "Collect: didn't work, Glue: the inventory didn't open. I'll try later",
		"Мёд: будет готово через 1 ч 05 мин":                                                    "Honey: ready in 1 h 05 min",
		"Своё поле": "Своё поле", // название от человека
	} {
		if got := tr(from); got != to {
			t.Errorf("%q: %q, нужно %q", from, got, to)
		}
	}
	// словарь одинаковый у программы и меню, а язык никогда не попадает в сам журнал
	if v := describe(State{Mode: "idle"}, myData{hive: 6, roads: map[int]Route{6: {}}, field: "Rose", inCircle: 1}, true, "more"); v.buttons[0].label != "Start F1" || cyrillic(v.sub) {
		t.Errorf("остров не перевёлся: %+v", v)
	}
}

// TestEyesFit: английские подписи помещаются в окошко «Что видит макрос».
func TestEyesFit(t *testing.T) {
	english.Store(true)
	defer english.Store(false)
	p := newPainter(1)
	for _, s := range []string{"Полон на 100%", "Растёт, жду пчёл", "Стоит на месте, жду пчёл", "Пчёлы сдают", "Меню закрыто", "Не прочитал", "Строки не видно", "Вижу, число не прочитал", "Ищу только на поле",
		"Вижу, до него 120 студов", "Смотрю по дороге", "Узнаю на 100%", "Не узнаю", "Ещё не записан", "Похож на 100%", "123,4 млрд"} {
		if w := p.width(p.sub, tr(s)); w > eyesW-2*eyesPad-thumbW-23 {
			t.Errorf("%q не помещается: %.0f", tr(s), w)
		}
	}
	for _, f := range [][]byte{ttfText, ttfBold} { // все буквы перевода есть в шрифте острова
		face, _ := opentype.Parse(f)
		for _, to := range theWords().words {
			for _, r := range to {
				if i, _ := face.GlyphIndex(nil, r); i == 0 && r != '\n' {
					t.Errorf("в шрифте нет %q", r)
				}
			}
		}
	}
	if v := describe(State{Mode: "idle"}, myData{}, true, "more"); slices.ContainsFunc(v.fields, func(b islandButton) bool { return cyrillic(b.label) }) {
		t.Errorf("кнопки острова не перевелись: %v", v.fields)
	}
}

// Новому человеку сразу включается умный рисунок, а прежний выбор остаётся.
func TestWelcome(t *testing.T) {
	defer english.Store(false)
	s := Store{t.TempDir()}
	if err := newEngine(nil, s).welcome("en"); err != nil {
		t.Fatal(err)
	}
	c := s.config()
	if c.Lang != "en" || !c.smart("Pine Tree") || !c.smart("Clover") {
		t.Errorf("язык %q, рисунок %q", c.Lang, c.Pattern)
	}
	c.PerField = map[string]FieldSet{"Clover": {Pattern: "stationary"}}
	if c.smart("Clover") {
		t.Error("выбранный рисунок не слушается")
	}
	old := Store{t.TempDir()}
	os.WriteFile(old.cfgPath(), []byte(`{"hive":3,"pattern":"natro"}`), 0o644)
	if c := newEngine(nil, old).Config(); c.smart("Pine Tree") {
		t.Error("прежние настройки поменялись")
	}
}

func TestFirstLang(t *testing.T) {
	defer english.Store(false)
	s := Store{t.TempDir()}
	os.WriteFile(s.cfgPath(), []byte(`{"hive":3}`), 0o644) // настройки прежних версий
	if l := firstLang(s.dir); l != "ru" {
		t.Errorf("прежние настройки открылись на %s", l)
	}
	e := newEngine(nil, s)
	if err := e.setLang("en"); err != nil || !english.Load() || firstLang(s.dir) != "en" || s.config().Hive != 3 {
		t.Errorf("язык не запомнился: %v", err)
	}
}
