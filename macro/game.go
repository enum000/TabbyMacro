package main

import (
	"image"
	"time"
)

// Key — клавиша, которой пользуется макрос.
type Key string

const (
	KeyW     Key = "w"
	KeyA     Key = "a"
	KeyS     Key = "s"
	KeyD     Key = "d"
	KeySpace Key = "space"
	KeyE     Key = "e"
	KeyShift Key = "shift"
	KeyLeft  Key = "," // повернуть камеру на шаг
	KeyRight Key = "." // повернуть камеру на шаг в другую сторону
	KeyR     Key = "r"
	KeyEsc   Key = "esc"
	KeyEnter Key = "enter"
	KeyF1    Key = "f1"
	KeyF2    Key = "f2"
	KeyF3    Key = "f3"
	KeyF4    Key = "f4"
	KeyTurnL Key = "left"
	KeyTurnR Key = "right"
	MouseL   Key = "mouse1"
	MouseR   Key = "mouse2"
)

// KeyWall — не клавиша, а отметка в дороге: здесь персонаж упёрся в стенку. Ставится клавишей F1 во время записи.
const KeyWall Key = "wall"

// recordKeys — что запоминается при записи маршрута.
var recordKeys = []Key{KeyW, KeyA, KeyS, KeyD, KeySpace, KeyE, KeyShift, KeyLeft, KeyRight}

// Game — всё, что макрос умеет делать с игрой: видеть окно и нажимать клавиши.
// Настоящая версия работает через Windows, в тестах вместо неё симуляция.
type Game interface {
	Window() (size image.Point, ok bool)            // размер окна Roblox без рамки
	Focus() bool                                    // вывести Roblox вперёд
	Focused() bool                                  // впереди ли Roblox
	Capture(r image.Rectangle) (*image.RGBA, error) // снимок части окна
	Send(k Key, down bool)
	Pressed(k Key) bool // нажата ли клавиша на самом деле
	Wheel(notches int)
	MoveMouse(dx, dy int) // сдвинуть мышь
	CenterMouse()
	Point(p image.Point) // поставить мышь в точку окна
	Beep(ok bool)
	Now() time.Time
	Sleep(d time.Duration)
}
