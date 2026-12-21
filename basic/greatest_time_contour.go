package basic

import (
	"math"
	"time"

	"github.com/starainrt/astro/internal/geodata"
)

// 等时线（食甚/掩甚时刻等值线）的共享常量与工具。
// 两个等时线实现（日食、月掩）用同一套容差与时刻取值生成规则，避免口径漂移。

const (
	// greatestTimeContourCoverToleranceKM 是"该点是否已被已绘等时线覆盖"的距离门限。
	// 判据必须用点到折线的距离：同一条曲线被两个种子各画一次时该距离约为 0，而折线弦高在
	// 1.5° 步长下最大几 km，所以 10 km 既不会漏判重复，也远小于不同支路的间距。
	greatestTimeContourCoverToleranceKM = 10.0
	// greatestTimeContourCorrectionBacktracking 是牛顿投影跳出定义域时按二分回退的次数。
	greatestTimeContourCorrectionBacktracking = 6
	// greatestTimeContourMaxLevels 是单个事件允许的等时线条数上限；超出部分按时间截断，
	// 避免极长事件请求出上万条曲线。
	greatestTimeContourMaxLevels = 64
	// greatestTimeContourResidualTolerance 是残差零点判定的收敛容差。
	greatestTimeContourResidualTolerance = 1e-9
	// greatestTimeContourBisectionIterations 是二分求根的迭代上限。
	greatestTimeContourBisectionIterations = 64
)

var greatestTimeContourPolarSeedLatitudes = [...]float64{86, 87, 88, 89, 89.5, 89.9}

func greatestTimeContourBasis(longitude, latitude float64) (pos, east, north [3]float64) {
	sinLon, cosLon := math.Sincos(longitude * rad)
	sinLat, cosLat := math.Sincos(latitude * rad)
	pos = [3]float64{cosLat * cosLon, cosLat * sinLon, sinLat}
	east = [3]float64{-sinLon, cosLon, 0}
	north = [3]float64{-sinLat * cosLon, -sinLat * sinLon, cosLat}
	return pos, east, north
}

func greatestTimeContourTangent3D(longitude, latitude, east, north float64) [3]float64 {
	_, e, n := greatestTimeContourBasis(longitude, latitude)
	return [3]float64{
		east*e[0] + north*n[0],
		east*e[1] + north*n[1],
		east*e[2] + north*n[2],
	}
}

func greatestTimeContourDot3D(a, b [3]float64) float64 {
	return a[0]*b[0] + a[1]*b[1] + a[2]*b[2]
}

// greatestTimeContourStepSphere 沿单位球面大圆前推局部东/北角距（度），避免极区经度奇异性。
func greatestTimeContourStepSphere(longitude, latitude, eastDegrees, northDegrees float64) (float64, float64) {
	angleDegrees := math.Hypot(eastDegrees, northDegrees)
	if angleDegrees == 0 {
		return longitude, latitude
	}
	pos, e, n := greatestTimeContourBasis(longitude, latitude)
	dirEast, dirNorth := eastDegrees/angleDegrees, northDegrees/angleDegrees
	dir := [3]float64{
		dirEast*e[0] + dirNorth*n[0],
		dirEast*e[1] + dirNorth*n[1],
		dirEast*e[2] + dirNorth*n[2],
	}
	sinA, cosA := math.Sincos(angleDegrees * rad)
	next := [3]float64{
		pos[0]*cosA + dir[0]*sinA,
		pos[1]*cosA + dir[1]*sinA,
		pos[2]*cosA + dir[2]*sinA,
	}
	z := math.Max(-1, math.Min(1, next[2]))
	return geodata.NormalizeLongitude(math.Atan2(next[1], next[0]) / rad), math.Asin(z) / rad
}

// greatestTimeContourDifference 优先用中心差分，一侧越界时退化为单侧差分。
func greatestTimeContourDifference(center, positive, negative, step float64, positiveOK, negativeOK bool) (float64, bool) {
	switch {
	case positiveOK && negativeOK:
		return (positive - negative) / (2 * step), true
	case positiveOK:
		return (positive - center) / step, true
	case negativeOK:
		return (center - negative) / step, true
	}
	return 0, false
}

// greatestTimeContourBisect 在 [left,right] 上二分求残差零点；residual 在定义域外返回 NaN。
func greatestTimeContourBisect(
	residual func(longitude, latitude float64) float64,
	left, right, latitude, leftValue float64,
) (float64, bool) {
	for iteration := 0; iteration < greatestTimeContourBisectionIterations; iteration++ {
		middle := (left + right) / 2
		middleValue := residual(middle, latitude)
		if !finite(middleValue) {
			return 0, false
		}
		if math.Abs(middleValue) <= greatestTimeContourResidualTolerance || right-left <= 1e-9 {
			return middle, true
		}
		if leftValue*middleValue <= 0 {
			right = middle
		} else {
			left, leftValue = middle, middleValue
		}
	}
	return (left + right) / 2, true
}

// greatestTimeContourTickTolerance 是对齐网格在窗口边界上的容差，远小于任何合法步长。
const greatestTimeContourTickTolerance = time.Millisecond

// greatestTimeContourLevel 是一条等时线对应的时刻取值：TT 儒略日与它对应的时刻必须成对传递，
// 前者用于求根，后者用于标注（按步长生成时它是原始对齐时刻，避免 JDE 往返把整分截断成前一分钟）。
type greatestTimeContourLevel struct {
	tt float64
	at time.Time
}

// greatestTimeContourAlignedLevels 生成覆盖 [startTT,endTT] 且对齐到 step 整刻度的时刻取值，
// 最多 maxLevels 条；起点或终点恰好落在整刻度上时该刻度只生成一次。
func greatestTimeContourAlignedLevels(startTT, endTT float64, step time.Duration, maxLevels int) []greatestTimeContourLevel {
	if step <= 0 || maxLevels <= 0 || endTT <= startTT {
		return nil
	}
	start := greatestTimeContourTTToUTC(startTT)
	first := start.Truncate(step)
	// TT 儒略日往返有约 40 µs（1 ULP）误差，恰好落在整刻度上的窗口边界会算到刻度外一点点，容差按 1 ms 给。
	if first.Add(greatestTimeContourTickTolerance).Before(start) {
		first = first.Add(step)
	}
	end := greatestTimeContourTTToUTC(endTT)
	levels := make([]greatestTimeContourLevel, 0, maxLevels)
	for current := first; !current.Add(-greatestTimeContourTickTolerance).After(end) && len(levels) < maxLevels; current = current.Add(step) {
		levels = append(levels, greatestTimeContourLevel{tt: greatestTimeContourUTCToTT(current), at: current})
	}
	return levels
}

// greatestTimeContourTTToUTC 把 TT 儒略日换成对应的 UTC 时刻。
func greatestTimeContourTTToUTC(tt float64) time.Time {
	return JD2DateByZone(TT2UTC(tt), time.UTC, false)
}

// greatestTimeContourUTCToTT 把 UTC 时刻换成对应的 TT 儒略日。
func greatestTimeContourUTCToTT(value time.Time) float64 {
	return UTC2TT(Date2JD(value.UTC()))
}

func greatestTimeContourCross3D(a, b [3]float64) [3]float64 {
	return [3]float64{
		a[1]*b[2] - a[2]*b[1],
		a[2]*b[0] - a[0]*b[2],
		a[0]*b[1] - a[1]*b[0],
	}
}

func greatestTimeContourArcDegrees(a, b [3]float64) float64 {
	dx, dy, dz := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	halfChord := 0.5 * math.Sqrt(dx*dx+dy*dy+dz*dz)
	if halfChord >= 1 {
		return 180
	}
	return 2 * math.Asin(halfChord) / rad
}

// greatestTimeContourPointSegmentKM 返回点到球面大圆弧段的距离（km）。
func greatestTimeContourPointSegmentKM(longitude, latitude, startLongitude, startLatitude, endLongitude, endLatitude float64) float64 {
	point, _, _ := greatestTimeContourBasis(longitude, latitude)
	start, _, _ := greatestTimeContourBasis(startLongitude, startLatitude)
	end, _, _ := greatestTimeContourBasis(endLongitude, endLatitude)
	normal := greatestTimeContourCross3D(start, end)
	normalSquared := greatestTimeContourDot3D(normal, normal)
	if normalSquared > 1e-24 {
		projScale := greatestTimeContourDot3D(point, normal) / normalSquared
		projected := [3]float64{
			point[0] - projScale*normal[0],
			point[1] - projScale*normal[1],
			point[2] - projScale*normal[2],
		}
		if greatestTimeContourDot3D(greatestTimeContourCross3D(start, projected), normal) >= 0 &&
			greatestTimeContourDot3D(greatestTimeContourCross3D(projected, end), normal) >= 0 {
			sine := math.Min(1, math.Abs(greatestTimeContourDot3D(point, normal))/math.Sqrt(normalSquared))
			return (math.Asin(sine) / rad) * geodata.EarthKMPerDegree
		}
	}
	return math.Min(greatestTimeContourArcDegrees(point, start), greatestTimeContourArcDegrees(point, end)) * geodata.EarthKMPerDegree
}
