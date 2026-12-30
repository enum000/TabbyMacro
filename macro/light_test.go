package main

import (
	"fmt"
	"testing"
)

// Настоящие день и ночь: шесть мест дороги домой с Pine Tree из запуска 27 декабря, на втором круге в игре стемнело.
// Каждое место ночью должно узнаваться само и не путаться с пятью другими.
func TestPlatesNight(t *testing.T) {
	for day := 1; day <= 6; day++ {
		for night := 1; night <= 6; night++ {
			f := loadPlate(t, fmt.Sprint("дом-день-", day)).seek(loadPlate(t, fmt.Sprint("дом-ночь-", night)), spotXY{}, markWide)
			if f.ok() != (day == night) || f.place() && day != night {
				t.Errorf("днём %d, ночью %d: узнал %v, место с нуля %v, похожи на %.2f, спорят на %.2f", day, night, f.ok(), f.place(), f.like, f.clash)
			}
		}
	}
}
