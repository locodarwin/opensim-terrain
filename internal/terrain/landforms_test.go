package terrain

import (
	"math"
	"testing"
)

// share is how much of a box, in fractions of the map, is above a height.
func share(m *Map, x0, y0, x1, y1 float64, above float32) float64 {
	n, land := 0, 0
	w := float64(m.W)
	for y := int(y0 * w); y < int(y1*w); y++ {
		for x := int(x0 * w); x < int(x1*w); x++ {
			n++
			if m.At(x, y) > above {
				land++
			}
		}
	}
	return float64(land) / float64(n)
}

func TestArchipelagoHasItsIslands(t *testing.T) {
	for _, count := range []int{1, 4, 9} {
		for seed := range uint64(6) {
			p := params("archipelago", 512)
			p.Seed, p.Count, p.Shore = seed, count, 20
			m := generate(t, p)
			// Count pieces of land that are big enough to be meant.
			seen := make([]bool, len(m.Heights))
			found := 0
			for i := range seen {
				stack, area := []int{i}, 0
				for len(stack) > 0 {
					j := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					if seen[j] || m.Heights[j] <= 20 {
						continue
					}
					seen[j] = true
					area++
					if x := j % 512; x > 0 && x < 511 && j > 512 && j < len(seen)-512 {
						stack = append(stack, j-1, j+1, j-512, j+512)
					}
				}
				if area > 512*512/count/100 {
					found++
				}
			}
			if found < count-count/3 || found > count+count/3+1 {
				t.Errorf("%d islands, seed %d: found %d", count, seed, found)
			}
			if s := share(m, 0, 0, 1, 0.01, 20) + share(m, 0, 0.99, 1, 1, 20); s > 0 {
				t.Errorf("%d islands, seed %d: land at the edge", count, seed)
			}
		}
	}
}

func TestCoastHasLandOnTheRightSides(t *testing.T) {
	boxes := map[byte][4]float64{'n': {0.35, 0.93, 0.65, 1}, 's': {0.35, 0, 0.65, 0.07}, 'e': {0.93, 0.35, 1, 0.65}, 'w': {0, 0.35, 0.07, 0.65}}
	for _, sides := range []string{"n", "e", "sw", "ns", "nes"} {
		for seed := range uint64(5) {
			p := params("coast", 512)
			p.Seed, p.Sides, p.Shore, p.Min = seed, sides, 20, 0
			m := generate(t, p)
			for side, b := range boxes {
				land := share(m, b[0], b[1], b[2], b[3], 20)
				want := false
				for i := range sides {
					want = want || sides[i] == side
				}
				neutral := len(sides) == 1 && !want && map[byte]byte{'n': 's', 's': 'n', 'e': 'w', 'w': 'e'}[sides[0]] != side
				if !neutral && (want && land < 0.9 || !want && land > 0.1) {
					t.Errorf("land on %s, seed %d: side %c is %.0f%% land", sides, seed, side, land*100)
				}
			}
		}
	}
}

func TestLagoonIsRingedByLand(t *testing.T) {
	for seed := range uint64(8) {
		p := params("lagoon", 512)
		p.Seed, p.Shore, p.Min, p.Max = seed, 20, 0, 32
		m := generate(t, p)
		if s := share(m, 0.42, 0.42, 0.58, 0.58, 20); s > 0.05 {
			t.Errorf("seed %d: the middle is %.0f%% land", seed, s*100)
		}
		if h := m.At(256, 256); h < 8 {
			t.Errorf("seed %d: the lagoon is %.0f m deep", seed, 20-h)
		}
		ways := 0
		for a := range 72 { // look out from the middle
			s, c := math.Sincos(float64(a) * math.Pi / 36)
			for r := 0.0; ; r++ {
				x, y := 256+r*c, 256+r*s
				if x < 0 || y < 0 || x >= 512 || y >= 512 {
					ways++
					break
				}
				if m.At(int(x), int(y)) > 20 {
					break
				}
			}
		}
		if ways < 1 || ways > 30 {
			t.Errorf("seed %d: %d of 72 directions are open", seed, ways)
		}
	}
}

func TestVolcanoHasACrater(t *testing.T) {
	for seed := range uint64(8) {
		p := params("volcano", 512)
		p.Seed = seed
		m := generate(t, p)
		middle := m.At(256, 256)
		if middle < 40 || middle > 80 { // of a peak of 90
			t.Errorf("seed %d: the crater floor is at %.0f", seed, middle)
		}
		if s := share(m, 0, 0, 0.05, 0.05, 15); s > 0 {
			t.Errorf("seed %d: the corner is high", seed)
		}
	}
}

func TestValleyRunsWhereItIsPointed(t *testing.T) {
	for _, angle := range []float64{0, 90} {
		p := params("valley", 512)
		p.Angle = angle
		m := generate(t, p)
		along, across := share(m, 0.4, 0, 0.6, 1, 40), share(m, 0, 0.4, 1, 0.6, 40)
		if angle == 90 {
			along, across = across, along
		}
		if along > 0.2 || across < 0.35 {
			t.Errorf("at %v degrees: %.2f high along it, %.2f across", angle, along, across)
		}
	}
}

func TestSketchPutsThingsWhereTheyAreDrawn(t *testing.T) {
	m := generate(t, params("sketch", 512))
	means := [4]float64{}
	for band := range 4 {
		for y := band*128 + 24; y < band*128+104; y++ {
			for x := range 512 {
				means[band] += float64(m.At(x, y)) / 80 / 512
			}
		}
	}
	if s := share(m, 0, 0, 1, 0.18, 20); s > 0 {
		t.Errorf("%.0f%% of the sea is land", s*100)
	}
	if s := share(m, 0, 0.32, 1, 1, 20); s < 1 {
		t.Errorf("%.0f%% of the land is sea", 100-s*100)
	}
	if !(means[1] < 28 && means[2] > means[1]+4 && means[3] > means[2]+10) {
		t.Errorf("mean heights from south to north: %.1f", means)
	}
}

func TestCoastStaysAtItsHeight(t *testing.T) {
	p := params("coast", 256)
	p.Shore = 20
	a := generate(t, p)
	p.Min, p.Max = -30, 200
	b := generate(t, p)
	for i := range a.Heights {
		if (a.Heights[i] > 20.01) != (b.Heights[i] > 20.02) && math.Abs(float64(a.Heights[i]-20)) > 0.1 {
			t.Fatalf("land and sea changed places: %v and %v", a.Heights[i], b.Heights[i])
		}
	}
}
