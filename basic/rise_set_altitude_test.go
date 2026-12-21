// 被测契约：上缘、标准气象下的 0° 穿越与现有日出日落一致；高纬状态与相切判定正确。
package basic

import (
	"math"
	"testing"
	"time"
)

func beijingDate(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
}

func TestSkyAltitudeCrossingMatchesSunriseAtHorizon(t *testing.T) {
	jd := Date2JD(beijingDate(2025, 3, 20))
	rise, err := GetSunRiseTimeWithAtmosphere(jd, 116.4, 39.9, 8, 0, 1010, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	set, _ := GetSunSetTimeWithAtmosphere(jd, 116.4, 39.9, 8, 0, 1010, 10, nil)
	got, err := SkyAltitudeCrossingWithInstance(SkySun, jd, 116.4, 39.9, 8, 0, 0, AltitudeCrossingOptions{}, nil)
	if err != nil || got.State != AltitudeCrosses {
		t.Fatalf("state %v err %v", got.State, err)
	}
	if d := math.Abs(got.Rise-rise) * 86400; d > 2 {
		t.Errorf("rise differs by %.2f s", d)
	}
	if d := math.Abs(got.Set-set) * 86400; d > 2 {
		t.Errorf("set differs by %.2f s", d)
	}
	civil, _ := SkyAltitudeCrossingWithInstance(SkySun, jd, 116.4, 39.9, 8, 0, -6, AltitudeCrossingOptions{Limb: AltitudeLimbCenter, NoRefraction: true}, nil)
	if !(civil.Rise < got.Rise && civil.Set > got.Set) {
		t.Error("civil twilight must bracket sunrise and sunset")
	}
}

func TestSkyAltitudeCrossingStates(t *testing.T) {
	summer := Date2JD(beijingDate(2025, 6, 21))
	winter := Date2JD(beijingDate(2025, 12, 21))
	above, _ := SkyAltitudeCrossingWithInstance(SkySun, summer, 20, 78, 0, 0, 0, AltitudeCrossingOptions{}, nil)
	below, _ := SkyAltitudeCrossingWithInstance(SkySun, winter, 20, 78, 0, 0, 0, AltitudeCrossingOptions{}, nil)
	if above.State != AltitudeAlwaysAbove || below.State != AltitudeAlwaysBelow {
		t.Errorf("polar states %v %v", above.State, below.State)
	}
	peak := 90 - 39.9 + 23.4366
	tangent, _ := SkyAltitudeCrossingWithInstance(SkySun, summer, 116.4, 39.9, 8, 0, peak, AltitudeCrossingOptions{Limb: AltitudeLimbCenter, NoRefraction: true}, nil)
	if tangent.State == AltitudeCrosses && !math.IsNaN(tangent.Rise) && !math.IsNaN(tangent.Set) && (tangent.Set-tangent.Rise)*1440 > 30 {
		t.Errorf("near-peak altitude should graze, got %+v", tangent)
	}
	if _, err := SkyAltitudeCrossingWithInstance(SkySun, summer, 0, 95, 0, 0, 0, AltitudeCrossingOptions{}, nil); err == nil {
		t.Error("invalid latitude must fail")
	}
}

func TestStarAndPlanetAltitudeCrossing(t *testing.T) {
	jd := Date2JD(beijingDate(2025, 3, 20))
	star, err := StarAltitudeCrossing(jd, 101.287, -16.716, 116.4, 39.9, 8, 10, AltitudeCrossingOptions{})
	if err != nil || star.State != AltitudeCrosses || math.IsNaN(star.Rise) || math.IsNaN(star.Set) {
		t.Fatalf("Sirius at 10°: %+v %v", star, err)
	}
	mars, err := SkyAltitudeCrossingWithInstance(SkyMars, jd, 116.4, 39.9, 8, 0, 0, AltitudeCrossingOptions{}, nil)
	if err != nil || mars.State != AltitudeCrosses {
		t.Fatalf("mars: %+v %v", mars, err)
	}
}

func TestAltitudeCrossingFindsNearPeakCrossings(t *testing.T) {
	jd := Date2JD(beijingDate(2025, 3, 20))
	options := AltitudeCrossingOptions{NoRefraction: true}
	for ra := 0.0; ra < 360; ra += 15 {
		got, err := StarAltitudeCrossing(jd, ra, 19.9, 116.4, 39.9, 8, 69.999, options)
		if err != nil || got.State != AltitudeCrosses || got.MaxResidual <= 0 {
			t.Fatalf("ra %v: %+v %v", ra, got, err)
		}
		if !math.IsNaN(got.Rise) && !math.IsNaN(got.Set) && !(got.Rise < got.Set && (got.Set-got.Rise)*1440 < 10) {
			t.Errorf("ra %v: rise %v set %v", ra, got.Rise, got.Set)
		}
		if math.IsNaN(got.Rise) && math.IsNaN(got.Set) {
			t.Errorf("ra %v: no crossing", ra)
		}
	}
	missed, _ := StarAltitudeCrossing(jd, 90, 19.9, 116.4, 39.9, 8, 70.01, options)
	if missed.State != AltitudeAlwaysBelow {
		t.Errorf("above peak: %+v", missed)
	}
}

func TestAltitudeCrossingFlatCurveCost(t *testing.T) {
	calls := 0
	got, err := altitudeCrossing(2461041.5, 2461042.5, 90, 0, 0,
		AltitudeCrossingOptions{NoRefraction: true}, func(float64) (float64, float64) {
			calls++
			return -16.716, 0
		})
	if err != nil || got.State != AltitudeAlwaysBelow || !math.IsNaN(got.Rise) || !math.IsNaN(got.Set) {
		t.Fatalf("got %+v, err=%v", got, err)
	}
	if calls > 200 {
		t.Fatalf("flat curve required %d evaluations", calls)
	}
}

func TestAltitudeCrossingExcludesNextDayMidnight(t *testing.T) {
	options := AltitudeCrossingOptions{Limb: AltitudeLimbCenter, NoRefraction: true}
	day1 := time.Date(2025, time.January, 6, 0, 0, 0, 0, time.UTC)
	day2 := day1.AddDate(0, 0, 1)
	target := HMoonHeight(Date2JD(day2.UTC()), 0, 40, 0)

	first, err := SkyAltitudeCrossingOnDate(SkyMoon, day1, 0, 40, 0, target, options, nil)
	if err != nil {
		t.Fatalf("day1 err=%v", err)
	}
	if first.HasSet && !first.Set.Before(day2) {
		t.Fatalf("day1 recorded next-day midnight set: %v", first.Set)
	}
	second, err := SkyAltitudeCrossingOnDate(SkyMoon, day2, 0, 40, 0, target, options, nil)
	if err != nil {
		t.Fatalf("day2 err=%v", err)
	}
	if !second.HasSet || second.Set.Before(day2) || second.Set.Sub(day2) > time.Second {
		t.Fatalf("day2 should own the midnight crossing, got %+v", second)
	}

	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("America/New_York tzdata unavailable: %v", err)
	}
	dstDay := time.Date(2026, time.March, 8, 0, 0, 0, 0, ny)
	nextDay := time.Date(2026, time.March, 9, 0, 0, 0, 0, ny)
	ra, dec, lon, lat := 100.0, 20.0, -74.0, 40.7
	midnightAlt := StarHeight(Date2JD(nextDay.UTC()), ra, dec, lon, lat, 0)
	if !isFiniteFloat(midnightAlt) {
		t.Fatalf("invalid DST midnight altitude: %v", midnightAlt)
	}
	dstRes, err := StarAltitudeCrossingOnDate(dstDay, ra, dec, lon, lat, midnightAlt, options)
	if err != nil {
		t.Fatalf("dstDay err=%v", err)
	}
	nextRes, err := StarAltitudeCrossingOnDate(nextDay, ra, dec, lon, lat, midnightAlt, options)
	if err != nil {
		t.Fatalf("nextDay err=%v", err)
	}
	if nextRes.HasSet && nextRes.Set.Equal(nextDay) {
		if dstRes.HasSet && nextDay.Sub(dstRes.Set) < time.Minute {
			t.Fatalf("DST day duplicated next-day midnight set: dst=%v next=%v", dstRes.Set, nextRes.Set)
		}
	} else if nextRes.HasRise && nextRes.Rise.Equal(nextDay) {
		if dstRes.HasRise && nextDay.Sub(dstRes.Rise) < time.Minute {
			t.Fatalf("DST day duplicated next-day midnight rise: dst=%v next=%v", dstRes.Rise, nextRes.Rise)
		}
	} else {
		t.Fatalf("nextDay should hit exact midnight %v, got %+v", nextDay, nextRes)
	}

	shanghai := time.FixedZone("Asia/Shanghai", 8*3600)
	shDay := time.Date(2025, time.January, 7, 0, 0, 0, 0, shanghai)
	shMoonAlt := HMoonHeight(Date2JD(shDay.UTC()), 116.4, 39.9, 0)
	shMoon, err := SkyAltitudeCrossingOnDate(SkyMoon, shDay, 116.4, 39.9, 0, shMoonAlt, options, nil)
	if err != nil {
		t.Fatalf("shanghai moon err=%v", err)
	}
	if !shMoon.HasSet || !shMoon.Set.Equal(shDay) {
		t.Fatalf("shanghai moon midnight set=%v (has=%v), want exact %v", shMoon.Set, shMoon.HasSet, shDay)
	}
	shStarAlt := StarHeight(Date2JD(shDay.UTC()), 100, 20, 116.4, 39.9, 0)
	shStar, err := StarAltitudeCrossingOnDate(shDay, 100, 20, 116.4, 39.9, shStarAlt, options)
	if err != nil {
		t.Fatalf("shanghai star err=%v", err)
	}
	if (shStar.HasRise && shStar.Rise.Before(shDay)) || (shStar.HasSet && shStar.Set.Before(shDay)) {
		t.Fatalf("shanghai star midnight crossing fell into previous day: %+v", shStar)
	}
	if (!shStar.HasRise || !shStar.Rise.Equal(shDay)) && (!shStar.HasSet || !shStar.Set.Equal(shDay)) {
		t.Fatalf("shanghai star should hit exact local midnight %v, got %+v", shDay, shStar)
	}
}

func TestAltitudeCrossingHistoricalHybridCalendarDates(t *testing.T) {
	options := AltitudeCrossingOptions{NoRefraction: true}
	oct4 := time.Date(1582, time.October, 4, 0, 0, 0, 0, time.UTC)
	if start, end, _ := civilDayWindow(oct4); end-start != 1 {
		t.Fatalf("1582-10-04 window length = %.6f days, want 1", end-start)
	}
	if _, err := StarAltitudeCrossingOnDate(oct4, 100, 20, 0, 40, 0, options); err != nil {
		t.Fatalf("1582-10-04 star crossing err=%v", err)
	}

	feb28 := time.Date(1500, time.February, 28, 0, 0, 0, 0, time.UTC)
	if start, end, _ := civilDayWindow(feb28); end-start != 1 {
		t.Fatalf("1500-02-28 window length = %.6f days, want 1", end-start)
	}
	moonFeb28, err := SkyAltitudeCrossingOnDate(SkyMoon, feb28, -115, 40, 0, 0, AltitudeCrossingOptions{Limb: AltitudeLimbCenter, NoRefraction: true}, nil)
	if err != nil {
		t.Fatalf("1500-02-28 moon crossing err=%v", err)
	}
	if moonFeb28.HasSet {
		t.Fatalf("1500-02-28 should have no moonset within 24h window, got %v", moonFeb28.Set)
	}

	shanghai := time.FixedZone("CST", 8*3600)
	mar1 := time.Date(1500, time.March, 1, 0, 0, 0, 0, shanghai)
	gotMar1, err := StarAltitudeCrossingOnDate(mar1, 100, 20, 116.4, 39.9, 0, options)
	if err != nil || !gotMar1.HasRise {
		t.Fatalf("1500-03-01 UTC+8 star crossing: got %+v err=%v", gotMar1, err)
	}
	rawMar1, err := StarAltitudeCrossing(Date2JD(mar1), 100, 20, 116.4, 39.9, 8, 0, options)
	if err != nil || math.IsNaN(rawMar1.Rise) {
		t.Fatalf("1500-03-01 UTC+8 raw star crossing: got %+v err=%v", rawMar1, err)
	}
	wantRise := JD2DateByZone(rawMar1.Rise-8.0/24.0, shanghai, false)
	if diff := math.Abs(gotMar1.Rise.Sub(wantRise).Seconds()); diff > 1 {
		t.Fatalf("1500-03-01 UTC+8 star rise=%v, want %v (diff=%.3fs)", gotMar1.Rise, wantRise, diff)
	}

	oct15 := time.Date(1582, time.October, 15, 0, 0, 0, 0, shanghai)
	gotOct15, err := StarAltitudeCrossingOnDate(oct15, 100, 20, 0, 40, 0, options)
	if err != nil || !gotOct15.HasRise || gotOct15.Rise.Year() != 1582 || gotOct15.Rise.Month() != time.October || gotOct15.Rise.Day() != 15 || gotOct15.Rise.Hour() != 5 {
		t.Fatalf("1582-10-15 UTC+8 star rise=%v (has=%v, err=%v), want 1582-10-15 05:56", gotOct15.Rise, gotOct15.HasRise, err)
	}

	gotMar1Early, err := StarAltitudeCrossingOnDate(mar1, 210, 20, 0, 40, 0, options)
	if err != nil || !gotMar1Early.HasRise || gotMar1Early.Rise.Year() != 1500 || gotMar1Early.Rise.Month() != time.March || gotMar1Early.Rise.Day() != 1 || gotMar1Early.Rise.Hour() != 3 {
		t.Fatalf("1500-03-01 UTC+8 RA=210 star rise=%v (has=%v, err=%v), want 1500-03-01 03:37", gotMar1Early.Rise, gotMar1Early.HasRise, err)
	}
}

func TestAltitudeCrossingMidnightDSTTransition(t *testing.T) {
	options := AltitudeCrossingOptions{NoRefraction: true}
	t.Run("Africa/Cairo", func(t *testing.T) {
		cairo, err := time.LoadLocation("Africa/Cairo")
		if err != nil {
			t.Skipf("Africa/Cairo tzdata unavailable: %v", err)
		}
		_, off23 := time.Date(2026, time.April, 23, 12, 0, 0, 0, cairo).Zone()
		_, off24 := time.Date(2026, time.April, 24, 12, 0, 0, 0, cairo).Zone()
		if off23 != 2*3600 || off24 != 3*3600 {
			t.Skipf("Africa/Cairo tzdata lacks 2026-04-24 DST transition (%d -> %d)", off23, off24)
		}
		day23 := time.Date(2026, time.April, 23, 0, 0, 0, 0, cairo)
		day24 := time.Date(2026, time.April, 24, 0, 0, 0, 0, cairo)
		day25 := time.Date(2026, time.April, 25, 0, 0, 0, 0, cairo)

		r23, err := StarAltitudeCrossingOnDate(day23, 104, 20, 31.2, 30, 0, options)
		if err != nil || !r23.HasSet || r23.Set.Day() != 23 || r23.Set.Hour() != 23 {
			t.Fatalf("2026-04-23 Cairo set=%v (has=%v, err=%v), want 23:31", r23.Set, r23.HasSet, err)
		}
		r24, err := StarAltitudeCrossingOnDate(day24, 104, 20, 31.2, 30, 0, options)
		if err != nil || r24.HasSet {
			t.Fatalf("2026-04-24 Cairo should have no set, got %v (has=%v, err=%v)", r24.Set, r24.HasSet, err)
		}
		r25, err := StarAltitudeCrossingOnDate(day25, 104, 20, 31.2, 30, 0, options)
		if err != nil || !r25.HasSet || r25.Set.Day() != 25 || r25.Set.Hour() != 0 {
			t.Fatalf("2026-04-25 Cairo set=%v (has=%v, err=%v), want 00:28", r25.Set, r25.HasSet, err)
		}
	})

	t.Run("America/Santiago", func(t *testing.T) {
		santiago, err := time.LoadLocation("America/Santiago")
		if err != nil {
			t.Skipf("America/Santiago tzdata unavailable: %v", err)
		}
		s5 := time.Date(2026, time.September, 5, 12, 0, 0, 0, santiago)
		s6 := time.Date(2026, time.September, 6, 12, 0, 0, 0, santiago)
		s7 := time.Date(2026, time.September, 7, 12, 0, 0, 0, santiago)
		_, off5 := s5.Zone()
		_, off6 := s6.Zone()
		if off5 != -4*3600 || off6 != -3*3600 {
			t.Skipf("America/Santiago tzdata lacks 2026-09-06 DST transition (%d -> %d)", off5, off6)
		}
		s5Start, s5End, _ := civilDayWindow(s5)
		s6Start, s6End, _ := civilDayWindow(s6)
		s7Start, _, _ := civilDayWindow(s7)
		if s5End != s6Start || s6End != s7Start {
			t.Fatalf("Santiago DST boundaries misaligned: s5End=%.9f s6Start=%.9f s6End=%.9f s7Start=%.9f",
				s5End, s6Start, s6End, s7Start)
		}
		if math.Abs((s5End-s5Start)*24-24) > 1e-6 || math.Abs((s6End-s6Start)*24-23) > 1e-6 {
			t.Fatalf("Santiago DST day lengths: Sep5=%.4fh Sep6=%.4fh, want 24h and 23h",
				(s5End-s5Start)*24, (s6End-s6Start)*24)
		}
		probe := time.Date(2026, time.September, 5, 23, 30, 0, 0, santiago)
		probeAlt := StarHeight(Date2JD(probe.UTC()), 100, -20, -70.65, -33.45, 0)
		gotS5, err := StarAltitudeCrossingOnDate(s5, 100, -20, -70.65, -33.45, probeAlt, options)
		if err != nil {
			t.Fatalf("Santiago Sep5 err=%v", err)
		}
		gotS6, err := StarAltitudeCrossingOnDate(s6, 100, -20, -70.65, -33.45, probeAlt, options)
		if err != nil {
			t.Fatalf("Santiago Sep6 err=%v", err)
		}
		hitS5 := (gotS5.HasRise && math.Abs(gotS5.Rise.Sub(probe).Seconds()) < 1) ||
			(gotS5.HasSet && math.Abs(gotS5.Set.Sub(probe).Seconds()) < 1)
		hitS6 := (gotS6.HasRise && math.Abs(gotS6.Rise.Sub(probe).Seconds()) < 1) ||
			(gotS6.HasSet && math.Abs(gotS6.Set.Sub(probe).Seconds()) < 1)
		if !hitS5 || hitS6 {
			t.Fatalf("2026-09-05 23:30 Santiago should belong solely to Sep5: s5=%+v s6=%+v", gotS5, gotS6)
		}
	})
}
