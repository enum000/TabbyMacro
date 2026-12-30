package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Чёрный ящик помнит последние секунды: маленькие снимки игры, нажатия и где макрос был по записи. Когда макрос сбился
// или его остановил человек, всё это ложится одним файлом в папку «чёрный ящик». По нему видно, что было не так.
// Файлы остаются на компьютере, сам макрос их никуда не отправляет.

const (
	boxLong  = 20 * time.Second       // сколько помнить
	boxEvery = 500 * time.Millisecond // как часто снимать
	boxWide  = 640                    // ширина снимка
	boxFiles = 12                     // сколько файлов хранить
	boxBytes = 30 << 20               // и сколько места им отдать
	boxAgain = 15 * time.Second       // второй раз о том же самом за это время не писать
)

// thumber умеет снять окно игры сразу маленьким: так дешевле, чем снимать целиком и уменьшать.
type thumber interface {
	Thumb(width int) (*image.RGBA, error)
}

type boxShot struct {
	at  time.Time
	jpg []byte
}

type boxLine struct {
	at   time.Time
	text string
}

type blackBox struct {
	mu     sync.Mutex
	on     bool // без снимков, как в тестах, ящик не пишется
	dir    string
	shots  []boxShot
	lines  []boxLine
	road   *Route
	marked time.Time
	pos    float64 // где по записи был тогда
	leg    int
	path   string // по какой дороге Natro сейчас идёт
	began  time.Time
	saved  map[string]time.Time
	busy   sync.WaitGroup
}

func (b *blackBox) forget(now time.Time) {
	old := now.Add(-boxLong)
	b.shots = slices.DeleteFunc(b.shots, func(s boxShot) bool { return s.at.Before(old) })
	b.lines = slices.DeleteFunc(b.lines, func(l boxLine) bool { return l.at.Before(old) })
}

func (b *blackBox) line(now time.Time, text string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.on {
		return
	}
	if b.lines = append(b.lines, boxLine{now, text}); len(b.lines) > 2000 {
		b.forget(now)
	}
}

func (b *blackBox) follow(r *Route) {
	b.mu.Lock()
	b.road = r
	b.mu.Unlock()
}

// walks — пошёл по дороге Natro. Ответ зовут, когда она кончилась.
func (b *blackBox) walks(path string, now time.Time) func() {
	b.mu.Lock()
	b.path, b.began = path, now
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		b.path = ""
		b.mu.Unlock()
	}
}

// mark — где макрос по записи. Чаще пяти раз в секунду это не нужно.
func (b *blackBox) mark(now time.Time, pos float64, leg, still int, speed float64) {
	b.mu.Lock()
	due := b.on && now.Sub(b.marked) >= 200*time.Millisecond
	if due {
		b.marked, b.pos, b.leg = now, pos, leg
	}
	b.mu.Unlock()
	if due {
		b.line(now, fmt.Sprintf("запись %.0f мс, нажатие %d, скорость %.1f, стоит взглядов подряд %d", pos, leg, speed, still))
	}
}

// watch20 снимает игру, пока не закроется done.
func (e *Engine) watch20(done <-chan struct{}) {
	g, ok := e.g.(thumber)
	if !ok {
		return
	}
	b := &e.box
	b.mu.Lock()
	b.shots, b.lines, b.road = nil, nil, nil
	b.mu.Unlock()
	rest := boxEvery
	for {
		select {
		case <-done:
			return
		case <-time.After(rest):
		}
		if e.paused() || !e.g.Focused() { // чужие окна снимать нельзя
			continue
		}
		began := time.Now()
		e.snapSmall(g)
		rest = max(boxEvery, 20*time.Since(began)) // на слабом компьютере реже: не больше двадцатой части времени
	}
}

func (e *Engine) snapSmall(g thumber) {
	img, err := g.Thumb(boxWide)
	if err != nil {
		return
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 55}) != nil {
		return
	}
	now := e.g.Now()
	e.box.mu.Lock()
	defer e.box.mu.Unlock()
	e.box.shots = append(e.box.shots, boxShot{now, buf.Bytes()})
	e.box.forget(now)
}

// spill пишет ящик на диск. why — что случилось, оно станет именем файла.
func (e *Engine) spill(why string) {
	b, now := &e.box, e.g.Now()
	st, cfg := e.State(), e.Config()
	b.mu.Lock()
	if !b.on || now.Sub(b.saved[why]) < boxAgain {
		b.mu.Unlock()
		return
	}
	if b.saved == nil {
		b.saved = map[string]time.Time{}
	}
	b.saved[why] = now
	b.forget(now)
	shots, lines, road := slices.Clone(b.shots), slices.Clone(b.lines), b.road
	b.mu.Unlock()

	var last image.Image // последний снимок целиком, на нём видно мелочи
	if size, ok := e.g.Window(); ok && e.g.Focused() {
		if img, err := e.g.Capture(image.Rectangle{Max: size}); err == nil {
			last = img
		}
	}
	info := map[string]any{"version": version, "why": why, "at": now, "field": st.Field, "hive": cfg.Hive, "stage": st.At, "speed": st.Speed, "dodge": cfg.Dodge, "road": road}
	b.busy.Add(1)
	go func() {
		defer b.busy.Done()
		if err := writeBox(b.dir, why, now, shots, lines, last, info); err != nil {
			e.note("Чёрный ящик не записался: " + err.Error())
			return
		}
		e.note("Чёрный ящик записан: " + why)
	}()
}

func writeBox(dir, why string, now time.Time, shots []boxShot, lines []boxLine, last image.Image, info any) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if short := []rune(why); len(short) > 60 { // путь длиннее 260 знаков Windows не откроет
		why = string(short[:60])
	}
	name := filepath.Join(dir, now.Format("2006-01-02 15-04-05 ")+fileName(why)+".zip")
	if err := writeZip(name, now, shots, lines, map[string]image.Image{"в конце.jpg": last}, info); err != nil {
		return err
	}
	tidyFiles(dir, boxFiles, boxBytes)
	return nil
}

// writeZip пишет снимки, строки и данные одним файлом.
func writeZip(name string, now time.Time, shots []boxShot, lines []boxLine, whole map[string]image.Image, info any) (err error) {
	f, err := os.Create(name + ".tmp")
	if err != nil {
		return err
	}
	defer func() { // недописанный файл не нужен
		if err = errors.Join(err, f.Close()); err != nil {
			os.Remove(name + ".tmp")
			return
		}
		err = os.Rename(name+".tmp", name)
	}()
	z := zip.NewWriter(f)
	put := func(name string, method uint16) (io.Writer, error) {
		return z.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: now})
	}
	ago := func(t time.Time) float64 { return t.Sub(now).Seconds() }
	for i, s := range shots {
		w, err := put(fmt.Sprintf("%03d (%.1f с).jpg", i, ago(s.at)), zip.Store)
		if err != nil {
			return err
		}
		if _, err := w.Write(s.jpg); err != nil {
			return err
		}
	}
	for name, img := range whole {
		if img == nil {
			continue
		}
		w, err := put(name, zip.Store)
		if err != nil {
			return err
		}
		if err := jpeg.Encode(w, img, &jpeg.Options{Quality: 75}); err != nil {
			return err
		}
	}
	var text strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&text, "%7.2f  %s\r\n", ago(l.at), l.text)
	}
	w, err := put("что было.txt", zip.Deflate)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, text.String()); err != nil {
		return err
	}
	if w, err = put("данные.json", zip.Deflate); err != nil {
		return err
	}
	if err := json.NewEncoder(w).Encode(info); err != nil {
		return err
	}
	return z.Close()
}

// tidyFiles оставляет только новые файлы. Чужое в этой папке не трогает.
func tidyFiles(dir string, files int, bytes int64) {
	list, _ := filepath.Glob(filepath.Join(dir, "20??-??-?? ??-??-?? *.zip"))
	slices.Sort(list)
	slices.Reverse(list)
	size := int64(0)
	for i, p := range list {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if size += st.Size(); i > 0 && (i >= files || size > bytes) {
			os.Remove(p)
		}
	}
}
