package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"math"
	"sync"
	"time"
)

// Синяя подсказка бывает не только у улья. На Pine Tree может стоять горшок, и рядом с ним на том же месте экрана висит такая же
// с текстом «Harvest the Hydroponic Planter». Поэтому, чтобы понять, что персонаж оказался у улья, нужен сам текст.

const (
	signW, signH = 35, 9
	signSame     = .8 // на кадрах из игры одинаковые тексты похожи от .99, а разные не больше .5
)

// hiveSigns — что написано у улья, по кадрам из игры: «Make Honey», «Stop Making Honey» и «To Make Honey, Collect Pollen From Flower
// Fields». a — в клетке пусто, q — всё белое.
var hiveSigns = [...]string{
	"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" +
		"adaacaaaaabaaaaaaaaadaacaaaaaaaaaaa" +
		"apbaocaaablaaaaaaaaamaamaaaaaaaaaaa" +
		"aqgfqcglicmfgadliaaamaamaimeelmeakk" +
		"annmmccgodopaamdkdaamoondkamgiblgif" +
		"amkkkclenenhhankkcaamaameiamgiamimk" +
		"amdekclgodmanajijaaamaambnilggamdmj" +
		"acaacaafdacacbaecaaadaadacfabbadade" +
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" +
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" +
		"abaaaaaaaaabaaaaaaaaaaaaaaaaaaaaaaa" +
		"ghcibdbcdaakckcdaicaebcadcaeefcdadd" +
		"dieidhiigdahjnciiliaijiehjaeklhfhji" +
		"echhdghjdeagihgfjiiaiigfeiaeeghdhig" +
		"agbcbfcjfaacacbfddbbddcafjabbcafbdc" +
		"aaaaaaadaaaaaaaaaaaaaaaaccaaaaaaaaa" +
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	"aaaaaaaaaaaaaaaaaabaaaaaaaaaaabaaaa" +
		"gbcbagebeceadcbbadgbeaffeaeciahibef" +
		"nbjhaiiffhggjfhaafabefggjgfbgaheffh" +
		"effcaeddgeedeajbabgcgdeegcgcfaeadgf" +
		"aaaaaaaaaaaaaccaaaaaaaaaaaaaaaaaaaa" +
		"faaaaaaaahfcaaaaaaaaaegcaabbacaaaaa" +
		"cfdgfiheajcgfgeifgeiaheddhfehfhaaaa" +
		"aecfheheagagggiifkfgagaegjgffeicaaa" +
		"abacabbbababbbbabcabababacbacbcaaaa",
}

// sign — текст подсказки крупными клетками: сколько в каждой белых точек.
type sign [signW * signH]float32

// signOf снимает текст с куска экрана hintArea. nil — белого текста там нет.
func signOf(img *image.RGBA) *sign {
	const cell = 8
	b := img.Bounds()
	left, top := b.Min.X+40, b.Min.Y+37 // левее клавиша E, выше полоска Honey
	if b.Max.X < left+signW*cell || b.Max.Y < top+signH*cell {
		return nil
	}
	s, all := new(sign), 0
	for y := range signH * cell {
		for x := range signW * cell {
			if c := at(img, left+x, top+y); min(c.r, c.g, c.b) >= 205 && max(c.r, c.g, c.b)-min(c.r, c.g, c.b) <= 45 {
				s[y/cell*signW+x/cell]++
				all++
			}
		}
	}
	if part := float64(all) / (signW * signH * cell * cell); part < .04 || part > .5 {
		return nil
	}
	return s
}

// like — насколько тексты похожи, от 0 до 1.
func (a *sign) like(b *sign) float64 {
	var ma, mb float64
	for i := range a {
		ma, mb = ma+float64(a[i])/float64(len(a)), mb+float64(b[i])/float64(len(b))
	}
	var ab, aa, bb float64
	for i := range a {
		p, q := float64(a[i])-ma, float64(b[i])-mb
		ab, aa, bb = ab+p*q, aa+p*p, bb+q*q
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return max(0, ab/math.Sqrt(aa*bb))
}

//go:embed pictures/trade.png
var tradePNG []byte

// tradeWords — белые точки слов «Send Trade Req» с кадра игры и точки вокруг них, где белого быть не должно.
var tradeWords = sync.OnceValues(func() (on, off []image.Point) {
	pic, err := png.Decode(bytes.NewReader(tradePNG))
	if err != nil {
		panic(err)
	}
	b := pic.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := pic.At(x, y).RGBA()
			if p := image.Pt(x-b.Min.X, y-b.Min.Y); min(r, g, bl)>>8 >= 215 {
				on = append(on, p)
			} else if max(r, g)>>8 < 170 && (x+y)%2 == 0 {
				off = append(off, p)
			}
		}
	}
	return on, off
})

// isTrade: подсказка зовёт обменяться с другим игроком: «Send Trade Request to …». Она того же цвета и на том же месте, что и у
// улья, а E рядом с ней отправит чужому человеку заявку. 28 декабря макрос принял за свой улей чужой, где стоял хозяин.
// Имя бывает разной длины, и текст от этого сдвигается, поэтому слова ищутся рядом.
func isTrade(img *image.RGBA) bool {
	b := img.Bounds()
	white := make([]bool, b.Dx()*b.Dy())
	for y := range b.Dy() {
		for x := range b.Dx() {
			c := at(img, b.Min.X+x, b.Min.Y+y)
			white[y*b.Dx()+x] = min(c.r, c.g, c.b) >= 200
		}
	}
	hit := func(list []image.Point, dx, dy, step int) float64 {
		n, all := 0, 0
		for i := 0; i < len(list); i += step {
			x, y := list[i].X+dx, list[i].Y+dy
			all++
			if x >= 0 && y >= 0 && x < b.Dx() && y < b.Dy() && white[y*b.Dx()+x] {
				n++
			}
		}
		return float64(n) / float64(all)
	}
	on, off := tradeWords()
	for dy := 30; dy <= 80; dy++ {
		for dx := 40; dx <= 90; dx++ {
			if hit(on, dx, dy, 16) > .7 && hit(on, dx, dy, 1) > .8 && hit(off, dx, dy, 1) < .25 {
				return true
			}
		}
	}
	return false
}

// drawnSign — текст из hiveSigns.
func drawnSign(rows string) *sign {
	s := new(sign)
	for i := range s {
		s[i] = float32(rows[i]-'a') * 4
	}
	return s
}

// shopSign — красная подсказка открытого магазина: «Leave Shop».
var shopSign = sync.OnceValue(func() *sign {
	return drawnSign("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" +
		"accaaaaaaaaaaaaaaaaaaaaabebacaaaaaa" +
		"aggaaaaaaaaaaaaaaaaaaaaamiiamaaaaaa" +
		"aggaaahleakleffakbhmeaabndaanllafmh" +
		"aggaacmdmafilblclcldmaaaekmbnajenal" +
		"aggaaeokjdkgmalkfeokjaaacahgmaiemaj" +
		"agmkjbnihdlimafpabmigaabnincmaiemin" +
		"aceeeacfbadedaadaabfbaaabfcababbbfb" +
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
})

// leaveShop: вместо улья открылся магазин. Подсказка у магазина такая же синяя, а открытый похож на улей, который делает мёд:
// макрос ждал в нём полторы минуты. E закрывает магазин.
func (e *Engine) leaveShop() (bool, error) {
	if s, h := e.signNow(); h != isSelling || s == nil || s.like(shopSign()) < signSame {
		return false, nil
	}
	e.say("Это магазин, а не улей. Закрываю его")
	if err := e.tap(KeyE); err != nil {
		return true, err
	}
	return true, e.sleep(time.Second)
}

// signNow — что написано на подсказке сейчас. nil — подсказки нет или текст не разобрать.
func (e *Engine) signNow() (*sign, hiveHint) {
	size, ok := e.g.Window()
	if !ok {
		return nil, noHint
	}
	img, err := e.glimpse(hintArea(size))
	if err != nil {
		return nil, noHint
	}
	if h := hintKind(img); h != noHint {
		return signOf(img), h
	}
	return nil, noHint
}

// ownSign: такой текст бывает у своего улья.
func (e *Engine) ownSign(s *sign) bool {
	if s == nil {
		return false
	}
	if len(e.signs) == 0 {
		for _, rows := range hiveSigns {
			e.signs = append(e.signs, drawnSign(rows))
		}
	}
	for _, q := range e.signs {
		if s.like(q) >= signSame {
			return true
		}
	}
	return false
}

// learnSign запоминает текст, когда персонаж точно у улья: на другом экране буквы могут быть крупнее или мельче.
func (e *Engine) learnSign(s *sign) {
	e.signed = e.signed || s != nil
	if s != nil && !e.ownSign(s) && len(e.signs) < 12 {
		e.signs = append(e.signs, s)
	}
}

// alone ждёт, пока чужой игрок отойдёт от своего улья: с ним вместо сдачи пыльцы выйдет обмен.
func (e *Engine) alone() error {
	if !e.trading() {
		return nil
	}
	e.say("У улья стоит другой игрок, и E предложит ему обмен. Жду, пока отойдёт")
	defer e.hitch("Жду, пока сосед отойдёт от улья")()
	for end := e.g.Now().Add(guestWait); e.trading(); {
		if e.g.Now().After(end) {
			return errHive
		}
		if err := e.sleep(500 * time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

const guestWait = 40 * time.Second

// hiveHint — то же, что hint, но подсказки горшков, пушки и другие не считаются.
func (e *Engine) hiveHint() hiveHint {
	if s, h := e.signNow(); h != noHint && e.ownSign(s) {
		return h
	}
	return noHint
}

// trading: сейчас на экране подсказка обмена с другим игроком.
func (e *Engine) trading() bool {
	size, ok := e.g.Window()
	if !ok {
		return false
	}
	img, err := e.g.Capture(hintArea(size))
	return err == nil && hasHint(img) && isTrade(img)
}
