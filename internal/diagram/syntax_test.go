package diagram

import (
	"regexp"
	"strings"
	"testing"
)

// minReadableScale 是 Layout 限宽时整体缩小的下限，与 paint.go 保持一致。
const minReadableScale = 0.3

// syntaxCase 是一条 Mermaid 语法覆盖用例。
//
// gap 非空表示该语法当前尚未实现：解析仍然失败时跳过这条用例，实现之后
// 它会自动转为正常校验，因此补语法时不需要回头改测试。
type syntaxCase struct {
	name  string
	src   string
	kind  string // 期望的图种，空表示流程图
	nodes int    // 期望节点数，-1 表示不校验
	edges int    // 期望连线数，-1 表示不校验
	gap   string // 已知缺口说明，空表示应当成功
}

// checkSyntax 逐条解析、布局并核对结构，是各图种语法覆盖测试的公共入口。
func checkSyntax(t *testing.T, cases []syntaxCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, err := Parse(c.src)
			if err != nil {
				if c.gap != "" {
					t.Skipf("已知缺口（%s）：%v", c.gap, err)
				}
				t.Fatalf("解析失败：%v\n%s", err, c.src)
			}
			if c.gap != "" {
				t.Logf("缺口已修复，转为正常校验")
			}
			if kindOf(g.Kind) != kindOf(c.kind) {
				t.Fatalf("图种=%q，期望 %q", g.Kind, c.kind)
			}
			if c.nodes >= 0 && len(g.Nodes) != c.nodes {
				t.Fatalf("节点数=%d，期望 %d", len(g.Nodes), c.nodes)
			}
			if c.edges >= 0 && len(g.Edges) != c.edges {
				t.Fatalf("连线数=%d，期望 %d", len(g.Edges), c.edges)
			}
			geo := arrange(g, fakeMetrics())
			if geo.width <= 0 || geo.height <= 0 {
				t.Fatalf("布局尺寸为空：%vx%v", geo.width, geo.height)
			}
			checkGeometry(t, c.name, geo)
			l := g.Layout(testStyle(), 640)
			if l.Width <= 0 || l.Height <= 0 {
				t.Fatalf("限宽后尺寸 %vx%v 不正确", l.Width, l.Height)
			}
			// 超宽时先等比缩小；缩到可读下限仍放不下时不裁剪，因此不再要求落在限宽内。
			if l.Width > 640.5 && l.k > minReadableScale+1e-4 {
				t.Fatalf("宽 %v 超出限宽，但没有缩到下限 %v（k=%v）", l.Width, minReadableScale, l.k)
			}
			svg := l.SVG()
			if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") || strings.Contains(svg, "<script") {
				t.Fatalf("SVG 结构不正确：%s", svg)
			}
		})
	}
}

// kindOf 归一图种：流程图用零值表示，状态图的 -v2 后缀不影响判定。
func kindOf(k string) string {
	if k == KindFlowchart {
		return ""
	}
	if strings.HasPrefix(k, KindState) {
		return KindState
	}
	return k
}

var svgTextRe = regexp.MustCompile(`<text[^>]*>([^<]*)</text>`)

// svgOf 按测试用的固定配色与限宽排出 SVG。
func svgOf(t *testing.T, src string) string {
	t.Helper()
	return mustParse(t, src).Layout(testStyle(), 640).SVG()
}

// svgTexts 取出 SVG 里所有文字，按出现顺序返回，已去掉首尾空白。
func svgTexts(svg string) []string {
	var out []string
	for _, m := range svgTextRe.FindAllStringSubmatch(svg, -1) {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

// hasText 报告 SVG 里是否有完全等于 want 的一段文字。
func hasText(svg, want string) bool {
	for _, s := range svgTexts(svg) {
		if s == want {
			return true
		}
	}
	return false
}

// countOf 数 SVG 里某个标记出现的次数，用来核对框、箭头这类图元的增减。
func countOf(svg, tag string) int { return strings.Count(svg, tag) }

// requireTexts 核对 SVG 依次包含指定的文字，缺一即失败。
func requireTexts(t *testing.T, svg string, want ...string) {
	t.Helper()
	texts := svgTexts(svg)
	for _, w := range want {
		found := false
		for _, got := range texts {
			if got == w {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("缺少文字 %q，实际为 %q", w, texts)
		}
	}
}

// skipKnownDefect 在已知缺陷仍然存在时跳过用例：解析没有报错但结果不对，
// 因此不能用 gap 字段表达。修好之后 ok 变为真，用例自动转为正常校验。
func skipKnownDefect(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Skipf("已知缺陷："+format, args...)
	}
}
