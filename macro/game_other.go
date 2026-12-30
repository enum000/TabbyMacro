//go:build !windows

package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"time"
)

// Вне Windows игры нет: программа открывается только для проверки окна.
type noGame struct{}

func newGame() Game                        { return noGame{} }
func (noGame) Window() (image.Point, bool) { return image.Point{}, false }
func (noGame) Focus() bool                 { return false }
func (noGame) Focused() bool               { return false }
func (noGame) Capture(image.Rectangle) (*image.RGBA, error) {
	return nil, errors.New("нет игры")
}
func (noGame) Send(Key, bool)        {}
func (noGame) Pressed(Key) bool      { return false }
func (noGame) Wheel(int)             {}
func (noGame) MoveMouse(int, int)    {}
func (noGame) CenterMouse()          {}
func (noGame) Point(image.Point)     {}
func (noGame) Beep(bool)             {}
func (noGame) Now() time.Time        { return time.Now() }
func (noGame) Sleep(d time.Duration) { time.Sleep(d) }

func fail(msg string)           { fmt.Fprintln(os.Stderr, msg) }
func openFolder(string)         {}
func openPage(url string) error { fmt.Println(url); return nil }

func (a *App) openWindow(url string) error { return openPage(url) }
func (a *App) watchBrowser()               {}

func raiseWindow() bool { return false }

func closeCopies()  {}
func closeWindows() {}
