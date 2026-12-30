//go:build kit

package main

import (
	"math"
	"math/rand"
	"slices"
	"testing"
	"time"
)

// needNet пропускает проверку, если файла нейросети рядом нет: в открытом коде его нет.
func needNet(t *testing.T) {
	t.Helper()
	if len(kitNet) == 0 {
		t.Skip("нет macro/tokens.net")
	}
}

// Быстрый счёт обязан давать то же, что и свёртка, записанная в лоб.
func TestNetExact(t *testing.T) {
	needNet(t)
	n, err := loadNet(tokenWeights())
	if err != nil {
		t.Fatal(err)
	}
	was := fastCPU
	defer func() { fastCPU = was }()
	r := rand.New(rand.NewSource(1))
	for _, fast := range []bool{was, false} {
		fastCPU = fast
		for l := range n.layers {
			c := &n.layers[l]
			for _, size := range [][2]int{{12, 8}, {17, 9}, {7, 6}, {22, 11}} {
				x := &grid{size[0], size[1], c.in, make([]float32, size[0]*size[1]*c.in)}
				for i := range x.v {
					x.v[i] = max(0, r.Float32()*2-1)
				}
				out := n.run(l, x)
				worst := 0.0
				for y := range out.h {
					for q := range out.w {
						for o := range c.out {
							s := float64(c.b[o])
							for ky := range c.k {
								for kx := range c.k {
									u, v := q*c.st+kx-c.k/2, y*c.st+ky-c.k/2
									if u < 0 || v < 0 || u >= x.w || v >= x.h {
										continue
									}
									for i := range c.in {
										s += float64(x.v[(v*x.w+u)*c.in+i]) * float64(c.w[((o/16*c.k*c.k+ky*c.k+kx)*c.in+i)*16+o%16])
									}
								}
							}
							if c.relu {
								s = max(s, 0)
							}
							worst = max(worst, math.Abs(s-float64(out.v[(y*out.w+q)*out.c+o])))
						}
					}
				}
				if !(worst < 2e-3) {
					t.Errorf("слой %d, вход %v, быстрый %v: ошибка %g", l, size, fast, worst)
				}
				n.free(out)
			}
		}
	}
}

// Размер картинки подстраивается под процессор и обратно не скачет.
func TestEyeFit(t *testing.T) {
	try := func(took func(high int) time.Duration) (sizes []int) {
		y := tokenEye{high: eyeHigh}
		for range 300 {
			y.took = took(y.high)
			y.fit()
			if len(sizes) == 0 || sizes[len(sizes)-1] != y.high {
				sizes = append(sizes, y.high)
			}
		}
		return sizes
	}
	speed := func(ms float64) func(int) time.Duration { // ms на обычную картинку
		return func(high int) time.Duration {
			return time.Duration(ms * float64(high*high) / (eyeHigh * eyeHigh) * float64(time.Millisecond))
		}
	}
	for _, c := range []struct {
		ms   float64
		want []int
	}{{20, []int{640}}, {60, []int{640}}, {110, []int{640}}, {180, []int{640, 512}}, {300, []int{640, 512, 448}}, {900, []int{640, 512, 448}}} {
		if got := try(speed(c.ms)); !slices.Equal(got, c.want) {
			t.Errorf("%v мс: %v, а надо %v", c.ms, got, c.want)
		}
	}
	busy := 0
	if got := try(func(high int) time.Duration { // игра то и дело занимает процессор
		if busy++; busy%4 == 0 {
			return time.Second
		}
		return 60 * time.Millisecond
	}); !slices.Equal(got, []int{640}) {
		t.Errorf("с помехами: %v", got)
	}
}

func TestSwapRow(t *testing.T) {
	was := fastCPU
	defer func() { fastCPU = was }()
	for _, n := range []int{1, 7, 8, 29} {
		from, a, b := make([]uint32, n), make([]uint32, n), make([]uint32, n)
		for i := range from {
			from[i] = rand.Uint32()
		}
		fastCPU = was
		swapRow(a, from)
		fastCPU = false
		swapRow(b, from)
		if !slices.Equal(a, b) || a[0] != from[0]&0xFF00|from[0]>>16&0xFF|from[0]&0xFF<<16|0xFF000000 {
			t.Errorf("%d: %x, %x из %x", n, a, b, from)
		}
	}
}
