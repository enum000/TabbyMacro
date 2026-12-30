package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Примеры, на которых макрос потом можно учить: во что он упёрся и как это обошёл. Каждый пример — один файл в папке
// «для обучения/застревания»: снимки до упора, в самом упоре, во время обхода и после него, место на карте и на дороге,
// какие клавиши были нажаты, что пробовал и помогло ли. Помогло или нет, видно только в конце дороги,
// поэтому пример ждёт его в памяти. С компьютера примеры никуда не уходят.

const (
	lessonBefore = 5 * time.Second // сколько снимков до упора взять
	lessonSame   = 3               // сколько примеров одного места с одним исходом хранить
	lessonBytes  = 120 << 20       // сколько места отдать всем
	lessonWait   = 8               // сколько примеров держать в памяти
)

type lesson struct {
	road  string // id
	place Wall
	name  string
	at    time.Time
	shots []boxShot
	bump  image.Image // целиком, в самом упоре
	after image.Image
	lines []boxLine
	info  map[string]any
}

func (e *Engine) lessonsDir() string {
	return filepath.Join(e.store.dir, "для обучения", "застревания")
}

func (b *blackBox) working() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.on }

func (e *Engine) fullShot() image.Image {
	if size, ok := e.g.Window(); ok && e.g.Focused() {
		if img, err := e.g.Capture(image.Rectangle{Max: size}); err == nil {
			return img
		}
	}
	return nil
}

// lessonStart зовётся в момент упора.
func (e *Engine) lessonStart(r *Route, leg int, since float64) *lesson {
	if !e.box.working() {
		return nil
	}
	name := r.Name
	if name == "" {
		name = fmt.Sprintf("Улей %d", r.Hive)
	}
	l := &lesson{road: r.ID, place: Wall{leg, int(since)}, name: name, at: e.g.Now(), bump: e.fullShot()}
	l.info = map[string]any{"version": version, "at": l.at, "road": r.ID, "from": r.From, "name": r.Name, "hive": r.Hive, "back": r.Back, "stage": e.State().At,
		"leg": leg, "ms": int(since), "keys": e.walkKeys(func(k Key) bool { return e.held[k] }), "speed": e.speed}
	if at, yaw, _, ok := e.here.now(); ok {
		l.info["map"] = map[string]any{"x": math.Round(at.x*10) / 10, "y": math.Round(at.y*10) / 10, "yaw": yaw}
	}
	return l
}

// lessonEnd зовётся сразу после обхода. ok — макрос считает, что прошёл.
func (e *Engine) lessonEnd(l *lesson, how Cure, far float64, ok bool) {
	if l == nil {
		return
	}
	now := e.g.Now()
	l.after = e.fullShot()
	l.info["tried"], l.info["cure"], l.info["wide"], l.info["far"], l.info["passed"], l.info["ms_took"] = slices.Clone(e.tried), how, e.wide, math.Round(far*10)/10, ok, now.Sub(l.at).Milliseconds()
	b := &e.box
	b.mu.Lock()
	for _, s := range b.shots {
		if !s.at.Before(l.at.Add(-lessonBefore)) {
			l.shots = append(l.shots, s)
		}
	}
	for _, s := range b.lines {
		if !s.at.Before(l.at.Add(-lessonBefore)) {
			l.lines = append(l.lines, s)
		}
	}
	b.mu.Unlock()
	if len(e.lessons) >= lessonWait {
		e.lessons = e.lessons[1:]
	}
	e.lessons = append(e.lessons, l)
}

// lessonsDone пишет примеры на диск. how — чем кончилась дорога.
func (e *Engine) lessonsDone(how string) {
	list := e.lessons
	e.lessons = nil
	if len(list) == 0 {
		return
	}
	dir := e.lessonsDir()
	e.box.busy.Add(1)
	go func() {
		defer e.box.busy.Done()
		for _, l := range list {
			end := how
			if l.info["passed"] == false {
				end = "не обошёл"
			}
			l.info["end"] = end
			why := fmt.Sprintf("%s %s %d-%d", end, l.name, l.place.Leg, l.place.Ms/wallNear)
			if same, _ := filepath.Glob(filepath.Join(dir, "20??-??-?? ??-??-?? "+plainGlob(fileName(why))+".zip")); len(same) >= lessonSame {
				continue // это место уже есть
			}
			if err := writeLesson(dir, why, l); err != nil {
				e.note("Пример не записался: " + err.Error())
			}
		}
		tidyFiles(dir, 1000, lessonBytes)
	}()
}

func plainGlob(s string) string {
	return strings.NewReplacer("[", "?", "]", "?", "*", "?", `\`, "?").Replace(s)
}

func writeLesson(dir, why string, l *lesson) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeZip(filepath.Join(dir, l.at.Format("2006-01-02 15-04-05 ")+fileName(why)+".zip"), l.at, l.shots, l.lines, map[string]image.Image{"упор.jpg": l.bump, "после.jpg": l.after}, l.info)
}
