// way строит на модели карты дорогу с поля к пушке и пишет её в том же виде, в каком дороги записывает макрос.
//
//	go run ./world/way -field "Pine Tree" -out дорога.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"flozmacro/world"
)

func main() {
	path := flag.String("world", "world/data/pine.json", "карта")
	field := flag.String("field", "Pine Tree", "поле")
	wide := flag.Float64("wide", 42, "как далеко от середины поля может стоять персонаж, студов")
	out := flag.String("out", "дорога.json", "куда записать")
	flag.Float64Var(&world.SpeedErr, "err", world.SpeedErr, "ошибка скорости, с которой дорога обязана приходить")
	flag.Float64Var(&world.TimeErr, "late", world.TimeErr, "ошибка каждого нажатия, мс")
	flag.IntVar(&world.Nooks, "nooks", world.Nooks, "из скольких ближайших углов поля пробовать дорогу")
	flag.Float64Var(&world.Far, "far", world.Far, "сколько студов самое меньшее дожимать до угла поля")
	flag.Parse()
	if err := run(*path, *field, *wide, *out); err != nil {
		fmt.Fprintln(os.Stderr, "Не вышло:", err)
		os.Exit(1)
	}
}

func run(path, name string, wide float64, out string) error {
	w, err := world.Load(path)
	if err != nil {
		return err
	}
	field, ok1 := w.Place("field", name)
	corner, ok2 := w.Place("corner", world.Corner)
	if !ok1 || !ok2 {
		return fmt.Errorf("на карте нет поля %q или угла у пушки", name)
	}
	gather, road, from, good, err := world.Leave(w, field, wide, corner.At, 29)
	if err != nil {
		return err
	}
	fmt.Printf("Угол поля: %.1f. Нажатий %d, %.1f с, верно %d из 300.\n", from, len(road.Legs), float64(road.Ms)/1000, good)
	now := time.Now()
	b, err := json.MarshalIndent(world.NewRoad(w, fmt.Sprint(now.UnixMilli()), name, gather, road, from, 29), "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, b, 0o644)
}
