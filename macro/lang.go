package main

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

// Язык программы. Внутри всё остаётся по-русски: журнал на диске, ошибки, состояние. Переводится только то, что человек видит,
// прямо перед показом: здесь остров и окошки поверх игры, а в web/lang.js само меню. Словарь один на всех, web/en.json; %s в нём
// значит «что угодно». Новую надпись нужно дописать туда, иначе TestEnglish назовёт её.

var english atomic.Bool

type template struct {
	parts []string // куски между %s
	to    string
	size  int
	loose bool // «это и то» подходит почти ко всему, поэтому только в последнюю очередь
}

var looseWords = []string{"и", "до"}

type dictionary struct {
	words map[string]string
	forms []template // самые подробные первыми
}

var theWords = sync.OnceValue(func() (d dictionary) {
	b, err := web.ReadFile("web/en.json")
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(b, &d.words); err != nil {
		panic("web/en.json: " + err.Error())
	}
	for from, to := range d.words {
		if strings.Contains(from, "%s") {
			d.forms = append(d.forms, template{strings.Split(from, "%s"), to, len(strings.ReplaceAll(from, "%s", "")), slices.Contains(looseWords, strings.Trim(from, "%s "))})
		}
	}
	slices.SortFunc(d.forms, func(a, b template) int {
		if a.size != b.size {
			return b.size - a.size
		}
		return strings.Compare(strings.Join(a.parts, ""), strings.Join(b.parts, ""))
	})
	return d
})

var (
	comma     = regexp.MustCompile(`^\d+,\d+$`)
	breaks    = []string{"\n", " · ", ". ", "; ", ": ", ", ", " ×"}
	trMu      sync.Mutex
	trKnown   = map[string]string{}
	trKnownIn = 4000 // часы и числа всё время новые, поэтому память о переводах не растёт без конца
)

// cyrillic: есть ли что переводить. Кавычки тоже русские.
func cyrillic(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r == '«' || unicode.Is(unicode.Cyrillic, r) })
}

// tr переводит надпись на язык, который выбрал человек.
func tr(s string) string {
	if !english.Load() || !cyrillic(s) && !comma.MatchString(s) {
		return s
	}
	trMu.Lock()
	defer trMu.Unlock()
	if t, ok := trKnown[s]; ok {
		return t
	}
	if len(trKnown) > trKnownIn {
		clear(trKnown)
	}
	t := theWords().say(s)
	trKnown[s] = t
	return t
}

func (d dictionary) say(s string) string {
	if comma.MatchString(s) {
		return strings.Replace(s, ",", ".", 1)
	}
	text := strings.TrimSpace(s)
	if !cyrillic(text) {
		return s
	}
	at := strings.Index(s, text)
	return s[:at] + d.phrase(text) + s[at+len(text):]
}

func (d dictionary) phrase(s string) string {
	small := s // ошибки внутри пишутся с маленькой буквы, а показываются с большой
	if r, n := utf8.DecodeRuneInString(s); unicode.IsUpper(r) {
		small = string(unicode.ToLower(r)) + s[n:]
	}
	if t, ok := d.words[s]; ok {
		return t
	}
	if t, ok := d.words[small]; ok {
		return upper(t)
	}
	if t, ok := d.fit(s, small, false); ok {
		return t
	}
	for _, sep := range breaks {
		if strings.Contains(s, sep) {
			all := strings.Split(s, sep)
			for i := range all {
				all[i] = d.say(all[i])
			}
			return strings.Join(all, sep)
		}
	}
	t, _ := d.fit(s, small, true)
	return t
}

// fit ищет подходящий образец с %s. Не нашёл: отдаёт надпись как есть.
func (d dictionary) fit(s, small string, loose bool) (string, bool) {
	for _, f := range d.forms {
		if f.loose != loose {
			continue
		}
		got, ok := f.match(s)
		big := false
		if !ok && small != s {
			got, ok = f.match(small)
			big = ok
		}
		if ok {
			out := strings.Split(f.to, "%s")
			for i, g := range got {
				out[i] += d.say(g)
			}
			if t := strings.Join(out, ""); !big {
				return t, true
			} else {
				return upper(t), true
			}
		}
	}
	return s, false
}

// match достаёт из надписи то, что стоит на местах %s.
func (f template) match(s string) (got []string, ok bool) {
	last := len(f.parts) - 1
	if strings.Contains(s, "\n") && !strings.Contains(strings.Join(f.parts, ""), "\n") { // строки переводятся по одной
		return nil, false
	}
	if len(s) < f.size || !strings.HasPrefix(s, f.parts[0]) || !strings.HasSuffix(s, f.parts[last]) {
		return nil, false
	}
	s = s[len(f.parts[0]) : len(s)-len(f.parts[last])]
	for _, p := range f.parts[1:last] {
		i := strings.Index(s, p)
		if i < 0 {
			return nil, false
		}
		got, s = append(got, s[:i]), s[i+len(p):]
	}
	return append(got, s), true
}

// inWords переводит всё, что написано на острове.
func (v islandView) inWords() islandView {
	if !english.Load() {
		return v
	}
	v.title, v.sub, v.next, v.brief = tr(v.title), tr(v.sub), tr(v.next), tr(v.brief)
	name := func(list []islandButton) []islandButton {
		list = slices.Clone(list)
		for i, b := range list {
			label, key := cutKey(b.label)
			if list[i].label = tr(label); key != "" {
				list[i].label += " " + key
			}
		}
		return list
	}
	v.buttons, v.fields = name(v.buttons), name(v.fields)
	return v
}

func langIn(c Config) string {
	if c.Lang == "en" {
		return "en"
	}
	return "ru"
}

// firstLang — на каком языке открыться. Пока человек не выбрал сам, решает язык Windows; кто пользовался программой раньше,
// остаётся на русском.
func firstLang(dir string) string {
	b, err := os.ReadFile(Store{dir}.cfgPath())
	if err != nil {
		if systemRussian() {
			return "ru"
		}
		return "en"
	}
	var c Config
	json.Unmarshal(b, &c)
	return langIn(c)
}

// welcome — настройки для первого запуска: язык Windows и умный рисунок на всех полях. У тех, у кого настройки уже есть,
// ничего не меняется.
func (e *Engine) welcome(lang string) error {
	c := e.Config()
	c.Lang, c.Pattern = lang, "smart"
	return e.SetConfig(c)
}

// setLang меняет язык и запоминает его.
func (e *Engine) setLang(lang string) error {
	c := e.Config()
	c.Lang, c.Greeted = lang, true
	return e.SetConfig(c)
}

// serveWords отдаёт меню язык и словарь. Просить их до входа можно: окно входа тоже переводится.
func serveWords(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if !english.Load() {
		w.Write([]byte("const lang = 'ru', words = {}\n"))
		return
	}
	b, _ := web.ReadFile("web/en.json")
	w.Write([]byte("const lang = 'en', words = "))
	w.Write(b)
}
