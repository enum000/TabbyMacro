//go:build kit

package main

import (
	"fmt"
	"image/color"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

// Землю на пару секунд закрыло: по полю едет луч прожектора или дорога идёт под крышей ворот, и камера смотрит сквозь неё.
// Персонаж при этом на дороге, и искать его незачем. 27 декабря в игре макрос из-за этого дважды осматривался на дороге домой
// с Pumpkin, второй раз 7 секунд у самого обрыва, и отстал после этого на 13 студов.
func TestHiddenGround(t *testing.T) {
	t.Parallel()
	covers := map[string]func(*sim) func(x, z float64) (color.RGBA, bool){
		"луч": func(s *sim) func(x, z float64) (color.RGBA, bool) {
			return func(x, z float64) (color.RGBA, bool) { // едет рядом с персонажем
				at := s.now.Sub(s.from).Seconds()
				u, v := x-s.x+9*math.Cos(at*1.1), z-s.z+9*math.Sin(at*1.1)
				return color.RGBA{190, 235, 110, 255}, u*u+v*v < 17*17
			}
		},
		"крыша": func(s *sim) func(x, z float64) (color.RGBA, bool) {
			return func(x, z float64) (color.RGBA, bool) { // она ближе к камере, чем земля, и едет по экрану быстрее
				k := uint32(math.Floor((x+s.x*.8)/5))*2654435761 ^ uint32(math.Floor((z+s.z*.8)/5))*2246822519
				k = (k ^ k>>15) * 3266489917 >> 27
				return color.RGBA{uint8(20 + 2*k), uint8(60 + 5*k), 30, 255}, true
			}
		},
	}
	for _, r := range realRoads(t) {
		if r.Hive > 0 || !r.Back || r.Ms < 12000 {
			continue
		}
		q := *r
		r := &q
		r.Watched = true
		pts := newTrailRoad(r, 28, nil).pts
		end := pts[len(pts)-1].spotXY
		for name, cover := range covers {
			for _, from := range []float64{.25, .5, .7} {
				t.Run(r.Name+" "+r.ID+" "+name+" "+fmt.Sprint(from), func(t *testing.T) {
					t.Parallel()
					s, e := taught(t, r)
					began := s.now
					all := cover(s)
					hide := func() bool {
						gone := s.now.Sub(began)
						a := time.Duration(from*float64(r.Ms)) * time.Millisecond
						return gone > a && gone < a+2500*time.Millisecond
					}
					s.tint = func(x, z float64) (color.RGBA, bool) {
						if !hide() {
							return color.RGBA{}, false
						}
						return all(x, z)
					}
					walked := pedometer(s)
					err := e.play(r)
					took := s.now.Sub(began).Seconds() - float64(r.Ms)/1000
					off := math.Hypot(s.x-5000-end.x, s.z-5000-end.y)
					b, _ := os.ReadFile(e.store.dir + "/журнал.txt")
					looked := strings.Contains(string(b), "осматриваюсь")
					t.Logf("мимо на %.1f, дольше записи на %.1f с, прошёл %.0f, осматривался %v", off, took, walked(), looked)
					if err != nil || off > 5 || looked || took > 2 {
						t.Errorf("%v\n%s", err, b)
					}
				})
			}
		}
	}
}
