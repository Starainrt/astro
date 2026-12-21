package kml

import (
	"encoding/json"
	"encoding/xml"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/starainrt/astro"
	"github.com/starainrt/astro/basic"
	"github.com/starainrt/astro/eclipse"
	"github.com/starainrt/astro/geojson"
	"github.com/starainrt/astro/moon"
)

// 契约：调色板按 (event, role) 派发、role 分层、时间变 TimeStamp、环闭合与朝向、UT1 折回 UTC、LookAt 跨反经线。

func convert(t *testing.T, input string, options Options) kmlRoot {
	t.Helper()
	out, err := FromGeoJSON([]byte(input), options)
	if err != nil {
		t.Fatalf("FromGeoJSON: %v", err)
	}
	if !strings.HasPrefix(string(out), "<?xml") {
		t.Fatalf("输出缺少 XML 声明：%q", string(out[:20]))
	}
	var root kmlRoot
	if err := xml.Unmarshal(out, &root); err != nil {
		t.Fatalf("解析输出的 KML 失败：%v\n%s", err, out)
	}
	return root
}

func styleByID(t *testing.T, root kmlRoot, id string) kmlStyle {
	t.Helper()
	for _, style := range root.Document.Styles {
		if style.ID == id {
			return style
		}
	}
	t.Fatalf("找不到样式 %q", id)
	return kmlStyle{}
}

func placemarksOfRole(root kmlRoot, role string) []placemark {
	var out []placemark
	for _, folder := range root.Document.Folders {
		for _, item := range folder.Placemarks {
			if strings.HasSuffix(item.StyleURL, "-"+role) {
				out = append(out, item)
			}
		}
	}
	return out
}

func feature(event, role, geometry string, properties string) string {
	props := `{"event":"` + event + `","role":"` + role + `"`
	if properties != "" {
		props += "," + properties
	}
	props += "}"
	return `{"type":"Feature","properties":` + props + `,"geometry":` + geometry + `}`
}

func collection(features ...string) string {
	return `{"type":"FeatureCollection","features":[` + strings.Join(features, ",") + `]}`
}

const lineGeometry = `{"type":"LineString","coordinates":[[120,30],[121,31]]}`

func TestPaletteFollowsRoleAndEvent(t *testing.T) {
	input := collection(
		feature("solar-eclipse", "central-band", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
		feature("solar-eclipse", "center-line", lineGeometry, ""),
		feature("solar-eclipse", "greatest-time-line", lineGeometry, ""),
		feature("solar-eclipse", "magnitude-line", lineGeometry, ""),
		feature("solar-eclipse", "visibility-boundary", lineGeometry, `"phase":"start","horizon":"rise"`),
		feature("lunar-occultation", "partial-band", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
		feature("solar-eclipse", "partial-band", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
		feature("lunar-occultation", "total-band", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
		feature("lunar-occultation", "visibility-boundary", lineGeometry, ""),
		feature("lunar-eclipse", "visible-during-eclipse", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
		feature("lunar-eclipse", "visible-throughout-eclipse", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
		feature("lunar-eclipse", "penumbra-moonrise", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
		feature("lunar-eclipse", "penumbra-moonset", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
	)
	root := convert(t, input, Options{})

	cases := []struct {
		id      string
		line    string
		fill    string
		hasFill bool
		polygon bool
	}{
		{"style-solar-eclipse-central-band", ColorRed, redFill, true, true},
		{"style-solar-eclipse-center-line", ColorBlack, "", false, false},
		{"style-solar-eclipse-greatest-time-line", ColorGreen, "", false, false},
		{"style-solar-eclipse-magnitude-line", ColorYellow, "", false, false},
		{"style-solar-eclipse-visibility-boundary", ColorOrange, "", false, false},
		{"style-solar-eclipse-partial-band", ColorOrange, "", false, true},
		{"style-lunar-occultation-partial-band", ColorYellow, yellowFill, true, true},
		{"style-lunar-occultation-total-band", ColorYellow, yellowFill, true, true},
		{"style-lunar-occultation-visibility-boundary", ColorOrange, "", false, false},
		{"style-lunar-eclipse-visible-during-eclipse", ColorOrange, "", false, true},
		{"style-lunar-eclipse-visible-throughout-eclipse", ColorOrange, "", false, true},
		{"style-lunar-eclipse-penumbra-moonrise", penumbraMoonriseColor, penumbraMoonriseFill, true, true},
		{"style-lunar-eclipse-penumbra-moonset", penumbraMoonsetColor, penumbraMoonsetFill, true, true},
	}
	for _, tc := range cases {
		style := styleByID(t, root, tc.id)
		if style.LineStyle == nil || style.LineStyle.Color != tc.line {
			t.Errorf("%s 线色 = %+v, want %s", tc.id, style.LineStyle, tc.line)
		}
		switch {
		case tc.hasFill:
			if style.PolyStyle == nil || style.PolyStyle.Color != tc.fill || style.PolyStyle.Fill != 1 {
				t.Errorf("%s 填充色 = %+v, want %s", tc.id, style.PolyStyle, tc.fill)
			}
		case tc.polygon:
			// 面要素：显式 fill=0，否则客户端会套用默认白填充。
			if style.PolyStyle == nil || style.PolyStyle.Fill != 0 {
				t.Errorf("%s 应有 fill=0 的 PolyStyle，got %+v", tc.id, style.PolyStyle)
			}
		default:
			if style.PolyStyle != nil {
				t.Errorf("%s 不该有 PolyStyle，got %+v", tc.id, style.PolyStyle)
			}
		}
	}
}

// 契约：只描轮廓的面画成折线（不再有面），有填充的面保留 Polygon 且样式必须显式声明 PolyStyle。
func TestOutlineOnlyPolygonBecomesLine(t *testing.T) {
	input := collection(
		feature("solar-eclipse", "partial-band", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
		feature("solar-eclipse", "central-band", `{"type":"Polygon","coordinates":[[[110,20],[111,21],[112,20],[110,20]]]}`, ""),
		feature("solar-eclipse", "center-line", lineGeometry, ""),
	)
	root := convert(t, input, Options{})
	outline := placemarksOfRole(root, "partial-band")
	if len(outline) != 1 || outline[0].Polygon != nil || outline[0].LineString == nil {
		t.Fatalf("中性面应画成折线：%+v", outline)
	}
	band := placemarksOfRole(root, "central-band")
	if len(band) != 1 || band[0].MultiGeometry == nil {
		t.Fatalf("有填充的面应带 Polygon：%+v", band)
	}
	if len(band[0].MultiGeometry.Polygons) != 1 || len(band[0].MultiGeometry.Lines) != 1 {
		t.Fatalf("有填充的面 = %d 面 / %d 线，want 1/1", len(band[0].MultiGeometry.Polygons), len(band[0].MultiGeometry.Lines))
	}
	style := styleByID(t, root, "style-solar-eclipse-central-band")
	if style.PolyStyle == nil || style.PolyStyle.Fill != 1 || style.PolyStyle.Outline != 0 {
		t.Fatalf("有填充的面样式应写 fill=1 且 outline=0（描边交给折线）：%+v", style.PolyStyle)
	}
	if style := styleByID(t, root, "style-solar-eclipse-center-line"); style.PolyStyle != nil {
		t.Fatalf("线图层不该有 PolyStyle：%+v", style.PolyStyle)
	}
}

// 契约：反经线接缝是拆环的产物，不能在图上画成一条沿换日线的直线；不碰接缝的环仍按闭合折线画。
func TestAntimeridianSeamIsNotDrawn(t *testing.T) {
	input := collection(
		feature("solar-eclipse", "partial-band",
			`{"type":"Polygon","coordinates":[[[170,10],[180,10],[180,-10],[170,-10],[170,10]]]}`, ""),
		feature("solar-eclipse", "partial-band",
			`{"type":"Polygon","coordinates":[[[-180,-10],[-170,-10],[-170,10],[-180,10],[-180,-10]]]}`, ""),
	)
	root := convert(t, input, Options{})
	items := placemarksOfRole(root, "partial-band")
	if len(items) != 2 {
		t.Fatalf("应有两个折线 Placemark：%d", len(items))
	}
	for _, item := range items {
		texts := coordinatesOf(item.geometry)
		if len(texts) == 0 {
			t.Fatal("缺少坐标")
		}
		for _, text := range texts {
			previous := math.NaN()
			for _, token := range strings.Fields(text) {
				longitude, err := strconv.ParseFloat(strings.Split(token, ",")[0], 64)
				if err != nil {
					t.Fatalf("解析经度 %q：%v", token, err)
				}
				if !math.IsNaN(previous) && math.Abs(math.Abs(previous)-180) < 1e-9 && math.Abs(math.Abs(longitude)-180) < 1e-9 {
					t.Fatalf("接缝边被画出来了：%s", text)
				}
				previous = longitude
			}
		}
	}
	plain := convert(t, collection(feature("solar-eclipse", "partial-band",
		`{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, "")), Options{})
	item := placemarksOfRole(plain, "partial-band")[0]
	if item.LineString == nil {
		t.Fatalf("普通环应是一条折线：%+v", item.geometry)
	}
	if first := strings.Split(item.LineString.Coordinates, " ")[0]; !strings.HasSuffix(item.LineString.Coordinates, first) {
		t.Fatalf("不碰接缝的环应闭合：%s", item.LineString.Coordinates)
	}
}

func TestStyleOverrideWins(t *testing.T) {
	input := collection(feature("solar-eclipse", "center-line", lineGeometry, ""))
	root := convert(t, input, Options{Styles: map[string]Style{
		"center-line": {LineColor: "ffffffff", LineWidth: 7},
	}})
	style := styleByID(t, root, "style-solar-eclipse-center-line")
	if style.LineStyle.Color != "ffffffff" || style.LineStyle.Width != 7 {
		t.Fatalf("覆盖未生效：%+v", style.LineStyle)
	}
	// "event/role" 比 "role" 更具体。
	root = convert(t, input, Options{Styles: map[string]Style{
		"center-line":               {LineColor: "ffffffff"},
		"solar-eclipse/center-line": {LineColor: "ff112233"},
	}})
	if got := styleByID(t, root, "style-solar-eclipse-center-line").LineStyle.Color; got != "ff112233" {
		t.Fatalf("event/role 覆盖未优先：%s", got)
	}
}

func TestFoldersAndExtendedData(t *testing.T) {
	input := collection(
		feature("solar-eclipse", "center-line", lineGeometry, `"model":"nasa_bulletin_split_k"`),
		feature("solar-eclipse", "north-limit", lineGeometry, `"model":"nasa_bulletin_split_k"`),
	)
	root := convert(t, input, Options{Name: "2024 日全食"})
	if root.Document.Name != "2024 日全食" {
		t.Fatalf("Document 名 = %q", root.Document.Name)
	}
	if len(root.Document.Folders) != 2 {
		t.Fatalf("图层数 = %d, want 2", len(root.Document.Folders))
	}
	if root.Document.Folders[0].Name != "中心线" || root.Document.Folders[1].Name != "北限" {
		t.Fatalf("图层名 = %q / %q", root.Document.Folders[0].Name, root.Document.Folders[1].Name)
	}
	// 集合级 ExtendedData 收下公共属性，要素级不重复。
	if root.Document.ExtendedData == nil || len(root.Document.ExtendedData.Data) == 0 {
		t.Fatal("缺少 Document ExtendedData")
	}
	for _, folder := range root.Document.Folders {
		for _, item := range folder.Placemarks {
			if item.ExtendedData != nil {
				for _, entry := range item.ExtendedData.Data {
					if entry.Name == "model" {
						t.Fatalf("要素级重复了集合级属性 model")
					}
				}
			}
			if item.LineString == nil || item.LineString.Tessellate != 1 {
				t.Fatalf("线要素缺少 LineString/tessellate：%+v", item.geometry)
			}
		}
	}
	// 英文图层名。
	rootEN := convert(t, input, Options{Language: "en"})
	if rootEN.Document.Folders[0].Name != "Center line" {
		t.Fatalf("英文图层名 = %q", rootEN.Document.Folders[0].Name)
	}
}

func TestTimedSegmentsBecomePlacemarksWithTimeStamps(t *testing.T) {
	input := collection(feature("solar-eclipse", "visible-footprint-sweep",
		`{"type":"MultiLineString","coordinates":[[[100,20],[101,20]],[[102,21],[103,21]]]}`,
		`"times":[["2024-04-08T18:00:00Z","2024-04-08T18:05:00Z"],["2024-04-08T18:10:00Z","2024-04-08T18:15:00Z"]]`))
	root := convert(t, input, Options{})
	items := placemarksOfRole(root, "visible-footprint-sweep")
	if len(items) != 2 {
		t.Fatalf("逐段 Placemark 数 = %d, want 2", len(items))
	}
	if items[0].TimeStamp == nil || items[0].TimeStamp.When != "2024-04-08T18:00:00Z" {
		t.Fatalf("首段 TimeStamp = %+v", items[0].TimeStamp)
	}
	if items[1].TimeStamp == nil || items[1].TimeStamp.When != "2024-04-08T18:10:00Z" {
		t.Fatalf("次段 TimeStamp = %+v", items[1].TimeStamp)
	}
	if items[0].Name != "2024-04-08 18:00:00Z" {
		t.Fatalf("段名 = %q", items[0].Name)
	}
	// 单点要素用 time 属性，标签优先作名字。
	input = collection(feature("solar-eclipse", "time-marker",
		`{"type":"Point","coordinates":[121.5,31.2]}`,
		`"time":"2024-04-08T18:17:20Z","label":"02:17"`))
	root = convert(t, input, Options{})
	items = placemarksOfRole(root, "time-marker")
	if len(items) != 1 || items[0].TimeStamp == nil || items[0].TimeStamp.When != "2024-04-08T18:17:20Z" {
		t.Fatalf("时间标记 = %+v", items)
	}
	if items[0].Name != "02:17" {
		t.Fatalf("时间标记名 = %q, want 标签", items[0].Name)
	}
	if items[0].Point == nil || items[0].Point.AltitudeMode != "clampToGround" {
		t.Fatalf("点几何 = %+v", items[0].geometry)
	}
}

func TestPolygonRingsAreClosedAndOriented(t *testing.T) {
	// 外环顺时针且未闭合，洞逆时针，且带一个超出 ±180 的经度。
	input := collection(feature("solar-eclipse", "central-band",
		`{"type":"Polygon","coordinates":[[[100,20],[100,22],[102,22],[102,20]],[[100.5,20.5],[101.5,20.5],[101.5,21.5],[100.5,21.5]]]}`,
		`"lon_extra":185.5`))
	root := convert(t, input, Options{})
	items := placemarksOfRole(root, "central-band")
	if len(items) != 1 || items[0].MultiGeometry == nil || len(items[0].MultiGeometry.Polygons) != 1 {
		t.Fatalf("有填充的面应是 MultiGeometry 里的一个 Polygon：%+v", items)
	}
	value := items[0].MultiGeometry.Polygons[0]
	if value.OuterBoundaryIs == nil || len(value.InnerBoundaries) != 1 {
		t.Fatalf("外环/洞缺失：%+v", value)
	}
	outer := value.OuterBoundaryIs.Ring.Coordinates
	if !strings.HasPrefix(outer, strings.Split(outer, " ")[0]) {
		t.Fatalf("外环未闭合：%s", outer)
	}
	if !ringIsCounterClockwise(t, outer) {
		t.Fatalf("外环应为逆时针：%s", outer)
	}
	if ringIsCounterClockwise(t, value.InnerBoundaries[0].Ring.Coordinates) {
		t.Fatalf("洞应为顺时针：%s", value.InnerBoundaries[0].Ring.Coordinates)
	}
	if strings.Contains(outer, "185.5") || strings.Contains(outer, "-174.5") {
		// 经度回绕只对坐标做；185.5 只是无关属性，仍应出现在 ExtendedData 里。
		t.Fatalf("无关属性不应混进坐标：%s", outer)
	}
}

func ringIsCounterClockwise(t *testing.T, text string) bool {
	t.Helper()
	area := 0.0
	points := [][]float64{}
	for _, tuple := range strings.Fields(text) {
		parts := strings.Split(tuple, ",")
		if len(parts) != 2 {
			t.Fatalf("坐标元组 %q 非法", tuple)
		}
		lon, err := strconv.ParseFloat(parts[0], 64)
		if err != nil {
			t.Fatal(err)
		}
		lat, err := strconv.ParseFloat(parts[1], 64)
		if err != nil {
			t.Fatal(err)
		}
		points = append(points, []float64{lon, lat})
	}
	for index, point := range points {
		next := points[(index+1)%len(points)]
		area += point[0]*next[1] - next[0]*point[1]
	}
	return area > 0
}

// 契约：集合的时间窗口写成 Document/TimeSpan；NoTimes 去掉全部时间元素，得到不受客户端时间轴影响的静态叠加。
func TestDocumentTimeSpanAndNoTimes(t *testing.T) {
	sweep := feature("solar-eclipse", "visible-footprint-sweep",
		`{"type":"MultiLineString","coordinates":[[[100,20],[101,20]],[[102,21],[103,21]]]}`,
		`"times":[["2024-04-08T18:00:00Z","2024-04-08T18:05:00Z"],["2024-04-08T18:10:00Z","2024-04-08T18:15:00Z"]]`)
	marker := feature("solar-eclipse", "time-marker",
		`{"type":"Point","coordinates":[121.5,31.2]}`, `"time":"2024-04-08T18:17:20Z","label":"02:17"`)
	input := collection(sweep, marker)

	root := convert(t, input, Options{})
	if root.Document.TimeSpan == nil {
		t.Fatal("缺少 Document/TimeSpan")
	}
	if root.Document.TimeSpan.Begin != "2024-04-08T18:00:00Z" || root.Document.TimeSpan.End != "2024-04-08T18:17:20Z" {
		t.Fatalf("TimeSpan = %+v", root.Document.TimeSpan)
	}
	if len(placemarksOfRole(root, "visible-footprint-sweep")) != 2 {
		t.Fatal("带时间时应逐段拆 Placemark")
	}

	staticOut, err := FromGeoJSON([]byte(input), Options{NoTimes: true})
	if err != nil {
		t.Fatalf("FromGeoJSON: %v", err)
	}
	if text := string(staticOut); strings.Contains(text, "<when>") || strings.Contains(text, "<TimeStamp>") || strings.Contains(text, "<TimeSpan>") {
		t.Fatalf("NoTimes 仍写出时间元素：%s", text)
	}
	var static kmlRoot
	if err := xml.Unmarshal(staticOut, &static); err != nil {
		t.Fatalf("解析输出的 KML 失败：%v", err)
	}
	if static.Document.TimeSpan != nil {
		t.Fatalf("NoTimes 不该有 TimeSpan：%+v", static.Document.TimeSpan)
	}
	items := placemarksOfRole(static, "visible-footprint-sweep")
	if len(items) != 2 {
		t.Fatalf("NoTimes 仍应保留几何：%d", len(items))
	}
	if items[0].Name != "" {
		t.Fatalf("NoTimes 下没有 label 的段不该再拿时刻当名字：%q", items[0].Name)
	}
	// 集合里没有时间时不写 TimeSpan。
	plain := convert(t, collection(feature("solar-eclipse", "center-line", lineGeometry, "")), Options{})
	if plain.Document.TimeSpan != nil {
		t.Fatalf("无时间集合不该有 TimeSpan：%+v", plain.Document.TimeSpan)
	}
}

func TestUT1LabelsAreConvertedToUTC(t *testing.T) {
	label := time.Date(2024, 4, 8, 18, 17, 20, 0, time.UTC)
	// 2024 年的 DUT1 只有十几毫秒：秒以下精度必须保留，否则这次折算在输出里完全看不见。
	want := astro.UTCFromUT1(label).Format(time.RFC3339Nano)
	if !strings.Contains(want, ".") {
		t.Fatalf("样例应带小数秒以覆盖精度保留：%s", want)
	}
	input := `{"type":"FeatureCollection","time_scale":"UT1","features":[` +
		feature("solar-eclipse", "time-marker", `{"type":"Point","coordinates":[121.5,31.2]}`,
			`"time":"`+label.Format(time.RFC3339)+`"`) + `]}`
	root := convert(t, input, Options{})
	items := placemarksOfRole(root, "time-marker")
	if len(items) != 1 || items[0].TimeStamp == nil || items[0].TimeStamp.When != want {
		t.Fatalf("UT1 折回 UTC 后 = %+v, want %s", items, want)
	}
	if !strings.Contains(root.Document.Description, "UT1") {
		t.Fatalf("说明里应记录原口径：%q", root.Document.Description)
	}
	found := false
	for _, entry := range root.Document.ExtendedData.Data {
		if entry.Name == "time_scale" && entry.Value == "UT1" {
			found = true
		}
	}
	if !found {
		t.Fatal("ExtendedData 缺少 time_scale")
	}
}

// 契约：中性面图层默认只出轮廓，FillContext 才填充，NoFill 压过两者。
func TestFillPolicy(t *testing.T) {
	band := feature("solar-eclipse", "partial-band", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, "")
	input := collection(band, feature("solar-eclipse", "central-band", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""))

	plain := convert(t, input, Options{})
	if got := styleByID(t, plain, "style-solar-eclipse-partial-band").PolyStyle; got == nil || got.Fill != 0 {
		t.Fatalf("中性面默认必须显式 fill=0：%+v", got)
	}
	if got := styleByID(t, plain, "style-solar-eclipse-central-band").PolyStyle; got == nil || got.Color != redFill {
		t.Fatalf("中心带应有红色填充：%+v", got)
	}

	filled := convert(t, input, Options{FillContext: true})
	if got := styleByID(t, filled, "style-solar-eclipse-partial-band").PolyStyle; got == nil || got.Color != grayFill {
		t.Fatalf("FillContext 应给中性面灰色填充：%+v", got)
	}

	custom := convert(t, input, Options{
		FillContext: true,
		Styles: map[string]Style{
			"partial-band": {FillColor: "8000ff00"},
			"central-band": {NoFill: true},
		},
	})
	if got := styleByID(t, custom, "style-solar-eclipse-partial-band").PolyStyle; got == nil || got.Color != "8000ff00" {
		t.Fatalf("自定义填充未生效：%+v", got)
	}
	if got := styleByID(t, custom, "style-solar-eclipse-central-band").PolyStyle; got == nil || got.Fill != 0 {
		t.Fatalf("NoFill 应压成 fill=0：%+v", got)
	}
}

// 契约：SkipRoles 整层丢弃，图层、样式与 LookAt 都不再包含该 role。
func TestSkipRoles(t *testing.T) {
	input := collection(
		feature("solar-eclipse", "center-line", lineGeometry, ""),
		feature("solar-eclipse", "partial-footprint", `{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""),
	)
	root := convert(t, input, Options{SkipRoles: []string{"partial-footprint"}})
	for _, folder := range root.Document.Folders {
		if strings.Contains(folder.Name, "偏食足迹") {
			t.Fatalf("被跳过的 role 仍出图层：%q", folder.Name)
		}
	}
	for _, style := range root.Document.Styles {
		if strings.HasSuffix(style.ID, "partial-footprint") {
			t.Fatalf("被跳过的 role 仍出样式：%s", style.ID)
		}
	}
	if got := len(placemarksOfRole(root, "center-line")); got != 1 {
		t.Fatalf("保留图层被误删：%d", got)
	}
}

// 契约：存在中心线等路径图层时，LookAt 只按路径取景，不被跨半球的大区域拉成全球视角。
func TestLookAtPrefersPathRoles(t *testing.T) {
	globe := feature("solar-eclipse", "partial-band",
		`{"type":"Polygon","coordinates":[[[-170,-40],[170,-40],[170,40],[-170,40],[-170,-40]]]}`, "")
	path := feature("solar-eclipse", "center-line", `{"type":"LineString","coordinates":[[120,30],[140,40]]}`, "")
	root := convert(t, collection(globe, path), Options{})
	if root.Document.LookAt == nil {
		t.Fatal("缺少 LookAt")
	}
	if lat := root.Document.LookAt.Latitude; lat < 34 || lat > 36 {
		t.Fatalf("纬度 = %v，应按中心线取景", lat)
	}
	if lon := root.Document.LookAt.Longitude; lon < 129 || lon > 131 {
		t.Fatalf("经度 = %v，应按中心线取景", lon)
	}
	single := feature("solar-eclipse", "magnitude-line", `{"type":"LineString","coordinates":[[100,10],[140,20]]}`, "")
	only := convert(t, collection(single), Options{})
	if only.Document.LookAt == nil || math.Abs(only.Document.LookAt.Longitude-120) > 1 || math.Abs(only.Document.LookAt.Latitude-15) > 1 {
		t.Fatalf("无路径图层时应退回全部要素：%+v", only.Document.LookAt)
	}
}

func TestLookAtHandlesAntimeridian(t *testing.T) {
	input := collection(feature("lunar-occultation", "occultation-band",
		`{"type":"Polygon","coordinates":[[[179,10],[-179,10],[-179,12],[179,12],[179,10]]]}`, ""))
	root := convert(t, input, Options{})
	if root.Document.LookAt == nil {
		t.Fatal("缺少 LookAt")
	}
	if math.Abs(root.Document.LookAt.Longitude) < 179 || math.Abs(root.Document.LookAt.Longitude) > 180 {
		t.Fatalf("跨反经线的中心经度 = %v，应贴近 ±180", root.Document.LookAt.Longitude)
	}
	if root.Document.LookAt.Latitude < 10 || root.Document.LookAt.Latitude > 12 {
		t.Fatalf("中心纬度 = %v", root.Document.LookAt.Latitude)
	}
	plain := convert(t, input, Options{NoLookAt: true})
	if plain.Document.LookAt != nil {
		t.Fatal("NoLookAt 时不应输出 LookAt")
	}
}

func TestFromGeoJSONRejectsBadInput(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"非 JSON", `{`},
		{"非 FeatureCollection", `{"type":"Feature","geometry":null,"properties":{}}`},
		{"缺少几何", collection(`{"type":"Feature","properties":{"role":"center-line"}}`)},
		{"未知几何", collection(`{"type":"Feature","properties":{"role":"center-line"},"geometry":{"type":"CircularString","coordinates":[]}}`)},
		{"times 与段数不齐", collection(feature("solar-eclipse", "visible-footprint-sweep",
			`{"type":"MultiLineString","coordinates":[[[100,20],[101,20]],[[102,21],[103,21]]]}`,
			`"times":[["2024-04-08T18:00:00Z","2024-04-08T18:05:00Z"]]`))},
		{"纬度越界", collection(feature("solar-eclipse", "center-line", `{"type":"LineString","coordinates":[[100,95],[101,20]]}`, ""))},
		{"非 UTC 时间", collection(feature("solar-eclipse", "time-marker", `{"type":"Point","coordinates":[100,20]}`, `"time":"not-a-time"`))},
	}
	for _, tc := range cases {
		if _, err := FromGeoJSON([]byte(tc.input), Options{}); err == nil {
			t.Errorf("%s：应当报错", tc.name)
		}
	}
}

func TestCoordinateBufferPreservesVariableDimensions(test *testing.T) {
	coordinates := `[[1,2],[3,4,50],[5,6],[7,8],[9,10],[11,12],[13,14],[15,16],[17,18]]`
	input := collection(feature("custom", "trace", `{"type":"LineString","coordinates":`+coordinates+`}`, ""))
	for _, source := range []string{input, strings.ReplaceAll(input, "],[", "], [")} {
		items := placemarksOfRole(convert(test, source, Options{}), "trace")
		if len(items) != 1 || items[0].LineString == nil || items[0].LineString.Coordinates != "1,2 3,4 5,6 7,8 9,10 11,12 13,14 15,16 17,18" {
			test.Fatalf("unexpected line: %+v", items)
		}
	}
	for _, invalid := range []string{`[3]`, `[]`, `[3,"bad"]`, `[3,null]`, `[null,4]`} {
		if _, err := FromGeoJSON([]byte(strings.Replace(input, "[3,4,50]", invalid, 1)), Options{}); err == nil {
			test.Fatalf("accepted invalid position %s", invalid)
		}
	}
}

func TestGeometryCollectionBecomesMultiGeometry(t *testing.T) {
	input := collection(feature("lunar-occultation", "occultation-band",
		`{"type":"GeometryCollection","geometries":[`+
			`{"type":"MultiPolygon","coordinates":[[[[100,20],[101,20],[101,21],[100,20]]]]},`+
			`{"type":"MultiLineString","coordinates":[[[102,22],[103,22]]]}]}`, ""))
	root := convert(t, input, Options{})
	items := placemarksOfRole(root, "occultation-band")
	if len(items) != 1 || items[0].MultiGeometry == nil {
		t.Fatalf("GeometryCollection 应转成 MultiGeometry：%+v", items)
	}
	multi := items[0].MultiGeometry
	// 面自己另带一条描边折线（面只填充、不描边），加上集合里原有的线。
	if len(multi.Polygons) != 1 || len(multi.Lines) != 2 {
		t.Fatalf("MultiGeometry 内容 = %d 面 / %d 线", len(multi.Polygons), len(multi.Lines))
	}
}

// ringLongitudes 取某个 role 的所有外环经度序列。
func ringLongitudes(t *testing.T, root kmlRoot, role string) [][]float64 {
	t.Helper()
	rings := [][]float64{}
	for _, item := range placemarksOfRole(root, role) {
		polygons := []polygon{}
		if item.Polygon != nil {
			polygons = append(polygons, *item.Polygon)
		}
		if item.MultiGeometry != nil {
			polygons = append(polygons, item.MultiGeometry.Polygons...)
		}
		for _, shape := range polygons {
			if shape.OuterBoundaryIs == nil {
				continue
			}
			ring := []float64{}
			for _, token := range strings.Fields(shape.OuterBoundaryIs.Ring.Coordinates) {
				value, err := strconv.ParseFloat(strings.Split(token, ",")[0], 64)
				if err != nil {
					t.Fatalf("解析经度 %q：%v", token, err)
				}
				ring = append(ring, value)
			}
			rings = append(rings, ring)
		}
	}
	if len(rings) == 0 {
		t.Fatalf("%s 没有外环", role)
	}
	return rings
}

// 契约：本库 geojson 的输出已经按反经线拆好，转出的每条线与每个环都不得出现跨 180° 的经度边。
func TestLibraryOutputHasNoGlobeSpanningEdge(t *testing.T) {
	date := time.Date(2009, time.July, 22, 0, 0, 0, 0, time.UTC)
	partial, ok := eclipse.SolarEclipsePartialFootprints(date, eclipse.SolarEclipsePartialFootprintOptions{
		Step: 20 * time.Minute, BoundaryPoints: 24, GreatestTimeStep: time.Hour,
	})
	if !ok {
		t.Fatal("expected the 2009-07-22 partial phase")
	}
	data, err := geojson.MarshalSolarEclipse(partial, nil)
	if err != nil {
		t.Fatalf("MarshalSolarEclipse: %v", err)
	}
	out, err := FromGeoJSON(data, Options{})
	if err != nil {
		t.Fatalf("转换本库 GeoJSON 失败：%v", err)
	}
	var root kmlRoot
	if err := xml.Unmarshal(out, &root); err != nil {
		t.Fatalf("输出不是合法 KML：%v", err)
	}
	for _, folder := range root.Document.Folders {
		for _, item := range folder.Placemarks {
			for _, coordinates := range coordinatesOf(item.geometry) {
				previous := math.NaN()
				for _, token := range strings.Fields(coordinates) {
					longitude, parseErr := strconv.ParseFloat(strings.Split(token, ",")[0], 64)
					if parseErr != nil {
						t.Fatalf("解析经度 %q：%v", token, parseErr)
					}
					if !math.IsNaN(previous) && math.Abs(longitude-previous) > 180 {
						t.Fatalf("%s 出现跨度 %.1f° 的边（%v → %v）", folder.Name, math.Abs(longitude-previous), previous, longitude)
					}
					previous = longitude
				}
			}
		}
	}
}

func TestLibraryOutputKeepsPolarSolarEclipseIsochrone(t *testing.T) {
	date := time.Date(2029, time.June, 12, 0, 0, 0, 0, time.UTC)
	level := time.Date(2029, time.June, 12, 4, 0, 0, 0, time.UTC)
	partial, ok := eclipse.SolarEclipsePartialFootprintsNASABulletinSplitK(date, eclipse.SolarEclipsePartialFootprintOptions{
		Step: 20 * time.Minute, BoundaryPoints: 24, DisableRiseSet: true,
		GreatestTimeValues: []time.Time{level},
	})
	if !ok || len(partial.GreatestTimeContours) == 0 {
		t.Fatal("expected the 2029-06-12 greatest-time contour")
	}
	data, err := geojson.MarshalSolarEclipse(partial, nil)
	if err != nil {
		t.Fatalf("MarshalSolarEclipse: %v", err)
	}
	root := convert(t, string(data), Options{})
	lines := placemarksOfRole(root, "greatest-time-line")
	if len(lines) == 0 {
		t.Fatal("KML has no greatest-time lines")
	}
	maximumLatitude := 0.0
	for _, line := range lines {
		for _, coordinates := range lineCoordinatesOf(line.geometry) {
			for _, position := range splitPositions(coordinates) {
				maximumLatitude = math.Max(maximumLatitude, math.Abs(position[1]))
			}
		}
	}
	if maximumLatitude <= 88 {
		t.Fatalf("greatest-time lines reach only %.3f° latitude", maximumLatitude)
	}
}

func TestLibraryOutputKeepsPolarOccultationGreatestTimeIsochrone(t *testing.T) {
	start := time.Date(2029, time.April, 19, 0, 0, 0, 0, time.UTC)
	level := time.Date(2029, time.April, 19, 19, 5, 0, 0, time.UTC)
	star := moon.StarCoordinate{
		ID: "Eta Gem", RA: 95.7401, Dec: 22.5136,
		Epoch: time.Date(2000, time.January, 1, 12, 0, 0, 0, time.UTC),
		Frame: moon.CoordinateFrameJ2000,
	}
	paths, err := moon.FindStarOccultationPaths(start, start.Add(24*time.Hour), star, moon.OccultationPathOptions{
		Step: 2 * time.Minute, DisableFootprints: true, DisableRiseSet: true,
		GreatestTimeValues: []float64{basic.UTC2TT(basic.Date2JD(level))},
	})
	if err != nil || len(paths) != 1 {
		t.Fatalf("FindStarOccultationPaths() paths=%d err=%v", len(paths), err)
	}
	data, err := geojson.MarshalStarOccultation(paths[0])
	if err != nil {
		t.Fatalf("MarshalStarOccultation: %v", err)
	}
	root := convert(t, string(data), Options{})
	lines := placemarksOfRole(root, "greatest-time-line")
	if len(lines) == 0 {
		t.Fatal("KML has no occultation greatest-time isochrone")
	}
	maximumLatitude := 0.0
	for _, line := range lines {
		for _, coordinates := range lineCoordinatesOf(line.geometry) {
			for _, position := range splitPositions(coordinates) {
				maximumLatitude = math.Max(maximumLatitude, math.Abs(position[1]))
			}
		}
	}
	if maximumLatitude <= 88 {
		t.Fatalf("occultation greatest-time lines reach only %.3f° latitude", maximumLatitude)
	}
}

func TestPlanetOccultationKMLKeepsHighLatitudeGreatestTimeIsochrone(t *testing.T) {
	start := time.Date(2023, time.October, 15, 0, 0, 0, 0, time.UTC)
	paths, err := moon.FindPlanetOccultationPaths(start, start.Add(24*time.Hour), moon.OccultationMars,
		moon.OccultationPathOptions{
			Step: 2 * time.Minute, DisableFootprints: true, DisableRiseSet: true,
			GreatestTimeStep: 15 * time.Minute,
		})
	if err != nil || len(paths) != 1 {
		t.Fatalf("FindPlanetOccultationPaths() paths=%d err=%v", len(paths), err)
	}
	data, err := geojson.MarshalPlanetOccultation(paths[0])
	if err != nil {
		t.Fatalf("MarshalPlanetOccultation: %v", err)
	}
	root := convert(t, string(data), Options{})
	lines := placemarksOfRole(root, "greatest-time-line")
	if len(lines) == 0 {
		t.Fatal("KML has no planetary occultation greatest-time isochrone")
	}
	maximumLatitude := 0.0
	for _, line := range lines {
		for _, coordinates := range lineCoordinatesOf(line.geometry) {
			for _, position := range splitPositions(coordinates) {
				maximumLatitude = math.Max(maximumLatitude, math.Abs(position[1]))
			}
		}
	}
	if maximumLatitude <= 88 {
		t.Fatalf("planetary greatest-time lines reach only %.3f° latitude, want above 88°", maximumLatitude)
	}
}

func TestLibraryOutputKeepsDirectPoleCrossingIsochrones(t *testing.T) {
	t.Run("solar-2021-06-10", func(t *testing.T) {
		date := time.Date(2021, time.June, 10, 0, 0, 0, 0, time.UTC)
		level := time.Date(2021, time.June, 10, 11, 0, 50, 0, time.UTC)
		partial, ok := eclipse.SolarEclipsePartialFootprintsNASABulletinSplitK(date, eclipse.SolarEclipsePartialFootprintOptions{
			Step: 20 * time.Minute, BoundaryPoints: 24, DisableRiseSet: true,
			GreatestTimeValues: []time.Time{level},
		})
		if !ok || len(partial.GreatestTimeContours) != 1 || len(partial.GreatestTimeContours[0].Segments) != 1 {
			t.Fatalf("expected 1 polar contour branch, ok=%v contours=%d", ok, len(partial.GreatestTimeContours))
		}
		rawCount := len(partial.GreatestTimeContours[0].Segments[0])
		data, err := geojson.MarshalSolarEclipse(partial, nil)
		if err != nil {
			t.Fatalf("MarshalSolarEclipse: %v", err)
		}
		root := convert(t, string(data), Options{})
		lines := placemarksOfRole(root, "greatest-time-line")
		if len(lines) == 0 || len(lines) > 2 {
			t.Fatalf("got %d greatest-time-line placemarks, want 1 or 2 (antimeridian split)", len(lines))
		}
		totalPoints, maximumLatitude := 0, 0.0
		var pieces [][][2]float64
		for _, line := range lines {
			for _, coordinates := range lineCoordinatesOf(line.geometry) {
				positions := splitPositions(coordinates)
				pieces = append(pieces, positions)
				totalPoints += len(positions)
				for _, position := range positions {
					maximumLatitude = math.Max(maximumLatitude, math.Abs(position[1]))
				}
			}
		}
		if len(pieces) == 2 {
			seamA := pieces[0][len(pieces[0])-1]
			seamB := pieces[1][0]
			if math.Abs(math.Abs(seamA[0])-180) > 1e-6 || math.Abs(math.Abs(seamB[0])-180) > 1e-6 || math.Abs(seamA[1]-seamB[1]) > 1e-6 {
				t.Fatalf("two KML pieces do not meet at antimeridian seam: %v vs %v", seamA, seamB)
			}
		}
		if maximumLatitude <= 89.5 {
			t.Fatalf("polar solar isochrone reaches only %.3f°", maximumLatitude)
		}
		if totalPoints < rawCount {
			t.Fatalf("polar solar isochrone lost vertices: got %d points, raw %d", totalPoints, rawCount)
		}
	})

	t.Run("occultation-2029-04-19", func(t *testing.T) {
		start := time.Date(2029, time.April, 19, 0, 0, 0, 0, time.UTC)
		level := time.Date(2029, time.April, 19, 19, 3, 45, 0, time.UTC)
		star := moon.StarCoordinate{
			ID: "Eta Gem", RA: 95.7401, Dec: 22.5136,
			Epoch: time.Date(2000, time.January, 1, 12, 0, 0, 0, time.UTC),
			Frame: moon.CoordinateFrameJ2000,
		}
		paths, err := moon.FindStarOccultationPaths(start, start.Add(24*time.Hour), star, moon.OccultationPathOptions{
			Step: 2 * time.Minute, DisableFootprints: true, DisableRiseSet: true,
			GreatestTimeValues: []float64{basic.UTC2TT(basic.Date2JD(level))},
		})
		if err != nil || len(paths) != 1 || len(paths[0].GreatestTimeContours) != 1 || len(paths[0].GreatestTimeContours[0].Segments) != 1 {
			t.Fatalf("expected 1 polar occultation contour branch, err=%v paths=%d", err, len(paths))
		}
		rawCount := len(paths[0].GreatestTimeContours[0].Segments[0])
		data, err := geojson.MarshalStarOccultation(paths[0])
		if err != nil {
			t.Fatalf("MarshalStarOccultation: %v", err)
		}
		root := convert(t, string(data), Options{})
		lines := placemarksOfRole(root, "greatest-time-line")
		if len(lines) == 0 || len(lines) > 2 {
			t.Fatalf("got %d greatest-time-line placemarks, want 1 or 2 (antimeridian split)", len(lines))
		}
		totalPoints, maximumLatitude := 0, 0.0
		var pieces [][][2]float64
		for _, line := range lines {
			for _, coordinates := range lineCoordinatesOf(line.geometry) {
				positions := splitPositions(coordinates)
				pieces = append(pieces, positions)
				totalPoints += len(positions)
				for _, position := range positions {
					maximumLatitude = math.Max(maximumLatitude, math.Abs(position[1]))
				}
			}
		}
		if len(pieces) == 2 {
			seamA := pieces[0][len(pieces[0])-1]
			seamB := pieces[1][0]
			if math.Abs(math.Abs(seamA[0])-180) > 1e-6 || math.Abs(math.Abs(seamB[0])-180) > 1e-6 || math.Abs(seamA[1]-seamB[1]) > 1e-6 {
				t.Fatalf("two KML pieces do not meet at antimeridian seam: %v vs %v", seamA, seamB)
			}
		}
		if maximumLatitude <= 89.5 {
			t.Fatalf("polar occultation isochrone reaches only %.3f°", maximumLatitude)
		}
		if totalPoints < rawCount {
			t.Fatalf("polar occultation isochrone lost vertices: got %d points, raw %d", totalPoints, rawCount)
		}
	})
}

func TestMagnitudeAndGreatestTimeLinesStayVisibleAcrossTimeline(t *testing.T) {
	date := time.Date(2029, time.June, 12, 0, 0, 0, 0, time.UTC)
	partial, ok := eclipse.SolarEclipsePartialFootprintsNASABulletinSplitK(date, eclipse.SolarEclipsePartialFootprintOptions{
		Step: 20 * time.Minute, BoundaryPoints: 24,
		MagnitudeValues:  []float64{0.2},
		GreatestTimeStep: 30 * time.Minute,
	})
	if !ok {
		t.Fatal("expected the 2029-06-12 partial eclipse")
	}
	data, err := geojson.MarshalSolarEclipse(partial, nil)
	if err != nil {
		t.Fatalf("MarshalSolarEclipse: %v", err)
	}
	root := convert(t, string(data), Options{})
	if root.Document.TimeSpan == nil {
		t.Fatal("expected dynamic Document/TimeSpan")
	}
	for _, role := range []string{"magnitude-line", "greatest-time-line", "visibility-boundary"} {
		items := placemarksOfRole(root, role)
		if len(items) == 0 {
			t.Fatalf("expected placemarks for %s", role)
		}
		for index, item := range items {
			if item.TimeStamp != nil || item.TimeSpan != nil {
				t.Fatalf("%s[%d] should have no time primitive so it stays visible, got TimeStamp=%+v TimeSpan=%+v",
					role, index, item.TimeStamp, item.TimeSpan)
			}
		}
	}
	footprints := placemarksOfRole(root, "partial-footprint")
	if len(footprints) < 2 {
		t.Fatalf("expected multiple partial-footprint frames, got %d", len(footprints))
	}
	if footprints[0].TimeSpan == nil || footprints[0].TimeStamp != nil {
		t.Fatalf("expected partial-footprint frames to use chained TimeSpan, got TimeSpan=%+v TimeStamp=%+v",
			footprints[0].TimeSpan, footprints[0].TimeStamp)
	}
	if footprints[1].TimeSpan != nil && footprints[0].TimeSpan.End != footprints[1].TimeSpan.Begin {
		t.Fatalf("expected adjacent footprint frames to chain cleanly: %+v -> %+v",
			footprints[0].TimeSpan, footprints[1].TimeSpan)
	}
}

func TestOccultationDynamicKMLKeepsReferenceLinesAndChainsFootprints(t *testing.T) {
	start := time.Date(2029, time.April, 19, 0, 0, 0, 0, time.UTC)
	star := moon.StarCoordinate{
		ID: "Eta Gem", RA: 95.7401, Dec: 22.5136,
		Epoch: time.Date(2000, time.January, 1, 12, 0, 0, 0, time.UTC),
		Frame: moon.CoordinateFrameJ2000,
	}
	paths, err := moon.FindStarOccultationPaths(start, start.Add(24*time.Hour), star, moon.OccultationPathOptions{
		Step: 10 * time.Minute, GreatestTimeStep: 30 * time.Minute,
	})
	if err != nil || len(paths) != 1 {
		t.Fatalf("FindStarOccultationPaths() paths=%d err=%v", len(paths), err)
	}
	data, err := geojson.MarshalStarOccultation(paths[0])
	if err != nil {
		t.Fatalf("MarshalStarOccultation: %v", err)
	}
	root := convert(t, string(data), Options{})
	for _, role := range []string{"center-line", "north-limit", "south-limit", "visibility-boundary", "greatest-time-line"} {
		items := placemarksOfRole(root, role)
		if len(items) == 0 {
			t.Fatalf("expected placemarks for %s", role)
		}
		for index, item := range items {
			if item.TimeStamp != nil || item.TimeSpan != nil {
				t.Fatalf("%s[%d] should stay visible across timeline, got TimeStamp=%+v TimeSpan=%+v",
					role, index, item.TimeStamp, item.TimeSpan)
			}
		}
	}
	footprints := placemarksOfRole(root, "occultation-footprint")
	if len(footprints) < 2 {
		t.Fatalf("expected multiple occultation-footprint frames, got %d", len(footprints))
	}
	if footprints[0].TimeSpan == nil || footprints[0].TimeStamp != nil {
		t.Fatalf("expected occultation-footprint to use chained TimeSpan, got TimeSpan=%+v TimeStamp=%+v",
			footprints[0].TimeSpan, footprints[0].TimeStamp)
	}
}

func TestSolarEclipseCenterLineStaysVisibleAndSubphaseFootprintDoesNotStretch(t *testing.T) {
	input := collection(
		feature("solar-eclipse", "center-line",
			`{"type":"MultiLineString","coordinates":[[[10,20],[11,21]]]}`,
			`"times":[["2026-08-12T17:00:00Z","2026-08-12T18:30:00Z"]]`),
		feature("solar-eclipse", "central-shadow-footprint",
			`{"type":"LineString","coordinates":[[10,20],[10.1,20],[10.1,20.1],[10,20]]}`,
			`"time":"2026-08-12T17:00:00Z"`),
		feature("solar-eclipse", "central-shadow-footprint",
			`{"type":"LineString","coordinates":[[11,21],[11.1,21],[11.1,21.1],[11,21]]}`,
			`"time":"2026-08-12T17:10:00Z"`),
		feature("solar-eclipse", "partial-footprint",
			`{"type":"LineString","coordinates":[[0,10],[1,10],[1,11],[0,10]]}`,
			`"time":"2026-08-12T15:30:00Z"`),
		feature("solar-eclipse", "partial-footprint",
			`{"type":"LineString","coordinates":[[20,30],[21,30],[21,31],[20,30]]}`,
			`"time":"2026-08-12T19:50:00Z"`),
	)
	root := convert(t, input, Options{})
	for _, item := range placemarksOfRole(root, "center-line") {
		if item.TimeStamp != nil || item.TimeSpan != nil {
			t.Fatalf("solar-eclipse center-line should stay visible, got TimeStamp=%+v TimeSpan=%+v",
				item.TimeStamp, item.TimeSpan)
		}
	}
	central := placemarksOfRole(root, "central-shadow-footprint")
	if len(central) != 2 {
		t.Fatalf("got %d central-shadow-footprint placemarks, want 2", len(central))
	}
	if central[0].TimeSpan == nil || central[0].TimeSpan.End != "2026-08-12T17:10:00Z" {
		t.Fatalf("central[0] TimeSpan=%+v, want end at 17:10", central[0].TimeSpan)
	}
	if central[1].TimeSpan != nil || central[1].TimeStamp == nil {
		t.Fatalf("central[1] should not stretch to document latest 19:50, got TimeSpan=%+v TimeStamp=%+v",
			central[1].TimeSpan, central[1].TimeStamp)
	}
}

func TestMergedSingleFrameFootprintsDoNotChainAcrossEvents(t *testing.T) {
	input := collection(
		feature("solar-eclipse", "partial-footprint",
			`{"type":"LineString","coordinates":[[0,10],[1,10],[1,11],[0,10]]}`,
			`"time":"2026-08-12T17:00:00Z"`),
		feature("solar-eclipse", "partial-footprint",
			`{"type":"LineString","coordinates":[[20,30],[21,30],[21,31],[20,30]]}`,
			`"time":"2027-08-02T10:00:00Z"`),
	)
	root := convert(t, input, Options{})
	footprints := placemarksOfRole(root, "partial-footprint")
	if len(footprints) != 2 {
		t.Fatalf("got %d partial-footprint placemarks, want 2", len(footprints))
	}
	for index, item := range footprints {
		if item.TimeSpan != nil || item.TimeStamp == nil {
			t.Fatalf("footprint[%d] should not chain across multi-day event gap: TimeSpan=%+v TimeStamp=%+v",
				index, item.TimeSpan, item.TimeStamp)
		}
	}
}

func TestMergedOccultationFootprintsWithinSixHoursDoNotChainAcrossTargets(t *testing.T) {
	input := collection(
		feature("lunar-occultation", "occultation-footprint",
			`{"type":"LineString","coordinates":[[0,10],[1,10],[1,11],[0,10]]}`,
			`"target_type":"star","target_id":"HIP 1","time":"2029-04-19T15:00:00Z"`),
		feature("lunar-occultation", "occultation-footprint",
			`{"type":"LineString","coordinates":[[20,30],[21,30],[21,31],[20,30]]}`,
			`"target_type":"star","target_id":"HIP 2","time":"2029-04-19T18:22:00Z"`),
	)
	root := convert(t, input, Options{})
	footprints := placemarksOfRole(root, "occultation-footprint")
	if len(footprints) != 2 {
		t.Fatalf("got %d occultation-footprint placemarks, want 2", len(footprints))
	}
	for index, item := range footprints {
		if item.TimeSpan != nil || item.TimeStamp == nil {
			t.Fatalf("footprint[%d] should not chain across distinct targets: TimeSpan=%+v TimeStamp=%+v",
				index, item.TimeSpan, item.TimeStamp)
		}
	}
}

func TestOccultationFootprintsWithoutTargetIDKeepTimestamps(test *testing.T) {
	for _, sample := range []struct {
		name  string
		props string
	}{
		{"empty", `"target_type":"star","target_id":"",`},
		{"blank", `"target_type":"star","target_id":" \t",`},
		{"missing", `"target_type":"star",`},
		{"non-string", `"target_type":"star","target_id":1,`},
		{"no target metadata", ""},
	} {
		test.Run(sample.name, func(subtest *testing.T) {
			times := []string{"2029-04-19T20:31:00Z", "2029-04-20T00:14:00Z"}
			input := collection(
				feature("lunar-occultation", "occultation-footprint", lineGeometry, sample.props+`"time":"`+times[0]+`"`),
				feature("lunar-occultation", "occultation-footprint", lineGeometry, sample.props+`"time":"`+times[1]+`"`),
			)
			items := placemarksOfRole(convert(subtest, input, Options{}), "occultation-footprint")
			if len(items) != len(times) {
				subtest.Fatalf("got %d footprints, want %d", len(items), len(times))
			}
			for index, item := range items {
				if item.TimeSpan != nil || item.TimeStamp == nil || item.TimeStamp.When != times[index] {
					subtest.Fatalf("footprint[%d] TimeSpan=%+v TimeStamp=%+v, want only %s", index, item.TimeSpan, item.TimeStamp, times[index])
				}
			}
		})
	}
}

func TestAnonymousFootprintDoesNotExtendNamedTargetTail(test *testing.T) {
	input := collection(
		feature("lunar-occultation", "occultation-footprint", lineGeometry, `"target_type":"star","target_id":"A","time":"2029-04-19T20:30:00Z"`),
		feature("lunar-occultation", "occultation-footprint", lineGeometry, `"target_type":"star","target_id":"A","time":"2029-04-19T20:31:00Z"`),
		feature("lunar-occultation", "occultation-footprint", lineGeometry, `"target_type":"star","target_id":"","time":"2029-04-19T20:31:30Z"`),
	)
	items := placemarksOfRole(convert(test, input, Options{}), "occultation-footprint")
	if len(items) != 3 {
		test.Fatalf("got %d footprints, want 3", len(items))
	}
	if span := items[0].TimeSpan; span == nil || span.Begin != "2029-04-19T20:30:00Z" || span.End != "2029-04-19T20:31:00Z" {
		test.Fatalf("first named footprint should span one minute, got %+v", span)
	}
	if items[1].TimeSpan != nil || items[1].TimeStamp == nil || items[1].TimeStamp.When != "2029-04-19T20:31:00Z" {
		test.Fatalf("named tail should stop at 20:31, got TimeSpan=%+v TimeStamp=%+v", items[1].TimeSpan, items[1].TimeStamp)
	}
}

func TestPlanetOccultationTotalFootprintEndsAtTotalEnd(t *testing.T) {
	start := time.Date(2025, time.February, 1, 0, 0, 0, 0, time.UTC)
	for _, step := range []time.Duration{2 * time.Minute, 5 * time.Minute} {
		t.Run(step.String(), func(t *testing.T) {
			paths, err := moon.FindPlanetOccultationPaths(start, start.Add(24*time.Hour), moon.OccultationSaturn,
				moon.OccultationPathOptions{
					DisableFootprints:        true,
					IncludeFootprintTimeline: true,
					FootprintTimelineStep:    step,
					DisableRiseSet:           true,
				})
			if err != nil || len(paths) != 1 {
				t.Fatalf("FindPlanetOccultationPaths() paths=%d err=%v", len(paths), err)
			}
			data, err := geojson.MarshalPlanetOccultation(paths[0])
			if err != nil {
				t.Fatalf("MarshalPlanetOccultation: %v", err)
			}
			wantEnd := paths[0].TotalEnd.Time.UTC().Format(time.RFC3339Nano)
			for _, tc := range []struct {
				name      string
				skipRoles []string
			}{
				{name: "full"},
				{
					name: "total-footprint-only",
					skipRoles: []string{
						"start", "greatest", "end", "total-start", "total-end",
						"center-line", "north-limit", "south-limit", "north-total-limit", "south-total-limit",
						"partial-band", "total-band", "partial-footprint", "visibility-boundary", "horizon-connector",
					},
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					root := convert(t, string(data), Options{SkipRoles: tc.skipRoles})
					totals := placemarksOfRole(root, "total-footprint")
					if len(totals) < 2 {
						t.Fatalf("got %d total-footprint placemarks, want at least 2", len(totals))
					}
					last := totals[len(totals)-1]
					if last.TimeSpan == nil || last.TimeSpan.End != wantEnd {
						t.Fatalf("total-footprint last TimeSpan=%+v TimeStamp=%+v, want continuous TimeSpan ending at %q (partial end=%q)",
							last.TimeSpan, last.TimeStamp, wantEnd, paths[0].End.Time.UTC().Format(time.RFC3339Nano))
					}
					if root.Document.TimeSpan == nil {
						t.Fatal("expected Document/TimeSpan")
					}
					docEnd, err := time.Parse(time.RFC3339Nano, root.Document.TimeSpan.End)
					if err != nil {
						t.Fatalf("parse Document/TimeSpan/end %q: %v", root.Document.TimeSpan.End, err)
					}
					if docEnd.Before(paths[0].TotalEnd.Time.UTC()) {
						t.Fatalf("Document/TimeSpan/end=%q precedes total-footprint end %q",
							root.Document.TimeSpan.End, wantEnd)
					}
				})
			}
		})
	}
}

func TestSameTargetFootprintsDoNotCrossDeclaredPhaseEnd(t *testing.T) {
	input := collection(
		feature("lunar-occultation", "total-footprint", lineGeometry, `"target_type":"planet","target_id":"Saturn","time":"2025-02-01T05:00:00Z"`),
		feature("lunar-occultation", "total-end", `{"type":"Point","coordinates":[10,20]}`, `"target_type":"planet","target_id":"Saturn","time":"2025-02-01T05:05:00Z"`),
		feature("lunar-occultation", "total-footprint", lineGeometry, `"target_type":"planet","target_id":"Saturn","time":"2025-02-01T05:30:00Z"`),
		feature("lunar-occultation", "total-end", `{"type":"Point","coordinates":[11,21]}`, `"target_type":"planet","target_id":"Saturn","time":"2025-02-01T05:35:00Z"`),
	)
	totals := placemarksOfRole(convert(t, input, Options{}), "total-footprint")
	if len(totals) != 2 {
		t.Fatalf("got %d total-footprint placemarks, want 2", len(totals))
	}
	if totals[0].TimeSpan == nil || totals[0].TimeSpan.End != "2025-02-01T05:05:00Z" {
		t.Fatalf("first total-footprint crossed phase end: TimeSpan=%+v TimeStamp=%+v", totals[0].TimeSpan, totals[0].TimeStamp)
	}
	if totals[1].TimeSpan == nil || totals[1].TimeSpan.End != "2025-02-01T05:35:00Z" {
		t.Fatalf("second total-footprint TimeSpan=%+v TimeStamp=%+v, want end at 05:35", totals[1].TimeSpan, totals[1].TimeStamp)
	}
}

func TestSampleAtExactPhaseEndKeepsTimestampWithoutBridgingNextEvent(t *testing.T) {
	input := collection(
		feature("lunar-occultation", "total-footprint", lineGeometry, `"target_type":"planet","target_id":"Saturn","time":"2025-02-01T05:00:00Z"`),
		feature("lunar-occultation", "total-footprint", lineGeometry, `"target_type":"planet","target_id":"Saturn","time":"2025-02-01T05:05:00Z"`),
		feature("lunar-occultation", "total-end", `{"type":"Point","coordinates":[10,20]}`, `"target_type":"planet","target_id":"Saturn","time":"2025-02-01T05:05:00Z"`),
		feature("lunar-occultation", "total-footprint", lineGeometry, `"target_type":"planet","target_id":"Saturn","time":"2025-02-01T05:30:00Z"`),
		feature("lunar-occultation", "total-end", `{"type":"Point","coordinates":[11,21]}`, `"target_type":"planet","target_id":"Saturn","time":"2025-02-01T05:35:00Z"`),
	)
	totals := placemarksOfRole(convert(t, input, Options{}), "total-footprint")
	if len(totals) != 3 {
		t.Fatalf("got %d total-footprint placemarks, want 3", len(totals))
	}
	if totals[0].TimeSpan == nil || totals[0].TimeSpan.End != "2025-02-01T05:05:00Z" {
		t.Fatalf("totals[0] TimeSpan=%+v, want end at 05:05", totals[0].TimeSpan)
	}
	if totals[1].TimeSpan != nil || totals[1].TimeStamp == nil || totals[1].TimeStamp.When != "2025-02-01T05:05:00Z" {
		t.Fatalf("exact phase-end frame should keep TimeStamp at 05:05, got TimeSpan=%+v TimeStamp=%+v",
			totals[1].TimeSpan, totals[1].TimeStamp)
	}
}

func TestSolarEclipseCentralShadowFootprintEndsAtU4WithoutGap(t *testing.T) {
	date := time.Date(2009, time.July, 22, 0, 0, 0, 0, time.UTC)
	for _, step := range []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute} {
		t.Run(step.String(), func(t *testing.T) {
			partial, ok := eclipse.SolarEclipsePartialFootprints(date, eclipse.SolarEclipsePartialFootprintOptions{
				Step: 20 * time.Minute, CentralShadowStep: step, BoundaryPoints: 24, DisableRiseSet: true,
			})
			if !ok || len(partial.CentralShadowFootprints) < 2 {
				t.Fatalf("expected central-shadow footprints for 2009-07-22")
			}
			data, err := geojson.MarshalSolarEclipse(partial, nil)
			if err != nil {
				t.Fatalf("MarshalSolarEclipse: %v", err)
			}
			root := convert(t, string(data), Options{})
			shadows := placemarksOfRole(root, "central-shadow-footprint")
			if len(shadows) < 2 {
				t.Fatalf("got %d central-shadow-footprint placemarks, want at least 2", len(shadows))
			}
			for index := 0; index < len(shadows)-1; index++ {
				if shadows[index].TimeSpan == nil {
					t.Fatalf("shadow[%d] missing TimeSpan", index)
				}
				nextBegin := ""
				if shadows[index+1].TimeSpan != nil {
					nextBegin = shadows[index+1].TimeSpan.Begin
				} else if shadows[index+1].TimeStamp != nil {
					nextBegin = shadows[index+1].TimeStamp.When
				}
				if shadows[index].TimeSpan.End != nextBegin {
					t.Fatalf("gap between shadow[%d] (%+v) and shadow[%d] (%q)",
						index, shadows[index].TimeSpan, index+1, nextBegin)
				}
			}
			wantEnd := partial.U4.Time.UTC().Format(time.RFC3339Nano)
			last := shadows[len(shadows)-1]
			var gotEnd string
			if last.TimeSpan != nil {
				gotEnd = last.TimeSpan.End
			} else if last.TimeStamp != nil {
				gotEnd = last.TimeStamp.When
			}
			if gotEnd != wantEnd {
				t.Fatalf("last central-shadow-footprint TimeSpan=%+v TimeStamp=%+v, want end at U4 %q",
					last.TimeSpan, last.TimeStamp, wantEnd)
			}
		})
	}
}

func TestSolarEclipseFootprintsKeepPhaseEndsWhenGeoJSONSkipsGreatest(t *testing.T) {
	for _, sample := range []struct {
		name            string
		date            time.Time
		requireSpanTail bool
	}{
		{"2009-07-22", time.Date(2009, time.July, 22, 0, 0, 0, 0, time.UTC), false},
		{"2014-04-29", time.Date(2014, time.April, 29, 0, 0, 0, 0, time.UTC), true},
	} {
		t.Run(sample.name, func(t *testing.T) {
			partial, ok := eclipse.SolarEclipsePartialFootprints(sample.date, eclipse.SolarEclipsePartialFootprintOptions{
				Step: 20 * time.Minute, CentralShadowStep: 2 * time.Minute, BoundaryPoints: 24, DisableRiseSet: true,
			})
			if !ok || len(partial.Footprints) < 2 || len(partial.CentralShadowFootprints) < 2 {
				t.Fatalf("expected partial and central-shadow footprints for %s", sample.name)
			}
			data, err := geojson.MarshalSolarEclipseWithOptions(partial, nil, geojson.SolarEclipseOptions{
				SkipRoles: []string{"greatest"},
			})
			if err != nil {
				t.Fatalf("MarshalSolarEclipseWithOptions: %v", err)
			}
			root := convert(t, string(data), Options{})
			for _, tc := range []struct {
				role    string
				wantEnd string
			}{
				{"partial-footprint", partial.Eclipse.PartialEndOnEarth.UTC().Format(time.RFC3339Nano)},
				{"central-shadow-footprint", partial.U4.Time.UTC().Format(time.RFC3339Nano)},
			} {
				items := placemarksOfRole(root, tc.role)
				if len(items) < 2 {
					t.Fatalf("%s: got %d placemarks, want at least 2", tc.role, len(items))
				}
				last := items[len(items)-1]
				if sample.requireSpanTail && last.TimeSpan == nil {
					t.Fatalf("%s: expected continuous tail TimeSpan ending at %q, got TimeStamp=%+v",
						tc.role, tc.wantEnd, last.TimeStamp)
				}
				var gotEnd string
				if last.TimeSpan != nil {
					gotEnd = last.TimeSpan.End
				} else if last.TimeStamp != nil {
					gotEnd = last.TimeStamp.When
				}
				if gotEnd != tc.wantEnd {
					t.Fatalf("%s: last end=%q (TimeSpan=%+v TimeStamp=%+v), want %q",
						tc.role, gotEnd, last.TimeSpan, last.TimeStamp, tc.wantEnd)
				}
			}
		})
	}
}

func TestMergedMixedStepAndSparseSolarFootprintsStayContinuous(t *testing.T) {
	p2009, ok := eclipse.SolarEclipsePartialFootprints(time.Date(2009, time.July, 22, 0, 0, 0, 0, time.UTC),
		eclipse.SolarEclipsePartialFootprintOptions{Step: 20 * time.Minute, CentralShadowStep: time.Minute, BoundaryPoints: 24, DisableRiseSet: true})
	if !ok {
		t.Fatal("expected 2009-07-22 eclipse")
	}
	p2024, ok := eclipse.SolarEclipsePartialFootprints(time.Date(2024, time.April, 8, 0, 0, 0, 0, time.UTC),
		eclipse.SolarEclipsePartialFootprintOptions{Step: 20 * time.Minute, CentralShadowStep: 5 * time.Minute, BoundaryPoints: 24, DisableRiseSet: true})
	if !ok {
		t.Fatal("expected 2024-04-08 eclipse")
	}
	d1, err := geojson.MarshalSolarEclipse(p2009, nil)
	if err != nil {
		t.Fatalf("MarshalSolarEclipse 2009: %v", err)
	}
	d2, err := geojson.MarshalSolarEclipse(p2024, nil)
	if err != nil {
		t.Fatalf("MarshalSolarEclipse 2024: %v", err)
	}
	var c1, c2 struct {
		Features []json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(d1, &c1); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(d2, &c2); err != nil {
		t.Fatal(err)
	}
	merged, err := json.Marshal(map[string]interface{}{
		"type":     "FeatureCollection",
		"features": append(c1.Features, c2.Features...),
	})
	if err != nil {
		t.Fatal(err)
	}
	root := convert(t, string(merged), Options{})
	var spans2024, stamps2024 int
	for _, item := range placemarksOfRole(root, "central-shadow-footprint") {
		if item.TimeSpan != nil && strings.HasPrefix(item.TimeSpan.Begin, "2024-") {
			spans2024++
		} else if item.TimeStamp != nil && strings.HasPrefix(item.TimeStamp.When, "2024-") {
			stamps2024++
		}
	}
	if spans2024 < 30 || stamps2024 > 1 {
		t.Fatalf("merged 2024 central-shadow-footprint broke into stamps: spans=%d stamps=%d", spans2024, stamps2024)
	}

	sparse, ok := eclipse.SolarEclipsePartialFootprints(time.Date(2024, time.April, 8, 0, 0, 0, 0, time.UTC),
		eclipse.SolarEclipsePartialFootprintOptions{Step: 90 * time.Minute, CentralShadowStep: 90 * time.Minute, BoundaryPoints: 24, DisableRiseSet: true})
	if !ok {
		t.Fatal("expected sparse 2024-04-08 eclipse")
	}
	ds, err := geojson.MarshalSolarEclipse(sparse, nil)
	if err != nil {
		t.Fatalf("MarshalSolarEclipse sparse: %v", err)
	}
	shadows := placemarksOfRole(convert(t, string(ds), Options{}), "central-shadow-footprint")
	if len(shadows) < 2 {
		t.Fatalf("got %d sparse central-shadow-footprint placemarks, want >= 2", len(shadows))
	}
	for index := 0; index < len(shadows)-1; index++ {
		if shadows[index].TimeSpan == nil {
			t.Fatalf("sparse shadow[%d] missing TimeSpan", index)
		}
		nextBegin := ""
		if shadows[index+1].TimeSpan != nil {
			nextBegin = shadows[index+1].TimeSpan.Begin
		} else if shadows[index+1].TimeStamp != nil {
			nextBegin = shadows[index+1].TimeStamp.When
		}
		if shadows[index].TimeSpan.End != nextBegin {
			t.Fatalf("gap between sparse shadow[%d] (%+v) and shadow[%d] (%q)",
				index, shadows[index].TimeSpan, index+1, nextBegin)
		}
	}
}

func TestNegativeYearSolarEclipseKML(t *testing.T) {
	date := time.Date(-1999, time.June, 11, 0, 0, 0, 0, time.UTC)
	partial, ok := eclipse.SolarEclipsePartialFootprints(date, eclipse.SolarEclipsePartialFootprintOptions{
		Step: 30 * time.Minute, BoundaryPoints: 24, DisableRiseSet: true,
	})
	if !ok || len(partial.Footprints) < 2 {
		t.Fatal("expected -1999-06-11 solar eclipse footprints")
	}
	data, err := geojson.MarshalSolarEclipse(partial, nil)
	if err != nil {
		t.Fatalf("MarshalSolarEclipse: %v", err)
	}
	root := convert(t, string(data), Options{})
	if root.Document.TimeSpan == nil || !strings.HasPrefix(root.Document.TimeSpan.Begin, "-1999-06-11T") {
		t.Fatalf("Document/TimeSpan=%+v, want -1999-06-11", root.Document.TimeSpan)
	}
	footprints := placemarksOfRole(root, "partial-footprint")
	if len(footprints) < 2 || footprints[0].TimeSpan == nil {
		t.Fatalf("expected chained BCE partial-footprint TimeSpan, got %d items", len(footprints))
	}
	staticRoot := convert(t, string(data), Options{NoTimes: true})
	if staticRoot.Document.TimeSpan != nil {
		t.Fatalf("NoTimes BCE KML should omit Document/TimeSpan: %+v", staticRoot.Document.TimeSpan)
	}
	bad := collection(feature("solar-eclipse", "greatest", `{"type":"Point","coordinates":[0,0]}`, `"time":"-0100-02-29T00:00:00Z"`))
	if _, err := FromGeoJSON([]byte(bad), Options{}); err == nil {
		t.Fatal("expected invalid BCE leap day -0100-02-29 to fail")
	}
}

func TestExtendedYearExplicitOffsetIgnoresLocalZone(test *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		test.Skip(err)
	}
	previous := time.Local
	time.Local = berlin
	defer func() { time.Local = previous }()
	for _, sample := range []struct{ input, want string }{
		{"-0400-02-29T00:15:00.123456789+01:00", "-0400-02-28T23:15:00.123456789Z"},
		{"-0001-12-31T23:45:00-01:00", "0000-01-01T00:45:00Z"},
		{"+10000-01-01T00:15:00+01:00", "9999-12-31T23:15:00Z"},
	} {
		input := collection(feature("custom", "marker", lineGeometry, `"time":"`+sample.input+`"`))
		root := convert(test, input, Options{})
		items := placemarksOfRole(root, "marker")
		if len(items) != 1 || items[0].TimeStamp == nil || items[0].TimeStamp.When != sample.want {
			test.Errorf("%s: got %+v, want %s", sample.input, items, sample.want)
		}
	}
}

func TestTimeWindowYearBoundaries(test *testing.T) {
	for _, sample := range []struct{ event, role, begin, end string }{
		{"custom", "path", "9999-12-31T23:59:59Z", "10000-01-01T00:00:00Z"},
		{"satellite-coverage", "ground-track", "0001-01-01T00:00:00Z", "0001-01-01T00:00:01Z"},
	} {
		input := collection(feature(sample.event, sample.role, lineGeometry, `"times":[["`+sample.begin+`","`+sample.end+`"]]`))
		root := convert(test, input, Options{})
		want := timeSpan{Begin: sample.begin, End: sample.end}
		if span := root.Document.TimeSpan; span == nil || *span != want {
			test.Fatalf("%s: document span %v, want %v", sample.role, span, want)
		}
		items := placemarksOfRole(root, sample.role)
		if len(items) != 1 {
			test.Fatalf("%s: got %d placemarks", sample.role, len(items))
		}
		if sample.role == "ground-track" {
			if items[0].TimeSpan == nil || *items[0].TimeSpan != want || !strings.Contains(root.Document.Name, "0001-01-01") {
				test.Errorf("ground track span %v, title %q", items[0].TimeSpan, root.Document.Name)
			}
		} else if items[0].TimeStamp == nil || items[0].TimeStamp.When != sample.begin {
			test.Errorf("segment timestamp %v, want %s", items[0].TimeStamp, sample.begin)
		}
	}
}

func TestUT1FootprintEndsAtGoZeroInstant(test *testing.T) {
	const first = "0000-12-31T23:59:59.999999998Z"
	const last = "0000-12-31T23:59:59.999999999Z"
	const end = "0001-01-01T00:00:00Z"
	input := `{"type":"FeatureCollection","time_scale":"UT1","features":[` +
		feature("solar-eclipse", "partial-footprint", lineGeometry, `"time":"`+first+`"`) + `,` +
		feature("solar-eclipse", "partial-footprint", lineGeometry, `"time":"`+last+`","partial_end_on_earth":"`+end+`"`) + `]}`
	root := convert(test, input, Options{})
	if span := root.Document.TimeSpan; span == nil || span.Begin != first || span.End != end {
		test.Fatalf("document span %v, want %s to %s", span, first, end)
	}
	items := placemarksOfRole(root, "partial-footprint")
	if len(items) != 2 || items[0].TimeSpan == nil || items[0].TimeSpan.End != last ||
		items[1].TimeSpan == nil || items[1].TimeSpan.Begin != last || items[1].TimeSpan.End != end {
		test.Fatalf("unexpected footprint timeline: %+v", items)
	}
}

func TestInvalidExtendedTimesDoNotSilentlyChangeTimeline(test *testing.T) {
	for _, input := range []string{
		collection(feature("custom", "marker", lineGeometry, `"time":"999999999999999-01-01T00:00:00Z"`)),
		collection(feature("custom", "marker", lineGeometry, `"time":"-0001-01-01T00:00:00+24:00"`)),
		collection(feature("custom", "marker", lineGeometry, `"time":"2026-01-01T00:00:00-00:60"`)),
		collection(feature("custom", "path", lineGeometry, `"times":[["-0100-02-28T00:00:00Z","-0100-02-29T00:00:00Z"]]`)),
		collection(feature("solar-eclipse", "partial-footprint", lineGeometry, `"time":"-0100-02-28T23:59:00Z","partial_end_on_earth":"-0100-02-29T00:00:00Z"`)),
		`{"type":"FeatureCollection","time_scale":"UT1","features":[` + feature("custom", "marker", lineGeometry, `"time":"50000-01-01T00:00:00Z"`) + `]}`,
	} {
		if _, err := FromGeoJSON([]byte(input), Options{}); err == nil {
			test.Errorf("accepted invalid timeline: %s", input)
		}
	}
}

func TestKMLInvalidUT1Result(test *testing.T) {
	input := `{"type":"FeatureCollection","time_scale":"UT1","features":[` +
		feature("custom", "marker", lineGeometry, `"time":"39999-12-15T12:00:00Z"`) + `]}`
	if _, err := FromGeoJSON([]byte(input), Options{}); err == nil {
		test.Fatal("expected an error for an unrepresentable UTC conversion")
	}
}

func TestKMLHiddenLineSegmentBounds(test *testing.T) {
	valid := feature("solar-eclipse", "center-line", lineGeometry,
		`"times":[["2026-06-11T12:00:00Z","2026-06-11T12:02:00Z"]]`)
	merged := feature("solar-eclipse", "center-line",
		`{"type":"MultiLineString","coordinates":[[[1,2],[1,2]],[[120,30],[121,31]]]}`,
		`"times":[["1900-06-11T12:00:00Z","1900-06-11T12:00:00Z"],["2026-06-11T12:00:00Z","2026-06-11T12:02:00Z"]]`)
	for _, options := range []Options{{}, {NoTimes: true}} {
		want, err := FromGeoJSON([]byte(collection(valid)), options)
		if err != nil {
			test.Fatal(err)
		}
		got, err := FromGeoJSON([]byte(collection(merged)), options)
		if err != nil {
			test.Fatal(err)
		}
		if string(got) != string(want) {
			test.Errorf("hidden segment changed document (NoTimes=%v)", options.NoTimes)
		}
	}
}

func TestCustomEventPreservesThirdPartyTimeSemantics(t *testing.T) {
	input := collection(
		feature("custom", "north-limit", lineGeometry, `"time":"2026-08-12T17:00:00Z"`),
		feature("custom", "partial-footprint", lineGeometry, `"time":"2026-08-12T17:00:00Z"`),
		feature("custom", "partial-footprint", lineGeometry, `"time":"2026-08-12T17:10:00Z"`),
	)
	root := convert(t, input, Options{})
	limits := placemarksOfRole(root, "north-limit")
	if len(limits) != 1 || limits[0].TimeStamp == nil || limits[0].TimeStamp.When != "2026-08-12T17:00:00Z" {
		t.Fatalf("custom/north-limit should keep TimeStamp, got %+v", limits)
	}
	footprints := placemarksOfRole(root, "partial-footprint")
	if len(footprints) != 2 {
		t.Fatalf("got %d custom/partial-footprint placemarks, want 2", len(footprints))
	}
	for index, item := range footprints {
		if item.TimeSpan != nil || item.TimeStamp == nil {
			t.Fatalf("custom/partial-footprint[%d] should keep independent TimeStamp, got TimeSpan=%+v TimeStamp=%+v",
				index, item.TimeSpan, item.TimeStamp)
		}
	}
}

func TestNoTimesSolarCenterLineWithoutLabelHasEmptyName(t *testing.T) {
	input := collection(
		feature("solar-eclipse", "center-line",
			`{"type":"MultiLineString","coordinates":[[[10,20],[11,21]]]}`,
			`"times":[["2026-08-12T17:00:00Z","2026-08-12T18:30:00Z"]]`),
	)
	items := placemarksOfRole(convert(t, input, Options{NoTimes: true}), "center-line")
	if len(items) != 1 || items[0].Name != "" {
		t.Fatalf("NoTimes solar-eclipse/center-line without label should have empty name, got %+v", items)
	}
}

func coordinatesOf(shape geometry) []string {
	result := []string{}
	switch {
	case shape.Point != nil:
		result = append(result, shape.Point.Coordinates)
	case shape.LineString != nil:
		result = append(result, shape.LineString.Coordinates)
	case shape.Polygon != nil:
		result = append(result, ringCoordinates(*shape.Polygon)...)
	case shape.MultiGeometry != nil:
		for _, item := range shape.MultiGeometry.Points {
			result = append(result, item.Coordinates)
		}
		for _, item := range shape.MultiGeometry.Lines {
			result = append(result, item.Coordinates)
		}
		for _, item := range shape.MultiGeometry.Polygons {
			result = append(result, ringCoordinates(item)...)
		}
	}
	return result
}

// lineCoordinatesOf 只取折线坐标：面的环允许含 ±180 接缝段（那是填充边界），
// 而面的样式写了 outline=0，客户端不会描它。
func lineCoordinatesOf(shape geometry) []string {
	result := []string{}
	switch {
	case shape.LineString != nil:
		result = append(result, shape.LineString.Coordinates)
	case shape.MultiGeometry != nil:
		for _, item := range shape.MultiGeometry.Lines {
			result = append(result, item.Coordinates)
		}
	}
	return result
}

func ringCoordinates(shape polygon) []string {
	result := []string{}
	if shape.OuterBoundaryIs != nil {
		result = append(result, shape.OuterBoundaryIs.Ring.Coordinates)
	}
	for _, inner := range shape.InnerBoundaries {
		result = append(result, inner.Ring.Coordinates)
	}
	return result
}

func TestFromGeoJSONAcceptsLibraryOutput(t *testing.T) {
	info := eclipse.ClosestLunarEclipse(time.Date(2029, time.January, 1, 0, 0, 0, 0, time.UTC))
	data, err := geojson.MarshalLunarEclipse(info, 48)
	if err != nil {
		t.Fatalf("MarshalLunarEclipse: %v", err)
	}
	out, err := FromGeoJSON(data, Options{})
	if err != nil {
		t.Fatalf("转换本库 GeoJSON 失败：%v", err)
	}
	var root kmlRoot
	if err := xml.Unmarshal(out, &root); err != nil {
		t.Fatalf("输出不是合法 KML：%v", err)
	}
	if len(root.Document.Folders) == 0 {
		t.Fatal("本库月食 GeoJSON 应至少产出一个图层")
	}
	if root.Document.LookAt == nil {
		t.Fatal("应输出 LookAt")
	}
}

// 契约补充（review 修复）：LookAt.range 用米；Style 子元素按 KML sequence；样式 id 合法；
// when 保留小数秒；SkipRoles 裁光全部要素时报错。
func TestLookAtRangeIsMeters(t *testing.T) {
	wide := feature("solar-eclipse", "center-line",
		`{"type":"LineString","coordinates":[[-60,10],[60,20]]}`, "")
	root := convert(t, collection(wide), Options{})
	if root.Document.LookAt == nil {
		t.Fatal("缺少 LookAt")
	}
	// 120° 经度跨度约 1.2e7 m；若仍按千米写入会是 1e4 量级。
	if rangeMeters := root.Document.LookAt.Range; rangeMeters < 1e7 {
		t.Fatalf("LookAt range = %v, 应使用米（≥1e7）", rangeMeters)
	}
	narrow := feature("solar-eclipse", "time-marker",
		`{"type":"Point","coordinates":[121.5,31.2]}`, "")
	small := convert(t, collection(narrow), Options{})
	if small.Document.LookAt == nil || small.Document.LookAt.Range < 2e5 {
		t.Fatalf("小要素的 LookAt range 下限应为 200 km：%+v", small.Document.LookAt)
	}
}

func TestStyleElementsFollowKMLSequence(t *testing.T) {
	input := collection(feature("solar-eclipse", "central-band",
		`{"type":"Polygon","coordinates":[[[100,20],[101,20],[101,21],[100,20]]]}`, ""))
	out, err := FromGeoJSON([]byte(input), Options{})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	icon := strings.Index(text, "<IconStyle>")
	line := strings.Index(text, "<LineStyle>")
	poly := strings.Index(text, "<PolyStyle>")
	if icon < 0 || line < 0 || poly < 0 || !(icon < line && line < poly) {
		t.Fatalf("Style 子元素顺序应为 IconStyle<LineStyle<PolyStyle：%d %d %d", icon, line, poly)
	}
}

func TestStyleIDsAreValidAndUnique(t *testing.T) {
	input := collection(
		feature("", "third-party & <role>", `{"type":"LineString","coordinates":[[0,0],[1,1]]}`, ""),
		feature("", "third-party-_-role-", `{"type":"LineString","coordinates":[[0,0],[1,1]]}`, ""),
	)
	out, err := FromGeoJSON([]byte(input), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var root kmlRoot
	if err := xml.Unmarshal(out, &root); err != nil {
		t.Fatal(err)
	}
	valid := regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	seen := map[string]bool{}
	for _, style := range root.Document.Styles {
		if !valid.MatchString(style.ID) {
			t.Errorf("样式 id 不是合法 NCName：%q", style.ID)
		}
		if seen[style.ID] {
			t.Errorf("样式 id 重复：%q", style.ID)
		}
		seen[style.ID] = true
	}
	if len(seen) != 2 {
		t.Fatalf("样式数 = %d, want 2", len(seen))
	}
	if !strings.Contains(string(out), "#"+firstStyleID(t, root)) {
		t.Fatal("styleUrl 未引用清洗后的 id")
	}
	// 图层名仍应是原始 role，而不是清洗后的 id。
	foundRaw := false
	for _, folder := range root.Document.Folders {
		if folder.Name == "third-party & <role>" {
			foundRaw = true
		}
	}
	if !foundRaw {
		t.Fatalf("图层名未保留原始 role：%+v", root.Document.Folders)
	}
}

func firstStyleID(t *testing.T, root kmlRoot) string {
	t.Helper()
	if len(root.Document.Styles) == 0 {
		t.Fatal("缺少样式")
	}
	return root.Document.Styles[0].ID
}

func TestTimeStampsKeepSubSecondPrecision(t *testing.T) {
	input := collection(feature("solar-eclipse", "time-marker",
		`{"type":"Point","coordinates":[121.5,31.2]}`,
		`"time":"2024-04-08T18:17:20.123456789Z","label":"02:17"`))
	root := convert(t, input, Options{})
	items := placemarksOfRole(root, "time-marker")
	if len(items) != 1 || items[0].TimeStamp == nil {
		t.Fatalf("时间标记 = %+v", items)
	}
	if items[0].TimeStamp.When != "2024-04-08T18:17:20.123456789Z" {
		t.Fatalf("when = %q, 应保留小数秒", items[0].TimeStamp.When)
	}
}

func TestSkipRolesRejectsDroppingEverything(t *testing.T) {
	input := collection(feature("solar-eclipse", "partial-footprint",
		`{"type":"Polygon","coordinates":[[[100,20],[101,21],[102,20],[100,20]]]}`, ""))
	if _, err := FromGeoJSON([]byte(input), Options{SkipRoles: []string{"partial-footprint"}}); err == nil {
		t.Fatal("裁光全部要素时应报错，而不是输出空 Document")
	}
}

func TestMixedEventsPrefixFolderNames(t *testing.T) {
	input := collection(
		feature("solar-eclipse", "center-line", lineGeometry, ""),
		feature("lunar-occultation", "center-line", lineGeometry, ""),
	)
	root := convert(t, input, Options{})
	if len(root.Document.Folders) != 2 {
		t.Fatalf("图层数 = %d, want 2", len(root.Document.Folders))
	}
	for _, folder := range root.Document.Folders {
		if !strings.Contains(folder.Name, " · ") {
			t.Fatalf("多事件集合的图层名应带事件前缀：%q", folder.Name)
		}
	}
	if root.Document.Name != "GeoJSON" {
		t.Fatalf("多事件集合的文档名不该只写首个事件：%q", root.Document.Name)
	}
	single := convert(t, collection(feature("solar-eclipse", "center-line", lineGeometry, "")), Options{})
	if single.Document.Folders[0].Name != "中心线" {
		t.Fatalf("单事件集合不应加前缀：%q", single.Document.Folders[0].Name)
	}
	if single.Document.Name != "日食" {
		t.Fatalf("单事件集合的文档名应按事件类型：%q", single.Document.Name)
	}
}

func TestEmptyCollectionProducesDocumentWithoutLayers(t *testing.T) {
	out, err := FromGeoJSON([]byte(`{"type":"FeatureCollection","features":[]}`), Options{})
	if err != nil {
		t.Fatalf("空集合应合法：%v", err)
	}
	var root kmlRoot
	if err := xml.Unmarshal(out, &root); err != nil {
		t.Fatal(err)
	}
	if len(root.Document.Folders) != 0 || len(root.Document.Styles) != 0 {
		t.Fatalf("空集合不该产生图层或样式：%+v", root.Document)
	}
}

// 契约：折线同样要在反经线接缝处断开。本库 geojson 的 band-outline 是"闭合环线"，
// 环上带 ±180 接缝段；只处理面的轮廓会让这条折线在换日线上画出一条直线。
func TestClosedLineSeamIsNotDrawn(t *testing.T) {
	input := collection(feature("lunar-occultation", "band-outline",
		`{"type":"MultiLineString","coordinates":[[[170,10],[180,10],[180,-10],[170,-10],[170,10]],[[-180,-10],[-170,-10],[-170,10],[-180,10],[-180,-10]]]}`, ""))
	root := convert(t, input, Options{})
	items := placemarksOfRole(root, "band-outline")
	if len(items) != 1 {
		t.Fatalf("Placemark 数 = %d, want 1", len(items))
	}
	texts := coordinatesOf(items[0].geometry)
	// 东侧环的接缝边在环中段，切成 2 段；西侧环的接缝边在收尾处，只切成 1 段：共 3 段。
	if len(texts) != 3 {
		t.Fatalf("接缝切分后应有 3 段折线，得到 %d：%v", len(texts), texts)
	}
	for _, text := range texts {
		previous := math.NaN()
		previousLatitude := math.NaN()
		for _, token := range strings.Fields(text) {
			parts := strings.Split(token, ",")
			longitude, err := strconv.ParseFloat(parts[0], 64)
			if err != nil {
				t.Fatalf("解析经度 %q：%v", token, err)
			}
			latitude, err := strconv.ParseFloat(parts[1], 64)
			if err != nil {
				t.Fatalf("解析纬度 %q：%v", token, err)
			}
			if !math.IsNaN(previous) && math.Abs(math.Abs(previous)-180) < 1e-9 &&
				math.Abs(math.Abs(longitude)-180) < 1e-9 && math.Abs(latitude-previousLatitude) > 1e-12 {
				t.Fatalf("折线上仍残留日界线段：%s", text)
			}
			previous, previousLatitude = longitude, latitude
		}
	}
}

// 端到端：真实星掩的 band-outline 跨反经线，转换后的 KML 不得出现沿 ±180 的直线段。
func TestLibraryOccultationOutputDrawsNoSeamLine(t *testing.T) {
	antares := moon.StarCoordinate{
		ID: "Antares", RA: 247.3516666666667, Dec: -26.431944444444444,
		Epoch:                          time.Date(2000, 1, 1, 12, 0, 0, 0, time.UTC),
		Frame:                          moon.CoordinateFrameJ2000,
		ProperMotionRACosDecMasPerYear: -10,
		ProperMotionDecMasPerYear:      -20,
		ParallaxMas:                    24,
	}
	paths, err := moon.FindStarOccultationPaths(
		time.Date(2026, time.February, 11, 0, 0, 0, 0, time.UTC),
		time.Date(2026, time.February, 12, 0, 0, 0, 0, time.UTC), antares,
		moon.OccultationPathOptions{Step: 10 * time.Minute, TargetSpacingKM: 200, DisableFootprints: true, DisableRiseSet: true})
	if err != nil || len(paths) == 0 {
		t.Fatalf("FindStarOccultationPaths: paths=%d err=%v", len(paths), err)
	}
	data, err := geojson.MarshalStarOccultation(paths[0])
	if err != nil {
		t.Fatalf("MarshalStarOccultation: %v", err)
	}
	out, err := FromGeoJSON(data, Options{})
	if err != nil {
		t.Fatalf("FromGeoJSON: %v", err)
	}
	var root kmlRoot
	if err := xml.Unmarshal(out, &root); err != nil {
		t.Fatalf("输出不是合法 KML：%v", err)
	}
	seams := 0
	for _, folder := range root.Document.Folders {
		for _, item := range folder.Placemarks {
			for _, coordinates := range lineCoordinatesOf(item.geometry) {
				previousLongitude, previousLatitude := math.NaN(), math.NaN()
				for _, token := range strings.Fields(coordinates) {
					parts := strings.Split(token, ",")
					longitude, parseErr := strconv.ParseFloat(parts[0], 64)
					if parseErr != nil {
						t.Fatalf("解析经度 %q：%v", token, parseErr)
					}
					latitude, parseErr := strconv.ParseFloat(parts[1], 64)
					if parseErr != nil {
						t.Fatalf("解析纬度 %q：%v", token, parseErr)
					}
					if !math.IsNaN(previousLongitude) && math.Abs(math.Abs(previousLongitude)-180) < 1e-9 &&
						math.Abs(math.Abs(longitude)-180) < 1e-9 && math.Abs(latitude-previousLatitude) > 1e-12 {
						seams++
					}
					previousLongitude, previousLatitude = longitude, latitude
				}
			}
		}
	}
	if seams != 0 {
		t.Fatalf("KML 里仍画出 %d 条日界线直线段", seams)
	}
}

// 契约：整条都落在 ±180 上的线是真实边界（例如极区被反经线裁出的边），原样保留而不是报错。
func TestLineOnTheSeamIsPreserved(t *testing.T) {
	input := collection(feature("lunar-occultation", "visibility-boundary",
		`{"type":"LineString","coordinates":[[180,-80],[180,-60],[180,-40]]}`, ""))
	root := convert(t, input, Options{})
	items := placemarksOfRole(root, "visibility-boundary")
	if len(items) != 1 {
		t.Fatalf("Placemark 数 = %d, want 1", len(items))
	}
	texts := coordinatesOf(items[0].geometry)
	if len(texts) != 1 {
		t.Fatalf("接缝上的线应原样保留 1 段，得到 %d", len(texts))
	}
	if !strings.Contains(texts[0], "180,-80") || !strings.Contains(texts[0], "180,-40") {
		t.Fatalf("坐标未保留：%s", texts[0])
	}
}

// 契约补充（review 修复）：LookAt 子元素按 KML 2.2 sequence；单点路径片段跳过而不是让整份转换失败；
// 多几何要素的标量 time 也变成 TimeStamp；环上除接缝外的真实边一条不少；任意 event 都支持样式覆盖。

func splitPositions(text string) [][2]float64 {
	result := [][2]float64{}
	for _, chunk := range strings.Fields(text) {
		parts := strings.Split(chunk, ",")
		if len(parts) < 2 {
			continue
		}
		longitude, firstErr := strconv.ParseFloat(parts[0], 64)
		latitude, secondErr := strconv.ParseFloat(parts[1], 64)
		if firstErr != nil || secondErr != nil {
			continue
		}
		result = append(result, [2]float64{longitude, latitude})
	}
	return result
}

func TestLookAtElementsFollowKMLSequence(t *testing.T) {
	out, err := FromGeoJSON([]byte(collection(feature("solar-eclipse", "center-line", lineGeometry, ""))), Options{})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	start := strings.Index(text, "<LookAt>")
	end := strings.Index(text, "</LookAt>")
	if start < 0 || end < start {
		t.Fatalf("缺少 LookAt：%s", text)
	}
	block := text[start:end]
	order := []int{}
	for _, name := range []string{"longitude", "latitude", "heading", "tilt", "range"} {
		order = append(order, strings.Index(block, "<"+name+">"))
	}
	for index, position := range order {
		if position < 0 {
			t.Fatalf("LookAt 缺少第 %d 个子元素：%s", index, block)
		}
		if index > 0 && position < order[index-1] {
			t.Fatalf("LookAt 子元素顺序应为 longitude<latitude<heading<tilt<range（KML 2.2 sequence）：%s", block)
		}
	}
}

func TestDegenerateLineFragmentIsSkipped(t *testing.T) {
	degenerate := feature("solar-eclipse", "horizon-connector",
		`{"type":"LineString","coordinates":[[120,30],[120,30]]}`, "")
	valid := feature("solar-eclipse", "center-line", lineGeometry, "")
	root := convert(t, collection(degenerate, valid), Options{})
	if len(placemarksOfRole(root, "horizon-connector")) != 0 {
		t.Fatal("两个相同坐标的单点片段不应画出折线")
	}
	if len(placemarksOfRole(root, "center-line")) != 1 {
		t.Fatal("同一集合里的有效折线应保留")
	}
	if len(root.Document.Folders) != 1 {
		t.Fatalf("退化的要素不应留下空图层：%+v", root.Document.Folders)
	}
	if _, err := FromGeoJSON([]byte(collection(degenerate)), Options{}); err == nil ||
		!strings.Contains(err.Error(), "drawable geometry") {
		t.Fatalf("全部几何都不可画时应报错，实际：%v", err)
	}
}

func TestMultiGeometryScalarTimeBecomesTimeStamp(t *testing.T) {
	input := collection(feature("solar-eclipse", "time-marker",
		`{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[1,2]},{"type":"Point","coordinates":[3,4]}]}`,
		`"time":"2024-04-08T18:00:00Z"`))
	root := convert(t, input, Options{})
	placemarks := placemarksOfRole(root, "time-marker")
	if len(placemarks) != 1 {
		t.Fatalf("多几何要素应合成一个 Placemark：%d", len(placemarks))
	}
	if placemarks[0].TimeStamp == nil || placemarks[0].TimeStamp.When != "2024-04-08T18:00:00Z" {
		t.Fatalf("多几何要素丢失 TimeStamp：%+v", placemarks[0])
	}
	if placemarks[0].ExtendedData != nil {
		for _, data := range placemarks[0].ExtendedData.Data {
			if data.Name == "time" {
				t.Fatal("time 已变成 TimeStamp，不应再留在 ExtendedData")
			}
		}
	}
}

func TestSeamCutRingKeepsRealClosingEdge(t *testing.T) {
	input := collection(feature("solar-eclipse", "band-outline",
		`{"type":"Polygon","coordinates":[[[170,10],[180,10],[180,-10],[170,-10],[170,10]]]}`, ""))
	root := convert(t, input, Options{})
	placemarks := placemarksOfRole(root, "band-outline")
	if len(placemarks) != 1 {
		t.Fatalf("带边界应是一个 Placemark：%d", len(placemarks))
	}
	lines := lineCoordinatesOf(placemarks[0].geometry)
	if len(lines) != 1 {
		t.Fatalf("环上只有一条接缝边，应合成一条折线：%v", lines)
	}
	points := splitPositions(lines[0])
	if len(points) != 4 {
		t.Fatalf("三条真实边应有四个顶点：%v", lines)
	}
	meridian, seam := 0, 0
	for index := 0; index+1 < len(points); index++ {
		from, to := points[index], points[index+1]
		if math.Abs(from[0]-170) < 1e-9 && math.Abs(to[0]-170) < 1e-9 {
			meridian++
		}
		if math.Abs(math.Abs(from[0])-180) < 1e-9 && math.Abs(math.Abs(to[0])-180) < 1e-9 {
			seam++
		}
	}
	if meridian != 1 {
		t.Fatalf("经度 170° 的真实闭合边被漏掉：%v", lines)
	}
	if seam != 0 {
		t.Fatalf("折线里不应画出接缝：%v", lines)
	}
}

func TestCustomEventStyleOverride(t *testing.T) {
	input := collection(feature("custom-event", "route", lineGeometry, ""))
	for _, key := range []string{"route", "custom-event/route"} {
		root := convert(t, input, Options{Styles: map[string]Style{key: {LineColor: "ff00ff00", LineWidth: 7}}})
		style := styleByID(t, root, firstStyleID(t, root))
		if style.LineStyle == nil || style.LineStyle.Color != "ff00ff00" || style.LineStyle.Width != 7 {
			t.Fatalf("样式键 %q 未生效：%+v", key, style.LineStyle)
		}
		if names := folderNames(root); len(names) != 1 || names[0] != "route" {
			t.Fatalf("单个事件时图层名应只用 role：%v", names)
		}
	}
}

func folderNames(root kmlRoot) []string {
	names := []string{}
	for _, folder := range root.Document.Folders {
		names = append(names, folder.Name)
	}
	return names
}

func TestStyleKeysDoNotCollideAcrossEventAndRole(t *testing.T) {
	// (event=foo-bar, role=baz) 与 (event=foo, role=bar-baz) 拼出的 id 相同，
	// 但它们是两个图层、两个样式，不能并成一个。
	input := collection(
		feature("foo-bar", "baz", lineGeometry, ""),
		feature("foo", "bar-baz", `{"type":"LineString","coordinates":[[5,6],[7,8]]}`, ""),
	)
	root := convert(t, input, Options{})
	if len(root.Document.Folders) != 2 {
		t.Fatalf("两个 (event, role) 应各成一个图层：%+v", folderNames(root))
	}
	styles := map[string]bool{}
	for _, style := range root.Document.Styles {
		if styles[style.ID] {
			t.Fatalf("样式 id 重复：%q", style.ID)
		}
		styles[style.ID] = true
	}
	if len(styles) != 2 {
		t.Fatalf("两个 (event, role) 应各有自己的样式：%d", len(styles))
	}
	for _, folder := range root.Document.Folders {
		if len(folder.Placemarks) != 1 {
			t.Fatalf("图层 %q 的 Placemark 数应为 1：%d", folder.Name, len(folder.Placemarks))
		}
		if !styles[strings.TrimPrefix(folder.Placemarks[0].StyleURL, "#")] {
			t.Fatalf("图层 %q 引用了不存在的样式 %q", folder.Name, folder.Placemarks[0].StyleURL)
		}
	}
}

func TestDocumentExtendedDataIsCommonIntersection(t *testing.T) {
	first := feature("solar-eclipse", "central-shadow-footprint",
		`{"type":"Polygon","coordinates":[[[100,20],[101,20],[101,21],[100,20]]]}`,
		`"model":"nasa_bulletin_split_k","eclipse_type":"total","central_duration_seconds":123.4,"closure":{"kind":"horizon","exact":true}`)
	second := feature("solar-eclipse", "center-line", lineGeometry, `"model":"nasa_bulletin_split_k","eclipse_type":"total"`)
	root := convert(t, collection(first, second), Options{})
	shared := map[string]string{}
	if root.Document.ExtendedData != nil {
		for _, data := range root.Document.ExtendedData.Data {
			shared[data.Name] = data.Value
		}
	}
	for _, name := range []string{"model", "eclipse_type", "event"} {
		if _, ok := shared[name]; !ok {
			t.Fatalf("全体要素共有的属性 %q 应写进 Document：%v", name, shared)
		}
	}
	for _, name := range []string{"central_duration_seconds", "closure"} {
		if _, ok := shared[name]; ok {
			t.Fatalf("只在部分要素上出现的属性 %q 不该冒充集合属性", name)
		}
	}
	placemarks := placemarksOfRole(root, "central-shadow-footprint")
	if len(placemarks) != 1 || placemarks[0].ExtendedData == nil {
		t.Fatalf("足迹要素应带自己的 ExtendedData：%+v", placemarks)
	}
	local := map[string]string{}
	for _, data := range placemarks[0].ExtendedData.Data {
		local[data.Name] = data.Value
	}
	if local["central_duration_seconds"] != "123.4" {
		t.Fatalf("要素独有属性应留在 Placemark：%v", local)
	}
	if !strings.Contains(local["closure"], `"kind":"horizon"`) {
		t.Fatalf("嵌套属性应写进 Placemark：%v", local)
	}
	for _, name := range []string{"model", "eclipse_type"} {
		if _, ok := local[name]; ok {
			t.Fatalf("已提升到集合层的属性 %q 不该在 Placemark 里重复", name)
		}
	}
}

// 仅见半影的两条带从中英图层名到配色都要能对号：中文「半影月出/半影月落」，英文 "Penumbra moonrise/moonset"。
func TestLunarPenumbraBandFeaturesCarryNames(t *testing.T) {
	date := time.Date(2029, 1, 1, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	info, ok := eclipse.LunarEclipseOnDate(date)
	if !ok {
		t.Fatal("missing lunar eclipse")
	}
	data, err := geojson.MarshalLunarEclipse(info, 360)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		language string
		names    []string
	}{
		{"", []string{"半影月出", "半影月落"}},
		{"en", []string{"Penumbra moonrise", "Penumbra moonset"}},
	} {
		out, convertErr := FromGeoJSON(data, Options{Language: tc.language})
		if convertErr != nil {
			t.Fatalf("FromGeoJSON(%q): %v", tc.language, convertErr)
		}
		text := string(out)
		for _, name := range tc.names {
			if !strings.Contains(text, "<name>"+name+"</name>") {
				t.Fatalf("language %q: KML 缺少图层名 %q", tc.language, name)
			}
		}
	}
}

// 契约：第三方输入里真正跨过反经线的面在 ±180 处切成两块，填充环里不得出现跨 180° 的边。
func TestCrossingPolygonIsSplitAtAntimeridian(t *testing.T) {
	inputs := []string{
		`{"type":"Polygon","coordinates":[[[179,10],[-179,10],[-179,12],[179,12],[179,10]]]}`,
		`{"type":"Polygon","coordinates":[[[-179,10],[179,10],[179,12],[-179,12],[-179,10]]]}`,
		`{"type":"MultiPolygon","coordinates":[[[[170,0],[-170,0],[-170,20],[170,20],[170,0]],[[175,5],[175,15],[-175,15],[-175,5],[175,5]]]]}`,
	}
	for _, input := range inputs {
		root := convert(t, collection(feature("solar-eclipse", "central-band", input, "")), Options{FillContext: true})
		polygons := 0
		for _, item := range placemarksOfRole(root, "central-band") {
			for _, coordinates := range coordinatesOf(item.geometry) {
				positions := splitPositions(coordinates)
				for index := 1; index < len(positions); index++ {
					if math.Abs(positions[index][0]-positions[index-1][0]) > 180 {
						t.Fatalf("%s: edge %v → %v spans the globe", input, positions[index-1], positions[index])
					}
				}
			}
			if item.MultiGeometry != nil {
				polygons += len(item.MultiGeometry.Polygons)
			}
		}
		if polygons != 2 {
			t.Fatalf("%s: %d polygons, want 2", input, polygons)
		}
	}
}
