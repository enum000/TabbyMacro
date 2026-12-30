// studio читает карту из файла Roblox Studio (.rbxl, .rbxlx, .rbxm, .rbxmx) и делает из неё карту для проверок макроса.
//
//	go run . -out bss.json карта.rbxl
//
// Файл — только данные: скрипты из него не читаются и не выполняются.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"

	"flozmacro/world"
)

func open(path string) (*Item, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(b, magic) {
		return readBinary(b)
	}
	return readXML(b)
}

func main() {
	out := flag.String("out", "bss.json", "куда записать карту")
	base := flag.String("base", "../data/pine.json", "карта по записям: из неё берутся ульи, угол и пушка")
	studs := flag.String("map", "map-studs.json", "поля нашей карты")
	dir := flag.String("roads", "../../macro/testdata/roads", "записанные дороги")
	ghosts := flag.String("open", `^FieldBarriers|^Gates/.*/Door$`, "регулярное выражение: детали, сквозь которые в игре проход открыт (ворота по числу пчёл); стенки для шаров BoostBall игроку не мешают")
	see := flag.String("look", "", "папка: записать ещё и как карта выглядит, для рисования экрана игры")
	asFile := flag.Bool("old", false, "оставить всё как в файле, не править по снимкам нынешней игры")
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *out, *base, *studs, *dir, *ghosts, *see, *asFile); err != nil {
		fmt.Fprintln(os.Stderr, "Не вышло:", err)
		os.Exit(1)
	}
}

func run(in, out, base, studs, dir, ghosts, see string, asFile bool) error {
	var gates *regexp.Regexp
	if ghosts != "" {
		var err error
		if gates, err = regexp.Compile(ghosts); err != nil {
			return err
		}
	}
	root, err := open(in)
	if err != nil {
		return err
	}
	fs, err := fields(studs)
	if err != nil {
		return err
	}
	old, err := world.Load(base)
	if err != nil {
		return err
	}
	roads, err := world.Roads(dir)
	if err != nil {
		return err
	}
	h := gather(root, gates, false)
	t, found, err := place(h.Parts, fs)
	if err != nil { // карту могли убрать в ServerStorage, игра достаёт её оттуда при запуске
		fmt.Print(h, "В Workspace наших полей нет, ищу во всём файле.\n")
		h = gather(root, gates, true)
		t, found, err = place(h.Parts, fs)
	}
	fmt.Print(h)
	if err != nil {
		return err
	}
	fmt.Print(report(found, len(fs)))
	w, err := settle(h.Parts, t, found, old, fs)
	if err != nil {
		return err
	}
	moved, err := nudge(w, roads)
	if err != nil {
		return err
	}
	aim(w)
	fmt.Printf("Поворот на %d°, по дорогам от ульев карта ещё сдвинута на %.1f %.1f.\n", 90*t.k, moved.R, moved.A)
	_, list := cost(w, roads)
	bad := 0
	for _, o := range list {
		fmt.Println(o)
		if !o.OK() {
			bad++
		}
	}
	fmt.Printf("Записанных дорог проверено: %d, не сошлось: %d.\n", len(list), bad)
	now := today
	if asFile {
		now = &Now{}
	}
	last := t
	last.move = w.Parts[0].At.Add(t.dir(h.Parts[0].At).Times(-1)) // после посадки на землю и сдвига по дорогам
	if err := now.apply(w); err != nil {
		return err
	}
	if see != "" {
		if err := draw(root, see, last, now, w); err != nil {
			return err
		}
	}
	b, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return os.WriteFile(out, b, 0o600)
}

// aim ставит красную пушку как в файле: игрок сидит у задней стенки ствола, а летит туда, куда от неё показывает метка ShootAt.
// Силу выстрела и планер подобрали по трём записанным полётам (Pine Tree, Rose, Blue Flower): приходят в середину полей до 3 студов.
func aim(w *world.World) {
	for _, p := range w.Parts {
		if p.Name == "Toys/Red Cannon/Model/Barrel/Backplate" {
			seat := p.At.Add(world.Vec{R: -2, A: -3.7, H: 4.9})
			w.Cannon.Seat, w.Cannon.Speed = &seat, world.Vec{R: -148.4, A: -263.8, H: 297.6}
			w.Cannon.Glide, w.Cannon.Turn, w.Cannon.Sink, w.Cannon.Wait, w.Cannon.Coast, w.Cannon.Fall = 72.4, 9.34, 4.69, .031, 5.33, 7.33
			w.Cannon.From = "место из файла, полёт подобран по восьми полётам, посадки измерены по кадрам игры"
		}
	}
}
