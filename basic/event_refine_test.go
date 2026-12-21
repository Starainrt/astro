package basic

import (
	"math"
	"testing"
)

func TestEventZeroRefineFindsNearbyRoot(t *testing.T) {
	root := 0.123456789
	got := eventZeroRefine(root+0.00002, 0.0003, 1e-7, func(x float64) float64 {
		return x - root
	})
	if math.Abs(got-root) > 1e-12 {
		t.Fatalf("got %.15f want %.15f", got, root)
	}
}

func TestEventZeroRefineFallsBackToFixedScan(t *testing.T) {
	got := eventZeroRefine(0.1, 1, 0.1, func(x float64) float64 {
		return x*x + 1
	})
	if math.Abs(got) > 1e-12 {
		t.Fatalf("got %.15f want 0", got)
	}
}

// 48 次迭代用尽后括号仍宽于容差时不能谎报"已抛光"：调用方把 ok 当作精度保证。
func TestEventBracketSecantRootRejectsUnpolishedRoot(t *testing.T) {
	linear := func(x float64) float64 { return x - 0.5 }
	if _, ok := eventBracketSecantRoot(0, 1, -0.5, 0.5, 1e-9, linear); !ok {
		t.Fatalf("normal tolerance should return ok=true")
	}
	// 无理根（sqrt(2)）永远取不到精确零，容差又低于该量级的 ULP：必须报 false。
	irrational := func(x float64) float64 { return x*x - 2 }
	if _, ok := eventBracketSecantRoot(0, 2, -2, 2, 1e-25, irrational); ok {
		t.Fatalf("unreachable tolerance must not report a polished root")
	}
	if _, ok := eventBracketSecantRoot(0, 2, -2, 2, 1e-12, irrational); !ok {
		t.Fatalf("reachable tolerance should still report ok=true")
	}
}

func TestEventRiseSetRefinesShiftedCandidate(t *testing.T) {
	const start = 2461041.5
	const root = start + 0.25
	for _, shift := range []float64{-1, 1} {
		for _, rising := range []bool{false, true} {
			calls := 0
			direction := -1.0
			if rising {
				direction = 1
			}
			got, err := eventRiseSetOnCivilDay(root+shift+0.0001, direction, start, rising, nil, func(jd float64) float64 {
				calls++
				return direction * math.Sin(2*math.Pi*(jd-root))
			})
			if err != nil || math.Abs(got-root) > 1e-9 {
				t.Fatalf("shift=%g rising=%v: got %.12f, err=%v", shift, rising, got, err)
			}
			if calls > 12 {
				t.Fatalf("shift=%g rising=%v: %d evaluations", shift, rising, calls)
			}
		}
	}
}

func TestEventRiseSetShiftedCandidateKeepsFirstCrossingOfTwo(t *testing.T) {
	const start = 2461041.5
	const period = 0.96
	const first = start + 0.01
	const second = first + period
	got, err := eventRiseSetOnCivilDay(second-1, 1, start, true, nil, func(jd float64) float64 {
		return math.Sin(2 * math.Pi * (jd - first) / period)
	})
	if err != nil || math.Abs(got-first) > 1e-8 {
		t.Fatalf("got %.12f, err=%v, want first crossing %.12f", got, err, first)
	}
}

func TestEventDirectionalRiseSetSearchBoundaries(t *testing.T) {
	const start = 2461041.5
	for _, test := range []struct {
		name    string
		root    float64
		rising  bool
		wantErr error
	}{
		{"rise at start", start, true, nil},
		{"set at start", start, false, nil},
		{"rise at end", start + 1, true, ErrNotOnThisDate},
		{"set at end", start + 1, false, ErrNotOnThisDate},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := eventDirectionalRiseSetSearch(start, test.rising, nil, func(jd float64) float64 {
				if test.rising {
					return jd - test.root
				}
				return test.root - jd
			})
			if err != test.wantErr || (err == nil && got != test.root) {
				t.Fatalf("got %.12f, err=%v, want %.12f, err=%v", got, err, test.root, test.wantErr)
			}
		})
	}
}

func TestEventDirectionalRiseSetSearchGrazing(t *testing.T) {
	const start = 2461041.5
	for _, offset := range []float64{0.00123, 0.30123, 0.99877} {
		for _, rising := range []bool{false, true} {
			peak := start + offset
			got, err := eventDirectionalRiseSetSearch(start, rising, nil, func(jd float64) float64 {
				return 0.0001*0.0001 - (jd-peak)*(jd-peak)
			})
			want := peak + 0.0001
			if rising {
				want = peak - 0.0001
			}
			if err != nil || math.Abs(got-want) > 1e-9 {
				t.Fatalf("offset=%g rising=%v: got %.12f, err=%v, want %.12f", offset, rising, got, err, want)
			}
		}
	}
}

func TestEventDirectionalRiseSetSearchNoEventCost(t *testing.T) {
	for _, test := range []struct {
		value    float64
		fallback error
		wantErr  error
	}{
		{-1, nil, ErrNeverRise},
		{1, nil, ErrNeverSet},
		{0, nil, ErrNotOnThisDate},
		{1, ErrNeverRise, ErrNeverRise},
	} {
		calls := 0
		_, err := eventDirectionalRiseSetSearch(2461041.5, true, test.fallback, func(float64) float64 {
			calls++
			return test.value
		})
		if err != test.wantErr {
			t.Fatalf("value=%g: err=%v, want %v", test.value, err, test.wantErr)
		}
		if calls > 200 {
			t.Fatalf("value=%g: %d evaluations", test.value, calls)
		}
	}
}
