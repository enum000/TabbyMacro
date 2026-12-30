package main

import "math"

// lit сравнивает отпечатки, как match, но свет считает иначе. На снимках с одной и той же дороги днём и ночью
// (27 декабря) ночь делает всё темнее и контрастнее одинаково для всех цветов: белый пол 255 становится 120, синий скат
// 65-105-240 становится 10-45-110. Это почти точно b = g*a + o с общими g и o. Поэтому они подбираются по самим точкам, а
// остаток сравнивается цвет в цвет.
func (a *plate) lit(b *plate, dx, dy, every, rounds int, keep *lamp) float64 {
	const (
		low, high = .35, 1 / .35
		noise     = 8.0 // настолько точка может отличаться и просто так
	)
	var pa, pb [plateN * plateN][3]float32
	var ib [plateN * plateN]int16
	n := 0
	var ma, mb [3]float32
	var da, db float32
	for y := max(0, dy); y < plateN+min(0, dy); y += every {
		from, to := max(0, dx), plateN+min(0, dx)
		i, j := y*plateN+from, (y-dy)*plateN+from-dx
		for ; from < to; from, i, j = from+every, i+every, j+every {
			if !a.ok[i] || !b.ok[j] {
				continue
			}
			for k := range 3 {
				u, v := float32(a.c[k][i]), float32(b.c[k][j])
				pa[n][k], pb[n][k] = u, v
				ma[k] += u
				mb[k] += v
				da += u * u
				db += v * v
			}
			ib[n] = int16(j)
			n++
		}
	}
	if n*every*every < plateOver {
		return 0
	}
	m := float32(n)
	for k := range 3 {
		da -= ma[k] * ma[k] / m
		db -= mb[k] * mb[k] / m
	}
	swap := da < db
	if swap { // подгонять светлое под тёмное: в темноте цвет уже потерян
		pa, pb = pb, pa
	}
	var worst [plateN * plateN]float32
	limit := float32(math.MaxFloat32)
	var g, o float32
	for round := 0; ; round++ {
		var su, sv [3]float32
		var suu, suv, c float32
		for q := range n {
			if worst[q] > limit {
				continue
			}
			c++
			for k := range 3 {
				u, v := pa[q][k], pb[q][k]
				su[k] += u
				sv[k] += v
				suu += u * u
				suv += u * v
			}
		}
		// Усиление и сдвиг одни на все цвета, иначе из любого цвета можно сделать любой.
		mu, mv := (su[0]+su[1]+su[2])/3, (sv[0]+sv[1]+sv[2])/3
		muu, muv := mu*mu*3/c, mu*mv*3/c
		if g = 1; suu-muu > c*12 {
			g = max(low, min(high, (suv-muv)/(suu-muu)))
		}
		o = (mv - g*mu) / c
		sum := float32(0)
		for q := range n {
			worst[q] = 0
			for k := range 3 {
				d := pb[q][k] - max(0, min(255, g*pa[q][k]+o))
				worst[q] += d * d
			}
			sum += worst[q]
		}
		limit = openest(worst[:n], sum)
		if round < rounds {
			continue
		}
		if keep != nil {
			keep.g, keep.o, keep.swap, keep.b = g, o, swap, keep.b[:0]
			for q := range n {
				if worst[q] <= limit {
					keep.b = append(keep.b, ib[q])
				}
			}
		}
		exact := 0
		for q := range n {
			if worst[q] <= 3*noise*noise {
				exact++
			}
		}
		few := max(0, 1-float64(n*every*every)/plateFull)
		var v, vv [3]float32
		miss, all := float32(0), float32(0)
		m = 0
		for q := range n {
			if worst[q] > limit {
				continue
			}
			m++
			miss += worst[q]
			for k := range 3 {
				v[k] += pb[q][k]
				vv[k] += pb[q][k] * pb[q][k]
			}
		}
		for k := range 3 {
			all += vv[k] - v[k]*v[k]/m
		}
		if all < m*3*noise*noise {
			return 0
		}
		both := float64(1-miss/all) - plateThin*few + float64(exact)/float64(n)
		return 1 - (1-math.Sqrt(max(0, both/2)))*1.72
	}
}

// lamp — на чём держится совпадение: какие точки сошлись и при каком свете.
type lamp struct {
	g, o float32
	swap bool
	b    []int16
}

func (k *lamp) holds(a, b *plate, dx, dy int) float64 {
	var s, ss [3]float32
	miss, m := float32(0), float32(0)
	for _, j := range k.b {
		x, y := int(j)%plateN+dx, int(j)/plateN+dy
		if x < 0 || y < 0 || x >= plateN || y >= plateN || !a.ok[y*plateN+x] {
			continue
		}
		m++
		for c := range 3 {
			u, v := float32(a.c[c][y*plateN+x]), float32(b.c[c][j])
			if k.swap {
				u, v = v, u
			}
			d := v - max(0, min(255, k.g*u+k.o))
			miss += d * d
			s[c] += v
			ss[c] += v * v
		}
	}
	if m < plateOver/2 {
		return 0
	}
	all := float32(0)
	for c := range 3 {
		all += ss[c] - s[c]*s[c]/m
	}
	if all <= 0 {
		return 1
	}
	return float64(1 - miss/all)
}

// clash — какая часть общей земли сама себе противоречит. Пчела или игрок закрывают землю другим цветом, и такие точки совпадению
// не мешают. А если пол на b продолжается тем же цветом, что и там, где всё сошлось, но на a в этом месте цвет другой, то землю
// ничто не закрыло: это другое место. kept — точки, на которых держится совпадение.
func (a *plate) clash(b *plate, dx, dy int, kept []int16) float64 {
	type tone struct {
		n float32
		a [3]float32
	}
	var tones [4096]tone
	key := func(j int) int { return int(b.c[0][j]>>4)<<8 | int(b.c[1][j]>>4)<<4 | int(b.c[2][j]>>4) }
	var in [plateN * plateN]bool
	at := func(j int) (int, bool) {
		x, y := j%plateN+dx, j/plateN+dy
		if x < 0 || y < 0 || x >= plateN || y >= plateN {
			return 0, false
		}
		return y*plateN + x, a.ok[y*plateN+x]
	}
	for _, j := range kept {
		in[j] = true
		if i, ok := at(int(j)); ok {
			t := &tones[key(int(j))]
			t.n++
			for c := range 3 {
				t.a[c] += float32(a.c[c][i])
			}
		}
	}
	all, bad := 0, 0
	for j := range b.ok {
		if !b.ok[j] {
			continue
		}
		i, ok := at(j)
		if !ok {
			continue
		}
		if all++; in[j] {
			continue
		}
		t := &tones[key(j)]
		if t.n < clashLeast {
			continue
		}
		off := float32(0)
		for c := range 3 {
			off += float32(math.Abs(float64(float32(a.c[c][i]) - t.a[c]/t.n)))
		}
		if off > clashFar {
			bad++
		}
	}
	return float64(bad) / float64(max(1, all))
}

const (
	clashLeast = 40 // столько точек одного цвета уже пол, а не пчела
	clashFar   = 60
	clashMost  = .25
	clashPlace = .15 // а чтобы узнать место с нуля, спорить не должно почти ничего
)
