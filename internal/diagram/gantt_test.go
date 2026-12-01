package diagram

import (
	"testing"
	"time"
)

// 甘特图的语法覆盖面：日期格式、区段、依赖与状态标记。
func TestGanttSyntax(t *testing.T) {
	checkSyntax(t, []syntaxCase{
		{name: "基础", kind: KindGantt, nodes: 0, edges: 0, src: "gantt\ntitle 计划\ndateFormat YYYY-MM-DD\nsection 阶段一\n设计 :a1, 2024-01-01, 30d\n开发 :a2, after a1, 20d"},
		{name: "状态标记", kind: KindGantt, nodes: 0, edges: 0, src: "gantt\nsection S\n完成 :done, a1, 2024-01-01, 10d\n进行 :active, a2, after a1, 5d\n关键 :crit, a3, after a2, 3d"},
		{name: "里程碑", kind: KindGantt, nodes: 0, edges: 0, src: "gantt\nsection S\n里程碑 :milestone, m1, 2024-02-01, 0d"},
		{name: "绝对结束日期", kind: KindGantt, nodes: 0, edges: 0, src: "gantt\ndateFormat YYYY-MM-DD\nsection S\nA :a1, 2024-01-01, 2024-01-10"},
		{name: "axisFormat", kind: KindGantt, nodes: 0, edges: 0, src: "gantt\ndateFormat YYYY-MM-DD\naxisFormat %m-%d\nsection S\nA :a1, 2024-01-01, 10d"},
		{name: "excludes 排除日", kind: KindGantt, gap: "甘特图的 excludes 尚未实现", src: "gantt\ndateFormat YYYY-MM-DD\nexcludes weekends\nsection S\nA :a1, 2024-01-01, 10d"},
		{name: "todayMarker", kind: KindGantt, gap: "甘特图的 todayMarker 尚未实现", src: "gantt\ndateFormat YYYY-MM-DD\ntodayMarker off\nsection S\nA :a1, 2024-01-01, 10d"},
		{name: "多时长单位", kind: KindGantt, nodes: 0, edges: 0, src: "gantt\ndateFormat YYYY-MM-DD HH:mm\nsection S\nA :a1, 2024-01-01 09:00, 2h\nB :a2, after a1, 30m\nC :a3, after a2, 1w"},
		{name: "多依赖 after", kind: KindGantt, nodes: 0, edges: 0, src: "gantt\ndateFormat YYYY-MM-DD\nsection S\nA :a1, 2024-01-01, 5d\nB :b1, 2024-01-01, 10d\nC :c1, after a1 b1, 3d"},
		{name: "隐式接续前任务", kind: KindGantt, nodes: 0, edges: 0, src: "gantt\ndateFormat YYYY-MM-DD\nsection S\nA :a1, 2024-01-01, 5d\nB :3d"},
		{name: "带ID隐式接续前任务", kind: KindGantt, nodes: 0, edges: 0, src: "gantt\ndateFormat YYYY-MM-DD\nsection S\nA :a1, 2024-01-01, 5d\nB :b1, 3d\nC :after b1, 2d"},
	})
}

// 时间轴按 dateFormat 解析，任务与区段名称都要画出来。
func TestGanttTimelineIsDrawn(t *testing.T) {
	svg := svgOf(t, "gantt\ntitle 计划\ndateFormat YYYY-MM-DD\nsection 阶段一\n设计 :a1, 2024-01-01, 30d\n开发 :a2, after a1, 20d")
	requireTexts(t, svg, "计划", "阶段一", "设计", "开发")
	if !hasDateText(svg) {
		t.Fatalf("时间轴上没有日期刻度：%q", svgTexts(svg))
	}
}

// hasDateText 报告 SVG 里是否有形如 2024-01-01 的日期刻度。
func hasDateText(svg string) bool {
	for _, s := range svgTexts(svg) {
		if _, err := time.Parse("2006-01-02", s); err == nil {
			return true
		}
	}
	return false
}

// after 依赖要让后一个任务从前者结束处开始，而不是与前者同时启动。
func TestGanttAfterDependency(t *testing.T) {
	g := mustParse(t, "gantt\ndateFormat YYYY-MM-DD\nsection S\n甲 :a1, 2024-01-01, 10d\n乙 :a2, after a1, 5d")
	geo := arrange(g, fakeMetrics())
	var bars []mark
	for _, mk := range geo.marks {
		if mk.kind == "bar" {
			bars = append(bars, mk)
		}
	}
	if len(bars) != 2 {
		t.Fatalf("任务条数=%d", len(bars))
	}
	if bars[1].x < bars[0].x+bars[0].w-1e-2 {
		t.Fatalf("乙应在甲结束处启动：甲=[%v,%v] 乙.x=%v", bars[0].x, bars[0].x+bars[0].w, bars[1].x)
	}
	l := g.Layout(testStyle(), 640)
	if l.Width <= 0 || l.Height <= 0 {
		t.Fatalf("尺寸为空：%vx%v", l.Width, l.Height)
	}
}

func TestGanttRejectsInvalidDateInsteadOfUsingItAsTaskID(t *testing.T) {
	for _, id := range []string{"2026-13-02", "2026-02-30"} {
		src := "gantt\ndateFormat YYYY-MM-DD\nsection S\nA :a1, 2026-01-01, 5d\nB :" + id + ", 3d"
		if _, err := Parse(src); err == nil {
			t.Fatalf("日期样式的无效开始日期 %q 应报错", id)
		}
	}
	if _, err := Parse("gantt\ndateFormat DD/MM/YYYY\nsection S\nA :a1, 12/01/2026, 5d\nB :31/02/2026, 3d"); err == nil {
		t.Fatal("非默认格式里的无效日历日期应报错")
	}
	// 普通简写任务 ID 仍可用于从前一任务结束处接续。
	if _, err := Parse("gantt\ndateFormat YYYY-MM-DD\nsection S\nA :a1, 2026-01-01, 5d\nB :b1, 3d"); err != nil {
		t.Fatalf("合法任务 ID 应保留：%v", err)
	}
}

// 不同状态标记（done / active / crit）的任务条要画出不同配色。
func TestGanttStatusColors(t *testing.T) {
	plain := svgOf(t, "gantt\ndateFormat YYYY-MM-DD\nsection S\nA :a1, 2024-01-01, 5d")
	crit := svgOf(t, "gantt\ndateFormat YYYY-MM-DD\nsection S\nA :crit, a1, 2024-01-01, 5d")
	if plain == crit {
		t.Fatalf("crit 关键任务与普通任务画出的结果相同")
	}
}

// 没有日期格式或非法依赖、时长的甘特图要拒绝，不能猜一个默认值排出来。
func TestGanttRejectsMissingDate(t *testing.T) {
	for _, src := range []string{
		"gantt\ntitle 只有标题",
		"gantt\ndateFormat YYYY-MM-DD\n任务 :done, 2024-01-01, 不是时长",
		"gantt\nsection S\nA :a1",
		"gantt\ndateFormat YYYY-MM-DD\nA :a1, after nosuch, 3d",
		"gantt\ndateFormat YYYY-MM-DD\nA :a1, 2024-01-10, 2024-01-01",
		"gantt\ndateFormat YYYY-MM-DD\nA :a1, 2024-01-01, 100001d",
	} {
		if g, err := Parse(src); err == nil {
			t.Fatalf("%q 应返回错误，得到 %+v", src, g)
		}
	}
}
