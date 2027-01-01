package main

import (
	"image"
	"sync"
	"sync/atomic"
	"time"
)

// Макрос ждёт не по часам, а пока на экране не появится то, чего он ждёт. Прежнее время ожидания осталось пределом: на
// медленном компьютере макрос ждёт столько же, сколько раньше, а на быстром идёт дальше сразу.

const soonStep = 25 * time.Millisecond

// till ждёт, пока ok не ответит «да» два раза подряд: один кадр мог застать игру посреди движения. Первые least не
// смотрит вовсе, дольше most не ждёт.
func (e *Engine) till(least, most time.Duration, ok func() bool) (bool, error) {
	from := e.g.Now()
	if err := e.sleep(least); err != nil {
		return false, err
	}
	for seen := false; ; {
		now := ok()
		if now && seen {
			return true, nil
		}
		seen = now
		if e.g.Now().Sub(from) >= most {
			return now, nil
		}
		if err := e.sleep(soonStep); err != nil {
			return false, err
		}
	}
}

// slid ждёт, пока список, который только что прокрутили, сдвинется и остановится, и отдаёт его последний снимок. old —
// каким он был до этого. Не сдвинулся за most — значит, это край списка: так же долго макрос ждал и раньше.
func (e *Engine) slid(old *image.RGBA, shot func() (*image.RGBA, error), same func(a, b *image.RGBA) bool, most time.Duration) (*image.RGBA, error) {
	var last *image.RGBA
	moved := old == nil
	for from := e.g.Now(); ; {
		if err := e.sleep(soonStep); err != nil {
			return nil, err
		}
		img, err := shot()
		if err != nil {
			return nil, err
		}
		if moved && last != nil && same(last, img) || e.g.Now().Sub(from) >= most {
			return img, nil
		}
		moved = moved || !same(old, img)
		last = img
	}
}

// steadyHint: подсказка не пропадает уже d. Клавиши в это время отпущены.
func (e *Engine) steadyHint(d time.Duration) (bool, error) {
	for from := e.g.Now(); ; {
		if !e.home() {
			return false, nil
		}
		if e.g.Now().Sub(from) >= d {
			return true, nil
		}
		if err := e.sleep(50 * time.Millisecond); err != nil {
			return false, err
		}
	}
}

const (
	ownStill   = 350 * time.Millisecond // столько свой улей должен быть виден, пока персонаж стоит
	otherStill = 600 * time.Millisecond // а подсказка, текст которой макрос не знает
)

// stillSoon: персонаж только что остановился, а подсказка на месте. Она могла мигнуть, пока он тормозил, поэтому сначала
// даёт ей появиться снова, а потом смотрит, не пропадёт ли.
func (e *Engine) stillSoon() (bool, error) {
	for end := e.g.Now().Add(300 * time.Millisecond); ; {
		if ok, err := e.steadyHint(otherStill); ok || err != nil {
			return ok, err
		}
		if !e.g.Now().Before(end) {
			return false, nil
		}
		if err := e.sleep(50 * time.Millisecond); err != nil {
			return false, err
		}
	}
}

const (
	backLeast = 2500 * time.Millisecond // раньше персонаж не появится: на снимках из игры проходит 3,3 с
	backSure  = 500 * time.Millisecond
)

// comeBack ждёт после ресета, пока персонаж появится у улья: подсказка с текстом своего улья висит уже backSure. Если она была
// видна и до ресета (was) или пока персонаж погибал, по ней ничего не понять, и макрос выжидает most целиком.
func (e *Engine) comeBack(was bool, most time.Duration) error {
	from, since := e.g.Now(), time.Time{}
	for {
		now := e.g.Now()
		gone := now.Sub(from)
		if gone >= most {
			return nil
		}
		own := e.hiveHint() != noHint
		e.blinked = e.blinked || !own
		if !own && e.hint() == noHint { // игра поставит камеру ровно, когда персонаж появится. Всё, что повернули позже, макрос вернёт сам
			e.forgetSwing()
		}
		switch {
		case was:
		case own && gone < backLeast:
			was = true
		case !own:
			since = time.Time{}
		case since.IsZero():
			since = now
		case now.Sub(since) >= backSure:
			return nil
		}
		if err := e.sleep(min(100*time.Millisecond, max(0, most-gone))); err != nil {
			return err
		}
	}
}

// together делает n дел сразу в нескольких потоках, не больше, чем занимает нейросеть. Игре остаётся остальное.
func together(n int, do func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(eyeThreads(), n) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				do(i)
			}
		})
	}
	wg.Wait()
}
