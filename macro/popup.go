package main

import (
	"errors"
	"image"
	"time"
)

// Окно игры с одной кнопкой OK, например «The trade was canceled». Оно затемняет весь экран, и макрос не видит ни улья, ни поля.
// 28 декабря сосед принял обмен и отменил его, окно осталось висеть, и после шести ресетов подряд макрос остановился.

var (
	popEdge = hexRGB(0x3183ff) // рамка окна
	popIn   = hexRGB(0x2256a9) // под текстом
	popOK   = hexRGB(0x1b772c) // кнопка
)

// popupArea — середина экрана, где такое окно появляется.
func popupArea(size image.Point, pct int) image.Rectangle {
	c := size.Div(2)
	return image.Rect(c.X-170*pct/125, c.Y-260*pct/125, c.X+170*pct/125, c.Y+260*pct/125).Intersect(image.Rectangle{Max: size})
}

// popupOK ищет середину кнопки OK. Сверху вниз по обе стороны от надписи должно идти: поле с текстом, рамка, зелёная кнопка,
// снова рамка. У вопросов с Yes и No по одну сторону кнопка красная, а в разговоре с медведем кнопки нет.
func popupOK(img *image.RGBA, pct int) (image.Point, bool) {
	b := img.Bounds()
	mid := b.Min.X + b.Dx()/2
	column := func(x int) (top, bottom int, ok bool) {
		in, edge, green, from := 0, 0, 0, 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			switch c := at(img, x, y); {
			case sameColor(c, popOK, 26):
				if green++; green == 1 {
					from = y
				}
			case sameColor(c, popEdge, 26):
				if green >= 24*pct/125 && edge >= 6*pct/125 && in >= 30*pct/125 {
					return from, y, true
				}
				if green > 0 {
					in, edge, green = 0, 0, 0
				}
				edge++
			case sameColor(c, popIn, 26) && green == 0:
				in, edge = in+1, 0
			}
		}
		return 0, 0, false
	}
	t1, b1, ok1 := column(mid - 65*pct/125)
	t2, b2, ok2 := column(mid + 65*pct/125)
	if !ok1 || !ok2 || abs(t1-t2) > 3 || abs(b1-b2) > 3 {
		return image.Point{}, false
	}
	y := (t1 + b1) / 2
	for _, x := range []int{mid - 140*pct/125, mid + 140*pct/125} { // кнопка узкая, по бокам от неё рамка
		if !sameColor(at(img, x, y), popEdge, 26) {
			return image.Point{}, false
		}
	}
	return image.Pt(mid, y), true
}

// covering — где кнопка OK такого окна, если оно сейчас закрывает экран.
func (e *Engine) covering() (image.Point, bool) {
	size, ok := e.g.Window()
	if !ok {
		return image.Point{}, false
	}
	img, err := e.g.Capture(popupArea(size, e.uiScale()))
	if err != nil {
		return image.Point{}, false
	}
	return popupOK(img, e.uiScale())
}

// dismiss закрывает такое окно, если оно висит. true — закрыл, и на экран стоит посмотреть ещё раз.
func (e *Engine) dismiss() (bool, error) {
	p, ok := e.covering()
	if !ok {
		return false, nil
	}
	e.keep("окно игры.png")
	e.note("Экран закрывало окно игры с кнопкой OK, закрываю его")
	if err := e.click(p); err != nil {
		return false, err
	}
	e.aside()
	return true, e.sleep(400 * time.Millisecond)
}

// clearWay закрывает и остальные окна игры, которые ресет не убирает: вопрос с Yes и No, на который отвечает No, и разговор с медведем.
// Звать её можно, только когда макрос сам ни о чём игру не спрашивал.
func (e *Engine) clearWay() (bool, error) {
	if closed, err := e.dismiss(); closed || err != nil {
		return closed, err
	}
	if _, asked := e.button("yes"); asked {
		if no, ok := e.button("no"); ok {
			e.keep("окно игры.png")
			e.note("Экран закрывал вопрос игры, отвечаю No")
			if err := e.click(no); err != nil {
				return false, err
			}
			e.aside()
			return true, e.sleep(400 * time.Millisecond)
		}
	}
	size, ok := e.g.Window()
	if !ok {
		return false, nil
	}
	img, err := e.g.Capture(talkArea(size))
	if err != nil {
		return false, nil
	}
	if _, talks := seeTalk(img); !talks {
		return false, nil
	}
	e.keep("окно игры.png")
	e.note("Экран закрывал разговор, прощёлкиваю его")
	err = e.talkOver()
	e.aside()
	if errors.Is(err, errTalk) { // не кончается: пусть дальше решает ресет
		err = nil
	}
	return err == nil, err
}
