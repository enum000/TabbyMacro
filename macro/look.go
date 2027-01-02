package main

import (
	"embed"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// Остров — маленькая панель поверх игры. Здесь то, что на нём написано и как он рисуется;
// само окно живёт в island_windows.go.

//go:embed font/text.ttf
var ttfText []byte

//go:embed font/bold.ttf
var ttfBold []byte

type tone int

const (
	calm     tone = iota // макрос отдыхает
	handsOff             // мышь и клавиши занял макрос
	yourTurn             // ходит человек
	waiting              // нужно кликнуть по игре
	broken               // ошибка
)

var toneColor = map[tone]color.RGBA{
	calm:     {255, 194, 60, 255},
	handsOff: {255, 194, 60, 255},
	yourTurn: {74, 214, 126, 255},
	waiting:  {255, 176, 46, 255},
	broken:   {255, 98, 84, 255},
}

type islandButton struct {
	id, label string
	main      bool
	done      bool   // с галочкой: уже записано или уже открыто
	glyph     string // кнопка-значок без подписи: pause, play, stop, more
}

type islandView struct {
	key     string // при смене ключа содержимое плавно проявляется
	tone    tone
	pic     string // поле, чья картинка стоит слева; пусто — значок состояния
	title   string
	sub     string
	next    string  // нижняя строка: что будет дальше
	brief   string  // она же покороче, если целиком не помещается
	rate    string  // крупное число справа, к нему подпись «в час»
	part    float64 // полоска внизу: сколько прошло времени на поле; меньше нуля — не показывать
	buttons []islandButton
	fields  []islandButton
	cols    int  // сколько кнопок в ряду, 0 — как удобнее
	wide    bool // текст всё время меняется, а ширина острова должна стоять на месте
}

var fieldNames = []string{"Sunflower", "Dandelion", "Mushroom", "Blue Flower", "Clover", "Strawberry", "Spider", "Bamboo", "Pineapple",
	"Stump", "Cactus", "Pumpkin", "Pine Tree", "Rose", "Mountain Top", "Coconut", "Pepper"}

func plural(n int, one, few, many string) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return one
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return few
	}
	return many
}

// myData — что уже записано и выбрано.
type myData struct {
	routes   []Route       // дороги до полей
	roads    map[int]Route // дороги от ульев до угла
	hive     int           // выбранный улей
	inCircle int           // сколько полей сейчас выбрано и записано
	field    string        // выбранное поле
	many     bool          // ходить по нескольким полям
	noBack   string        // поле в круге, с которого ещё нет дороги домой
	eyes     bool          // окошко «Что видит макрос» открыто
	tokens   bool          // окошко «Токены» открыто
	noHome   bool          // нет дороги от угла к выбранному улью
	backs    map[string]bool
}

// describe решает, что показать человеку прямо сейчас. pick — открытый выбор: "more", "field", "hive", "stages…" или пусто.
func describe(s State, my myData, game bool, pick string) islandView {
	v := look(s, my, game, pick)
	if pick == "more" {
		v.key, v.fields, v.cols = v.key+"+more", more(s, my, game), 3
	}
	if natroOnly { // записывать здесь нечего
		rec := func(b islandButton) bool {
			for _, id := range []string{"redo", "again", "back", "whole:", "pickstages", "retry"} {
				if strings.HasPrefix(b.id, id) {
					return true
				}
			}
			return false
		}
		v.buttons, v.fields = slices.DeleteFunc(v.buttons, rec), slices.DeleteFunc(v.fields, rec)
	}
	if s.Shared {
		at := s.LastAt
		if s.Mode != "idle" {
			at = s.At
		}
		common := func(b islandButton) bool { // общие дороги переписывает только создатель
			if strings.HasPrefix(b.id, "redo:") {
				n, _ := stageOf(strings.TrimPrefix(b.id, "redo:"))
				return n == stOut || n == stHome
			}
			return b.id == "redo" && (at == stOut || at == stHome) || b.id == "again" && s.LastHive > 0 && !s.LastBack
		}
		v.buttons, v.fields = slices.DeleteFunc(v.buttons, common), slices.DeleteFunc(v.fields, common)
	}
	return v.inWords()
}

var stopGlyph, moreGlyph = islandButton{id: "stop", glyph: "stop", main: true}, islandButton{id: "more", glyph: "more"}

// more — всё, что нужно не каждый раз, спрятано под кнопкой с тремя точками.
func more(s State, my myData, game bool) (out []islandButton) {
	add := func(id, label string) { out = append(out, islandButton{id: id, label: label}) }
	if s.Mode != "idle" {
		if s.At > 0 && s.Mode != "record" {
			add("redo", "Переписать этап")
		}
	} else if game {
		add("pick", "Поле")
		add("pickhive", "Улей "+itoa(my.hive))
		if len(my.routes) > 0 {
			add("pickstages", "Этапы пути")
		}
		if my.inCircle > 0 && (my.noBack != "" || my.noHome) {
			add("back", "Записать путь домой")
		}
	}
	if game {
		out = append(out, islandButton{id: "tokens", label: "Окно токенов", done: my.tokens}, islandButton{id: "eyes", label: "Глаза макроса", done: my.eyes})
	}
	if s.Mode == "idle" && game {
		add("snap", "Снимок F4")
	}
	add("window", "Открыть меню")
	if s.Mode == "idle" {
		add("exit", "Закрыть макрос")
	}
	return out
}

// guide — что делать человеку на каждом этапе записи: само действие и одна подсказка к нему.
func guide(step int, field string) (title, hint string) {
	switch step {
	case stOut:
		return "Упрись в угол у пушки", "Сразу в обе стенки. Камеру не крути"
	case stWall:
		return "Упрись в угол поля " + field, "Сразу в две стенки. Камеру не крути"
	case stCannon:
		return "Вернись в угол у пушки", "Упрись в обе стенки. Камера только на Б и Ю"
	case stHome:
		return "Встань на свой улей", "Камеру не крути, E не нажимай"
	}
	return "Встань в центр поля " + field, "Камера только на Б и Ю, мышкой нельзя"
}

// runNow — что макрос делает прямо сейчас: само дело и подробность к нему.
func runNow(s State) (title, sub string) {
	bag := ""
	if s.Bag >= 0 {
		bag = "рюкзак " + itoa(int(s.Bag*100+.5)) + "%"
	}
	sub = s.Act
	switch {
	case s.Phase == "pause":
		return "Пауза", "Стою на месте"
	case s.Homing:
		title, sub = "Возвращаюсь в улей", "Ресетом, жду персонажа"
	case s.Selling && s.Full:
		title, sub = "Сдаю шар", "Считаю, сколько в нём пыльцы"
		if s.Balloon > 0 {
			sub = "Осталось " + big(s.Balloon)
			if s.BalloonEta > 0 {
				sub = "Ещё " + clock(s.BalloonEta) + ", осталось " + big(s.Balloon)
			}
		}
	case s.Selling:
		title, sub = "Сдаю мёд", upper(bag)
		if s.Honey > 0 {
			sub = "Пчёлы доносят остаток"
		}
	case s.FieldMax > 0:
		title = "Фармлю " + s.Field
		switch {
		case s.Leaving:
			sub = "Заканчиваю рисунок"
		case s.LeaveWhy == "bag" && s.LeaveIn < 60:
			sub = "Ещё меньше минуты"
		case s.LeaveWhy == "bag": // это прикидка, поэтому без секунд
			sub = "Ещё примерно " + itoa((s.LeaveIn+30)/60) + " мин"
		default:
			sub = "Ещё " + clock(s.LeaveIn)
		}
		if bag != "" {
			sub += ", " + bag
		}
	case s.Task != "":
		title = s.Task
	case (s.At == stOut || s.At == stField) && s.Field != "":
		title = "Иду на " + s.Field
	case s.At > 0:
		title = "Возвращаюсь в улей"
	case s.Field != "":
		title = s.Field
	default:
		title = "Начинаю"
	}
	switch {
	case s.Halting:
		title, sub = "Останавливаюсь", "Отпускаю клавиши"
	case s.Hitch != "":
		sub = s.Hitch
	case s.Paused:
		sub = "Сейчас встану на паузу"
	case s.RunSec < 6:
		sub = "Не трогай мышь и клавиши"
	}
	if sub == "" {
		sub = "Собираюсь дальше"
	}
	return title, sub
}

// runNext — что будет дальше. Во время проверки вместо этого видно, сколько её уже прошло.
func runNext(s State) (next, brief string) {
	switch {
	case s.Check == "super" && s.Super != nil && s.Super.Of > 0:
		return "Супер-чек: " + itoa(s.Super.Done) + " из " + itoa(s.Super.Of), ""
	case s.Check == "exam" && s.Exam != nil:
		return "Экзамен дорог: " + itoa(s.Exam.N) + " из " + itoa(s.Exam.Of), ""
	case len(s.Next) == 0 || s.Phase == "pause":
		return "", ""
	case len(s.Next) == 1:
		return "Дальше: " + s.Next[0], ""
	}
	return "Дальше: " + s.Next[0] + ", потом " + s.Next[1], "Дальше: " + s.Next[0]
}

func look(s State, my myData, game bool, pick string) islandView {
	v := islandView{part: -1, sub: s.Text}
	stop := islandButton{id: "stop", label: "Стоп F3"}
	if s.Phase == "wait" && s.Mode != "idle" {
		v.key, v.tone, v.title, v.sub = "wait", waiting, "Кликни по игре", "Иначе макрос не может нажимать клавиши"
		v.buttons = []islandButton{stop}
		return v
	}
	switch s.Mode {
	case "record":
		if s.Phase != "you" {
			v.key, v.tone, v.title, v.sub, v.buttons = "prep", handsOff, "Готовлю запись", "Не трогай мышь и клавиши", []islandButton{stop}
			return v
		}
		step := s.Step
		if step == 0 && s.Hive > 0 {
			step = stOut
		}
		v.key, v.tone, v.wide = "walk"+itoa(step), yourTurn, true
		v.title, v.sub = guide(step, s.Field)
		if s.OneWall {
			v.key, v.tone = "onewall", waiting // другим цветом, чтобы заметили
			v.title, v.sub = "Здесь только одна стенка", "Иди вдоль неё до угла. Угла нет? Жми F2 ещё раз"
		}
		v.sub += "\n" + clock(s.RecSec) + " · Задел стенку? Жми F1"
		if s.Walls > 0 {
			v.sub += " · Отмечено " + itoa(s.Walls)
		}
		v.buttons = []islandButton{{id: "finish", label: "Готово F2", main: true}, {id: "stop", label: "Отмена F3"}}
		return v
	case "try":
		v.key, v.tone, v.title, v.sub, v.wide, v.pic = "try", handsOff, "Проверяю путь", "Не трогай мышь и клавиши", true, s.Field
		if s.At > 0 {
			v.sub = stageName(s.At, s.Field, my.hive)
		}
		v.buttons = []islandButton{stopGlyph, moreGlyph}
		return v
	case "run":
		v.key, v.tone, v.wide, v.pic = "run", handsOff, true, s.Field
		if s.PerHour > 0 {
			v.rate = big(s.PerHour)
		}
		pause := islandButton{id: "pause", glyph: "pause"}
		v.title, v.sub = runNow(s)
		v.next, v.brief = runNext(s)
		if s.Paused {
			pause.glyph = "play"
		}
		if s.FieldMax > 0 {
			v.part = 1
			if all := s.FieldSec + s.LeaveIn; all > 0 && !s.Leaving {
				v.part = float64(s.FieldSec) / float64(all)
			}
		}
		v.buttons = []islandButton{pause, stopGlyph, moreGlyph}
		return v
	}
	v.tone = calm
	switch {
	case !game:
		v.key, v.title, v.sub = "nogame", "Открой Bee Swarm", "Я сразу появлюсь в игре"
		v.buttons = []islandButton{{id: "window", label: "Меню"}, moreGlyph}
	case pick == "hive":
		v.key, v.title, v.sub = "hive", "Какой у тебя улей?", "Шестой у красной пушки, дальше пятый и так далее"
		for n := 1; n <= hives; n++ {
			_, ok := my.roads[n]
			v.fields = append(v.fields, islandButton{id: "hive:" + itoa(n), label: "Улей " + itoa(n), done: ok, main: n == my.hive})
		}
		v.buttons = []islandButton{{id: "cancel", label: "Назад"}}
	case pick == "field":
		v.key, v.title, v.sub = "pick", "Где фармить?", "Дороги есть до всех полей"
		have := map[string]bool{}
		for _, r := range my.routes {
			have[r.Name] = true
		}
		for _, n := range fieldNames {
			v.fields = append(v.fields, islandButton{id: "field:" + n, label: n, done: have[n], main: n == my.field && !my.many})
			delete(have, n)
		}
		for _, r := range my.routes { // поля с названием от человека
			if have[r.Name] {
				v.fields = append(v.fields, islandButton{id: "field:" + r.Name, label: r.Name, done: true, main: r.Name == my.field && !my.many})
			}
		}
		v.buttons = []islandButton{{id: "cancel", label: "Назад"}}
	case s.Error != "":
		v.key, v.tone, v.title, v.sub = "error"+s.Error, broken, "Остановился", upper(s.Error)
		v.buttons = []islandButton{{id: "dismiss", label: "Понятно", main: true}}
		if s.Retry {
			v.buttons = []islandButton{{id: "retry", label: "Записать ещё раз", main: true}, {id: "dismiss", label: "Понятно"}}
		}
	case pick == "stages":
		v.key, v.title, v.sub, v.cols = "stages", "Этапы какого поля?", "Любой можно проверить и переписать", 4
		for _, r := range my.routes {
			v.fields = append(v.fields, islandButton{id: "stages:" + r.Name, label: r.Name})
		}
		v.buttons = []islandButton{{id: "cancel", label: "Назад"}}
	case strings.HasPrefix(pick, "stages:"):
		field := strings.TrimPrefix(pick, "stages:")
		v.key, v.pic, v.title, v.sub, v.cols = pick, field, field, "Первый и последний общие для всех полей", 2
		for n := stOut; n <= stHome; n++ {
			v.fields = append(v.fields, islandButton{id: "stage:" + itoa(n) + ":" + field, label: itoa(n) + ". " + stageName(n, field, my.hive), done: my.has(n, field)})
		}
		v.buttons = []islandButton{{id: "whole:" + field, label: "Переписать всё"}, {id: "pickstages", label: "Назад"}}
	case strings.HasPrefix(pick, "stage:"):
		n, field := stageOf(pick)
		v.key, v.title, v.sub = pick, itoa(n)+". "+stageName(n, field, my.hive), "Проверка дойдёт до конца этого этапа"
		v.buttons = []islandButton{{id: "check:" + pick, label: "Проверить", main: true}, {id: "redo:" + pick, label: "Переписать"}, {id: "stages:" + field, label: "Назад"}}
		if !my.has(n, field) {
			v.sub, v.buttons = "Ещё не записан", []islandButton{{id: "redo:" + pick, label: "Записать", main: true}, {id: "stages:" + field, label: "Назад"}}
		}
	case s.Last == "stopped" && s.LastAt > 0:
		v.key, v.title, v.sub = "stopped", "Остановлен", stageName(s.LastAt, s.LastName, my.hive)
		v.buttons = []islandButton{{id: "start", label: "Старт F1", main: true}, {id: "redo", label: "Переписать этап"}, {id: "dismiss", label: "Понятно"}}
	case s.Last != "" && s.LastBack && s.LastAt > 0:
		v.key, v.title, v.sub = "stage"+s.Last, "Этап записан", stageName(s.LastAt, s.LastName, my.hive)
		if s.Last == "tried" {
			v.title = "Персонаж там, где надо?"
			v.buttons = []islandButton{{id: "dismiss", label: "Да", main: true}, {id: "redo", label: "Нет, переписать"}}
		} else {
			v.buttons = []islandButton{{id: "check", label: "Проверить", main: true}, {id: "redo", label: "Заново"}, {id: "dismiss", label: "Потом"}}
		}
	case s.LastBack && s.Last == "recorded":
		v.key, v.title, v.sub = "back", "Путь домой записан", "Проверь: сходит туда и обратно"
		if s.Whole {
			v.pic, v.title = s.LastName, s.LastName+": путь записан"
		}
		v.buttons = []islandButton{{id: "try", label: "Проверить", main: true}, {id: "again", label: "Заново"}, {id: "dismiss", label: "Потом"}}
	case s.LastBack && s.Last == "tried":
		v.key, v.title, v.sub = "athome", "Дошёл домой?", "Персонаж должен стоять у твоего улья"
		v.buttons = []islandButton{{id: "start", label: "Да, фармить", main: true}, {id: "again", label: "Нет, заново"}, {id: "dismiss", label: "Потом"}}
	case s.Last == "recorded" && s.LastHive > 0:
		v.key, v.title, v.sub = "road", "Путь от улья "+itoa(s.LastHive)+" записан", "Проверь, дойдёт ли макрос до угла"
		v.buttons = []islandButton{{id: "try", label: "Проверить", main: true}, {id: "again", label: "Заново"}, {id: "dismiss", label: "Потом"}}
	case s.Last == "tried" && s.LastHive > 0:
		v.key, v.title, v.sub = "atcorner", "Персонаж в углу?", "Он должен упереться в обе стенки"
		v.buttons = []islandButton{{id: "pick", label: "Да, теперь поле", main: true}, {id: "again", label: "Нет, заново"}, {id: "dismiss", label: "Потом"}}
		if my.inCircle > 0 && s.LastHive == my.hive {
			v.buttons[0] = islandButton{id: "start", label: "Да, фармить", main: true}
		}
	case s.Last == "recorded":
		v.key, v.pic, v.title, v.sub = "recorded", s.LastName, s.LastName+": путь записан", "Проверь, туда ли он приводит"
		v.buttons = []islandButton{{id: "try", label: "Проверить", main: true}, {id: "again", label: "Заново"}, {id: "dismiss", label: "Потом"}}
	case s.Last == "snapped":
		v.key, v.title, v.sub = "snapped", "Снимок сохранён", upper(s.LastName)
		v.buttons = []islandButton{{id: "dismiss", label: "Понятно", main: true}, {id: "snap", label: "Ещё F4"}}
	case s.Last == "tried":
		v.key, v.pic, v.title, v.sub = "tried", s.LastName, "Это "+s.LastName+"?", "Персонаж должен стоять посреди поля"
		v.buttons = []islandButton{{id: "start", label: "Да, фармить", main: true}, {id: "again", label: "Нет, заново"}, {id: "dismiss", label: "Потом"}}
	default:
		v.key, v.title, v.sub, v.pic = "idle", my.field, "Готов", my.field
		start := islandButton{id: "start", label: "Старт F1", main: true, glyph: "play"}
		if _, ok := my.roads[my.hive]; !ok {
			v.pic, v.title, v.sub = "", "Какой у тебя улей?", "Выбери номер, дальше подскажу"
			start = islandButton{id: "pickhive", label: "Выбрать улей", main: true}
			if my.hive > 0 {
				v.title, v.sub = "Нет дорог от улья "+itoa(my.hive), "Они в меню, вкладка «Настройки»"
				start = islandButton{id: "window", label: "Открыть меню", main: true}
			}
		} else if my.inCircle == 0 && (my.field == "" || my.many) {
			v.pic, v.title, v.sub = "", "Где фармить?", "Выбери поле"
			start = islandButton{id: "pick", label: "Выбрать поле", main: true}
		} else if my.inCircle == 0 {
			v.sub = "Пути сюда ещё нет"
			start = islandButton{id: "field:" + my.field, label: "Записать путь", main: true}
		} else if my.many {
			v.title, v.sub = itoa(my.inCircle)+" "+plural(my.inCircle, "поле", "поля", "полей")+" по очереди", "Готов"
		}
		v.buttons = []islandButton{start, moreGlyph}
	}
	return v
}

// has — записан ли этап.
func (my myData) has(n int, field string) bool {
	switch n {
	case stOut:
		_, ok := my.roads[my.hive]
		return ok
	case stField:
		return slices.ContainsFunc(my.routes, func(r Route) bool { return r.Name == field })
	case stHome:
		return !my.noHome
	}
	return my.backs[field]
}

// stageOf разбирает «stage:4:Pine Tree».
func stageOf(id string) (int, string) {
	p := strings.SplitN(id, ":", 3)
	if len(p) < 3 || len(p[1]) != 1 {
		return 0, ""
	}
	return int(p[1][0] - '0'), p[2]
}

func upper(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return strings.ToUpper(string(r)) + s[n:]
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func clock(sec int) string {
	two := func(n int) string { return itoa(n/10) + itoa(n%10) }
	if sec >= 3600 {
		return itoa(sec/3600) + ":" + two(sec/60%60) + ":" + two(sec%60)
	}
	return itoa(sec/60) + ":" + two(sec%60)
}

// --- рисование ---

type painter struct {
	scale             float64
	title, sub, label font.Face
	rate              font.Face
	pics              map[string]*image.RGBA // картинки полей нужного размера
	back              *tviewBack             // готовая подложка окошка «Токены»
}

func newPainter(scale float64) *painter {
	face := func(ttf []byte, size float64) font.Face {
		f, err := opentype.Parse(ttf)
		if err != nil {
			panic(err)
		}
		fc, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size * scale, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			panic(err)
		}
		return fc
	}
	return &painter{scale: scale, title: face(ttfBold, 16), sub: face(ttfText, 13.5), label: face(ttfText, 14), rate: face(ttfBold, 23), pics: map[string]*image.RGBA{}}
}

type box struct{ x, y, w, h float64 }

func (b box) has(x, y float64) bool { return x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h }

type placed struct {
	islandButton
	box
}

type plan struct {
	w, h  float64 // размер острова без тени
	lines []string
	next  string // «Дальше», обрезанное до ширины острова
	hits  []placed
	text  box
	rate  box
	row   float64 // высота верхнего ряда, под ним открытый выбор
}

const shadow = 14.0 // поля вокруг острова под тень

// width считает ширину строки; цифры берутся одинаковыми, чтобы остров не дрожал вместе с часами.
func (p *painter) width(f font.Face, s string) float64 {
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '0'
		}
		return r
	}, s)
	return float64(font.MeasureString(f, s)) / 64 / p.scale
}

func (p *painter) wrap(s string, limit float64) []string {
	if head, rest, ok := strings.Cut(s, "\n"); ok {
		return append(p.wrap(head, limit), p.wrap(rest, limit)...)
	}
	var out []string
	line := ""
	for _, w := range strings.Fields(s) {
		if t := strings.TrimSpace(line + " " + w); line == "" || p.width(p.sub, t) <= limit {
			line = t
		} else {
			out = append(out, line)
			line = w
		}
	}
	return append(out, line)
}

// cut укорачивает строку по словам, чтобы она заняла не больше limit.
func (p *painter) cut(s string, limit float64) string {
	for t := s; ; {
		if p.width(p.sub, s) <= limit {
			return s
		}
		i := strings.LastIndex(t, " ")
		if i < 0 {
			return s
		}
		t = t[:i]
		s = strings.TrimRight(t, ",: ")
		if short := strings.TrimSuffix(strings.TrimSuffix(s, " на"), " on"); short != s { // «собрать плантер» понятно и без поля
			return short
		}
		s += "…"
	}
}

const islandH, islandR, nextWide = 62.0, 14.0, 250.0

func (p *painter) layout(v islandView) plan {
	const left, right, icon, gap, btnH = 12.0, 10.0, 38.0, 12.0, 40.0
	pl := plan{lines: p.wrap(v.sub, 400)}
	tw := p.width(p.title, v.title)
	for _, l := range pl.lines {
		tw = max(tw, p.width(p.sub, l))
	}
	if v.wide {
		tw = max(tw, 190)
	}
	th := 20 + 17*float64(len(pl.lines))
	if v.next != "" {
		if pl.next = v.next; v.brief != "" && p.width(p.sub, pl.next) > nextWide {
			pl.next = v.brief
		}
		pl.next = p.cut(pl.next, nextWide)
		tw, th = max(tw, 230, p.width(p.sub, pl.next)), th+18
	}
	rowH := max(th+22, islandH)
	pl.text = box{left + icon + gap, (rowH-th)/2 - 1, tw, th}
	x := pl.text.x + tw + 20
	if v.rate != "" {
		n, unit := cutRate(v.rate)
		pl.rate = box{x, 0, p.width(p.rate, n) + 6 + p.width(p.sub, unit), rowH}
		x += pl.rate.w + 16
	}
	for _, b := range v.buttons {
		w := 42.0
		if b.label != "" {
			w = p.width(p.label, b.label) + 28
			if b.glyph != "" {
				w += 20
			}
		}
		pl.hits = append(pl.hits, placed{b, box{x, (rowH - btnH) / 2, w, btnH}})
		x += w + 7
	}
	pl.w, pl.h, pl.row = x-7+right, rowH, rowH
	if len(v.fields) > 0 {
		const fh, pad = 36.0, 12.0
		cols := 4
		if len(v.fields) <= 6 {
			cols = 6
		}
		if v.cols > 0 {
			cols = v.cols
		}
		most := 0.0
		for _, f := range v.fields {
			most = max(most, p.width(p.label, f.label)+24)
			if f.done {
				most = max(most, p.width(p.label, f.label)+44)
			}
		}
		inner := max(pl.w-2*pad, most*float64(cols)+float64(cols-1)*7)
		if d := inner + 2*pad - pl.w; d > 0 { // кнопки справа остаются у правого края
			for i := range pl.hits {
				pl.hits[i].x += d
			}
			if pl.rate.w > 0 {
				pl.rate.x += d
			}
			pl.w += d
		}
		fw := (inner - float64(cols-1)*7) / float64(cols)
		for i, f := range v.fields {
			pl.hits = append(pl.hits, placed{f, box{pad + float64(i%cols)*(fw+7), rowH + float64(i/cols)*(fh+7), fw, fh}})
		}
		pl.h = rowH + float64((len(v.fields)+cols-1)/cols)*(fh+7) - 7 + pad
	}
	return pl
}

// cutRate делит «214,6 млрд» на крупное число и мелкую подпись.
func cutRate(s string) (n, unit string) {
	n, unit, _ = strings.Cut(s, " ")
	return tr(n), tr(strings.TrimSpace(unit + " в час"))
}

type canvas struct {
	img   *image.RGBA
	scale float64
	alpha float64
}

func fade(c color.RGBA, a float64) color.RGBA {
	a = max(0, min(1, a)) * float64(c.A) / 255
	return color.RGBA{uint8(float64(c.R)*a + .5), uint8(float64(c.G)*a + .5), uint8(float64(c.B)*a + .5), uint8(255*a + .5)}
}

func (c canvas) shape(col color.RGBA, path func(z *vector.Rasterizer, k float32)) {
	b := c.img.Bounds()
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	path(z, float32(c.scale))
	z.Draw(c.img, b, image.NewUniform(fade(col, c.alpha)), image.Point{})
}

// shapeIn рисует фигуру, которая целиком лежит в b: так считается только её кусок картинки.
// Точки в path отсчитываются от сдвига dx, dy.
func (c canvas) shapeIn(b box, col color.RGBA, path func(z *vector.Rasterizer, k, dx, dy float32)) {
	r := image.Rect(int(math.Floor(b.x*c.scale))-1, int(math.Floor(b.y*c.scale))-1, int(math.Ceil((b.x+b.w)*c.scale))+1, int(math.Ceil((b.y+b.h)*c.scale))+1)
	r = r.Intersect(image.Rect(-4096, -4096, 1<<14, 1<<14))
	if r.Empty() || !r.In(c.img.Bounds()) { // у края картинки по-старому
		c.shape(col, func(z *vector.Rasterizer, k float32) { path(z, k, 0, 0) })
		return
	}
	z := vector.NewRasterizer(r.Dx(), r.Dy())
	path(z, float32(c.scale), float32(r.Min.X), float32(r.Min.Y))
	z.Draw(c.img, r, image.NewUniform(fade(col, c.alpha)), image.Point{})
}

func (c canvas) round(b box, r float64, col color.RGBA) {
	r = min(r, b.w/2, b.h/2)
	if b.w <= 0 || b.h <= 0 {
		return
	}
	c.shapeIn(b, col, func(z *vector.Rasterizer, k, dx, dy float32) {
		x0, y0, x1, y1, q := float32(b.x)*k-dx, float32(b.y)*k-dy, float32(b.x+b.w)*k-dx, float32(b.y+b.h)*k-dy, float32(r)*k
		const m = 0.4477 // четверть круга кривой Безье
		z.MoveTo(x0+q, y0)
		z.LineTo(x1-q, y0)
		z.CubeTo(x1-q*m, y0, x1, y0+q*m, x1, y0+q)
		z.LineTo(x1, y1-q)
		z.CubeTo(x1, y1-q*m, x1-q*m, y1, x1-q, y1)
		z.LineTo(x0+q, y1)
		z.CubeTo(x0+q*m, y1, x0, y1-q*m, x0, y1-q)
		z.LineTo(x0, y0+q)
		z.CubeTo(x0, y0+q*m, x0+q*m, y0, x0+q, y0)
		z.ClosePath()
	})
}

// line — отрезок толщиной t.
func (c canvas) line(x0, y0, x1, y1, t float64, col color.RGBA) {
	d := math.Hypot(x1-x0, y1-y0)
	nx, ny := (y1-y0)/d*t/2, -(x1-x0)/d*t/2
	in := box{min(x0, x1) - t, min(y0, y1) - t, math.Abs(x1-x0) + 2*t, math.Abs(y1-y0) + 2*t}
	c.shapeIn(in, col, func(z *vector.Rasterizer, k, dx, dy float32) {
		z.MoveTo(float32(x0+nx)*k-dx, float32(y0+ny)*k-dy)
		z.LineTo(float32(x1+nx)*k-dx, float32(y1+ny)*k-dy)
		z.LineTo(float32(x1-nx)*k-dx, float32(y1-ny)*k-dy)
		z.LineTo(float32(x0-nx)*k-dx, float32(y0-ny)*k-dy)
		z.ClosePath()
	})
}

func (c canvas) text(f font.Face, s string, x, base float64, col color.RGBA) {
	d := font.Drawer{Dst: c.img, Src: image.NewUniform(fade(col, c.alpha)), Face: f,
		Dot: fixed.Point26_6{X: fixed.Int26_6(x * c.scale * 64), Y: fixed.Int26_6(base * c.scale * 64)}}
	d.DrawString(s)
}

var (
	ink     = color.RGBA{244, 239, 230, 255}
	dim     = color.RGBA{203, 195, 181, 255}
	honeyed = color.RGBA{226, 184, 104, 255} // «Дальше»: цвет мёда, но тише значков
	body    = color.RGBA{27, 25, 22, 242}
	button  = color.RGBA{61, 57, 51, 255}
	dark    = color.RGBA{43, 28, 0, 255}
)

func lighter(c color.RGBA) color.RGBA {
	up := func(v uint8) uint8 { return v + (255-v)/7 }
	return color.RGBA{up(c.R), up(c.G), up(c.B), c.A}
}

// paint рисует остров размера w×h; now в секундах задаёт дыхание значка, show — проявление содержимого.
func (p *painter) paint(v islandView, pl plan, w, h, now, show float64, hover, pressed string) *image.RGBA {
	k := p.scale
	img := image.NewRGBA(image.Rect(0, 0, int(math.Ceil((w+2*shadow)*k)), int(math.Ceil((h+2*shadow)*k))))
	c := canvas{img, k, 1}
	for i := 0; i < 6; i++ {
		g := shadow - 2 - float64(i)*2
		c.round(box{shadow - g, shadow - g + 3, w + 2*g, h + 2*g - 3}, islandR+g, color.RGBA{0, 0, 0, 16})
	}
	accent := toneColor[v.tone]
	edge := color.RGBA{255, 255, 255, 46}
	if v.tone == yourTurn || v.tone == waiting || v.tone == broken { // цветная кромка только тогда, когда нужен человек
		edge = accent
	}
	c.round(box{shadow - 1.2, shadow - 1.2, w + 2.4, h + 2.4}, islandR+1.2, edge)
	c.round(box{shadow, shadow, w, h}, islandR, body)

	// содержимое не вылезает за остров, пока тот меняет размер
	in := image.Rect(int(shadow*k), int(shadow*k), int((shadow+w)*k), int((shadow+h)*k))
	layer := image.NewRGBA(img.Bounds())
	c = canvas{layer, k, show}
	at := func(b box) box { return box{b.x + shadow, b.y + shadow, b.w, b.h} }
	cx, cy := shadow+12+19, shadow+pl.row/2
	if v.pic == "" && v.tone == calm {
		v.pic = "tabby"
	}
	if pic := p.fieldPic(v.pic); pic != nil {
		r := image.Rect(int((cx-19)*k), int((cy-19)*k), int((cx-19)*k)+pic.Rect.Dx(), int((cy-19)*k)+pic.Rect.Dy())
		draw.DrawMask(layer, r, pic, image.Point{}, image.NewUniform(color.Alpha{uint8(show * 255)}), image.Point{}, draw.Over)
	} else {
		if v.tone == yourTurn || v.tone == waiting {
			r := 19 + 3.5*(0.5+0.5*math.Sin(now*3.2))
			halo := accent
			halo.A = 60
			c.round(box{cx - r, cy - r, 2 * r, 2 * r}, r, halo)
		}
		c.round(box{cx - 18, cy - 18, 36, 36}, 18, accent)
		p.icon(c, v.tone, cx, cy)
	}

	t := at(pl.text)
	c.text(p.title, v.title, t.x, t.y+16, ink)
	for i, l := range pl.lines {
		c.text(p.sub, l, t.x, t.y+34+17*float64(i), dim)
	}
	if pl.next != "" {
		c.text(p.sub, pl.next, t.x, t.y+35+17*float64(len(pl.lines)), honeyed)
	}
	if v.rate != "" {
		n, unit := cutRate(v.rate)
		r := at(pl.rate)
		c.text(p.rate, n, r.x, r.y+r.h/2+7.5, ink)
		c.text(p.sub, unit, r.x+p.width(p.rate, n)+6, r.y+r.h/2+7.5, dim)
	}
	for _, b := range pl.hits {
		q := at(b.box)
		fill, txt := button, ink
		if b.main {
			fill, txt = accent, dark
		}
		if hover == b.id {
			fill = lighter(fill)
		}
		if pressed == b.id {
			q = box{q.x + 1, q.y + 1, q.w - 2, q.h - 2}
		}
		if b.glyph != "more" || hover == b.id {
			c.round(q, 9, fill)
		}
		mid := q.y + q.h/2
		if b.label == "" {
			c.mark(b.glyph, q.x+q.w/2, mid, 20, txt)
			continue
		}
		label, key := cutKey(b.label)
		x := q.x + (q.w-p.width(p.label, b.label))/2
		if b.glyph != "" {
			x += 10
			c.mark(b.glyph, x-14, mid, 18, txt)
		}
		if b.done {
			x += 8
			gx := x - 15
			tick := toneColor[yourTurn]
			if b.main {
				tick = dark
			}
			c.line(gx-4, mid, gx-1, mid+3.5, 2, tick)
			c.line(gx-1.4, mid+3.5, gx+5, mid-4, 2, tick)
		}
		c.text(p.label, label, x, mid+5, txt)
		if key != "" {
			soft := txt
			soft.A = 165
			c.text(p.label, key, x+p.width(p.label, label+" "), mid+5, soft)
		}
	}
	draw.Draw(img, in, layer, in.Min, draw.Over)
	if v.part >= 0 {
		p.strip(img, w, h, v.part)
	}
	return img
}

// cutKey отделяет клавишу от подписи: «Старт F1».
func cutKey(s string) (label, key string) {
	if i := strings.LastIndex(s, " F"); i > 0 && len(s) == i+3 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// strip — полоска по нижнему краю. Она обрезана по скруглению острова.
func (p *painter) strip(img *image.RGBA, w, h, part float64) {
	k := p.scale
	y0, y1 := int((shadow+h-4)*k), int((shadow+h)*k)
	x0, x1 := (shadow)*k, (shadow+w)*k
	till := x0 + (x1-x0)*part
	for y := y0; y < y1; y++ {
		dy := islandR - ((shadow + h) - (float64(y)+.5)/k) // насколько ниже начала скругления
		cut := (islandR - math.Sqrt(max(0, islandR*islandR-dy*dy))) * k
		for x := int(x0 + cut); x < int(x1-cut); x++ {
			col := color.RGBA{72, 68, 62, 255}
			if float64(x) < till {
				col = toneColor[calm]
			}
			img.SetRGBA(x, y, col)
		}
	}
}

// fieldPic — картинка поля из меню, уже нужного размера. Для своих полей картинки нет.
func (p *painter) fieldPic(name string) *image.RGBA {
	if name == "" {
		return nil
	}
	if pic, ok := p.pics[name]; ok {
		return pic
	}
	p.pics[name] = nil
	f, err := web.Open("web/img/" + strings.ReplaceAll(strings.ToLower(name), " ", "-") + ".png")
	if err != nil {
		return nil
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		return nil
	}
	n := int(38 * p.scale)
	pic := image.NewRGBA(image.Rect(0, 0, n, n))
	xdraw.CatmullRom.Scale(pic, pic.Rect, src, src.Bounds(), draw.Src, nil)
	p.pics[name] = pic
	return pic
}

// Значки островка: белые рисунки, цвет им даёт mark.
//
//go:embed icons
var iconFiles embed.FS

var marks = map[string]*image.Alpha{}

func init() {
	for _, n := range []string{"play", "pause", "stop", "more", "go", "click", "warn", "ok"} {
		f, err := iconFiles.Open("icons/" + n + ".png")
		if err != nil {
			panic(err)
		}
		src, err := png.Decode(f)
		if err != nil {
			panic(err)
		}
		m := image.NewAlpha(src.Bounds())
		draw.Draw(m, m.Rect, src, image.Point{}, draw.Src)
		marks[n] = m
	}
}

// mark рисует значок размером size с серединой в точке x, y.
func (c canvas) mark(name string, x, y, size float64, col color.RGBA) {
	px := func(v float64) int { return int(math.Round(v * c.scale)) }
	n, src := px(size), marks[name]
	small := image.NewAlpha(image.Rect(0, 0, n, n))
	xdraw.CatmullRom.Scale(small, small.Rect, src, src.Rect, draw.Src, nil)
	at := image.Pt(px(x)-n/2, px(y)-n/2)
	draw.DrawMask(c.img, small.Rect.Add(at), image.NewUniform(fade(col, c.alpha)), image.Point{}, small, image.Point{}, draw.Over)
}

func (p *painter) icon(c canvas, t tone, x, y float64) {
	name, col := map[tone]string{yourTurn: "go", waiting: "click", broken: "warn"}[t], dark
	if t == broken {
		col = color.RGBA{255, 255, 255, 255}
	}
	if name == "" {
		name = "ok"
	}
	c.mark(name, x, y, 24, col)
}
