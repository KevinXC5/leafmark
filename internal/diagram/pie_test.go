package diagram

import (
	"math"
	"strings"
	"testing"
)

// 饼图的语法覆盖面：标题、showData 与图例。
func TestPieSyntax(t *testing.T) {
	checkSyntax(t, []syntaxCase{
		{name: "带标题", kind: KindPie, nodes: 0, edges: 0, src: "pie title 占比\n\"A\" : 40\n\"B\" : 60"},
		{name: "showData", kind: KindPie, nodes: 0, edges: 0, src: "pie showData\n\"A\" : 1"},
		{name: "无标题", kind: KindPie, nodes: 0, edges: 0, src: "pie\n\"A\" : 1\n\"B\" : 2"},
		{name: "中文分片", kind: KindPie, nodes: 0, edges: 0, src: "pie showData\ntitle 阅读分布\n\"纸质书\" : 45\n\"电子书\" : 35\n\"有声书\" : 20"},
		{name: "小数权重", kind: KindPie, nodes: 0, edges: 0, src: "pie\n\"A\" : 12.5\n\"B\" : 87.5"},
	})
}

// showData 要在图例里带上完整数值（不使用科学计数法）与百分比，未写 showData 时仅显示百分比。
func TestPieShowDataLegend(t *testing.T) {
	svg := svgOf(t, "pie showData\ntitle 占比\n\"阅读\" : 120\n\"写作\" : 45.5")
	texts := strings.Join(svgTexts(svg), "|")
	for _, want := range []string{"占比", "阅读", "写作", "120", "45.5", "%"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("图例里缺少 %q：%s", want, texts)
		}
	}
	if strings.Contains(texts, "e+") {
		t.Fatalf("图例数值不应使用科学计数法：%s", texts)
	}

	plain := strings.Join(svgTexts(svgOf(t, "pie\n\"阅读\" : 120\n\"写作\" : 80")), "|")
	if strings.Contains(plain, "120") || !strings.Contains(plain, "%") {
		t.Fatalf("未写 showData 时不应显示原始数值但应保留百分比：%s", plain)
	}
}

// 分片的角度要和数值成比例，相邻两片不能互换大小。
func TestPieSliceAnglesFollowValues(t *testing.T) {
	var spans []float64
	for _, mk := range arrange(mustParse(t, "pie\n\"小\" : 1\n\"大\" : 9"), fakeMetrics()).marks {
		if mk.kind != "slice" || len(mk.points) < 3 {
			continue
		}
		spans = append(spans, arcSpan(mk.points))
	}
	if len(spans) != 2 {
		t.Fatalf("分片数=%d", len(spans))
	}
	if spans[0] >= spans[1] {
		t.Fatalf("数值小的分片角度反而更大：%v / %v", spans[0], spans[1])
	}
	// 1:9 的两个分片应约为 36° 与 324°。
	if ratio := spans[1] / spans[0]; ratio < 8.5 || ratio > 9.5 {
		t.Fatalf("分片角度之比=%v，期望约 9", ratio)
	}
}

// arcSpan 按相邻采样点的角度增量累加出扇形张角。只比较首尾两点无法区分
// 长短弧，因此沿采样点逐步累加。
func arcSpan(points [][2]float32) float64 {
	center := points[0]
	angle := func(p [2]float32) float64 {
		return math.Atan2(float64(p[1]-center[1]), float64(p[0]-center[0]))
	}
	total := 0.0
	prev := angle(points[1])
	for _, p := range points[2:] {
		cur := angle(p)
		d := cur - prev
		for d > math.Pi {
			d -= 2 * math.Pi
		}
		for d < -math.Pi {
			d += 2 * math.Pi
		}
		total += d
		prev = cur
	}
	if total < 0 {
		total = -total
	}
	return total
}

// 零值总和或非数字权重必须被拒绝，不能画出空饼。
func TestPieRejectsInvalidValues(t *testing.T) {
	for _, src := range []string{
		"pie\n\"空\" : 0\n",
		"pie\n\"负\" : -1\n\"b\" : 2",
		"pie\n\"甲\" : NaN",
		"pie\n\"甲\"",
	} {
		if g, err := Parse(src); err == nil {
			t.Fatalf("%q 应返回错误，得到 %+v", src, g)
		}
	}
}

// 深色纸面应切换到深色系列配色，超过 8 类时回退中性色且不越界。
func TestPieDarkModeAndManySlices(t *testing.T) {
	var b strings.Builder
	b.WriteString("pie\n")
	for i := 1; i <= 10; i++ {
		b.WriteString("\"类" + string(rune('A'+i-1)) + "\" : 10\n")
	}
	g := mustParse(t, b.String())
	light := g.Layout(testStyle(), 640).SVG()
	darkStyle := testStyle()
	darkStyle.LabelFill = darkStyle.Text
	dark := g.Layout(darkStyle, 640).SVG()
	if !strings.Contains(light, "#2a78d6") {
		t.Fatalf("浅色饼图未使用浅色系列色")
	}
	if !strings.Contains(dark, "#3987e5") {
		t.Fatalf("深色饼图未使用深色系列色")
	}
	if countOf(light, "<path") != 10 {
		t.Fatalf("10 个分片应画出 10 个扇形，实际 %d", countOf(light, "<path"))
	}
}
