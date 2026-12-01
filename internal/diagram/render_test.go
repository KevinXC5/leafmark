package diagram

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 空指针、零节点图与零值 Style 都不应 panic，且能给出稳定输出。
func TestRenderNilEmptyAndDefaultStyle(t *testing.T) {
	var nilLayout *Layout
	if got := nilLayout.SVG(); got != "" {
		t.Fatalf("nil Layout.SVG()=%q，期望空字符串", got)
	}
	var nilGraph *Graph
	if got := nilGraph.SVG(Style{}, 0); got != "" {
		t.Fatalf("nil Graph.SVG()=%q，期望空字符串", got)
	}

	empty := mustParse(t, "graph TD\n%% 仅有注释")
	svg := empty.SVG(Style{}, 0)
	if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("空图 SVG 结构不正确：%s", svg)
	}

	g := mustParse(t, "graph LR\nA --> B")
	if got := g.SVG(Style{}, 0); !strings.Contains(got, "#47423c") {
		t.Fatalf("零值 Style 未应用默认文字配色：%s", got)
	}
}

// SVG 输出应包含 title、非 400 字重、半透明透明度以及安全的字符转义。
func TestSVGMetadataOpacityAndEscaping(t *testing.T) {
	g := mustParse(t, "sequenceDiagram\ntitle 安全 <标题> & \"演示\"\nA->>B: <tag> & \x07控制符")
	st := testStyle()
	st.Font.Weight = 500
	st.NodeFill = ui.RGBA(255, 0, 0, .5)
	svg := g.Layout(st, 640).SVG()

	if !strings.Contains(svg, "<title>安全 &lt;标题&gt; &amp; &#34;演示&#34;</title>") {
		t.Fatalf("SVG 缺少或未正确转义 <title>：%s", svg)
	}
	if !strings.Contains(svg, `font-weight="500"`) {
		t.Fatalf("SVG 未输出非 400 的 font-weight：%s", svg)
	}
	if !strings.Contains(svg, `fill-opacity="`) {
		t.Fatalf("半透明颜色未输出 fill-opacity：%s", svg)
	}
	if strings.ContainsRune(svg, '\x07') || strings.Contains(svg, "<tag>") {
		t.Fatalf("SVG 未清理控制字符或未转义尖括号：%s", svg)
	}
}

// HitTest 在空白处与无链接节点上必须返回 false。
func TestHitTestBoundaries(t *testing.T) {
	g := mustParse(t, "graph TD\nA --> B\nclick A \"https://example.com/a\"")
	l := g.Layout(testStyle(), 0)
	if h, ok := l.HitTest(-10, -10); ok {
		t.Fatalf("画布外不应命中：%+v", h)
	}
	if h, ok := l.HitTest(l.geo.nodes[1].x, l.geo.nodes[1].y); ok {
		t.Fatalf("无链接节点 B 不应命中：%+v", h)
	}
}
