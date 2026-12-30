// fly подбирает на модели карты полёт из пушки на поле и пишет его в том же виде, в каком дороги записывает макрос.
// Нажатия до выстрела берёт из готовой записи: они у всех полей одни.
//
//	go run ./world/fly -world bss.json -like macro/testdata/roads/1798314669014.json -field Spider -out дорога.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"flozmacro/world"
)

func main() {
	path := flag.String("world", "world/data/pine.json", "карта")
	like := flag.String("like", "macro/testdata/roads/1798314669014.json", "запись, из которой взять путь от угла до выстрела")
	name := flag.String("field", "Spider", "поле")
	tries := flag.Int("tries", 1500, "сколько полётов попробовать на каждом ядре")
	out := flag.String("out", "дорога.json", "куда записать")
	flag.Parse()
	w, err := world.Load(*path)
	if err != nil {
		log.Fatal(err)
	}
	field, ok1 := w.Place("field", *name)
	corner, ok2 := w.Place("corner", world.Corner)
	if !ok1 || !ok2 {
		log.Fatalf("на карте нет поля %q или угла у пушки", *name)
	}
	b, err := os.ReadFile(*like)
	if err != nil {
		log.Fatal(err)
	}
	var was world.Road
	if err := json.Unmarshal(b, &was); err != nil {
		log.Fatal(err)
	}
	fire, n := 0, 0
	for i, e := range was.Events {
		if e.Key == "e" {
			if n = i + 1; e.Down {
				fire = e.Ms
			}
		}
	}
	s, miss := world.Launch(w, field, corner, was.Events[:n], fire, *tries)
	evs, ms := s.Events(fire)
	fmt.Printf("%s: промах до %.1f, %+v\n", *name, miss, s)
	road := map[string]any{
		"id": fmt.Sprint(time.Now().UnixMilli()), "name": *name, "hive": 0, "cannon": 1, "watched": true,
		"ms": ms + 2500, "events": append(was.Events[:n:n], evs...), "haste": []world.Pace{{Speed: 29}},
	}
	if b, err = json.MarshalIndent(road, "", " "); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		log.Fatal(err)
	}
}
