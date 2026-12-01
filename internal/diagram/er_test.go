package diagram

import "testing"

// ER 图的语法覆盖面：四种基数组合、属性表与键标记。
func TestERSyntax(t *testing.T) {
	checkSyntax(t, []syntaxCase{
		{name: "一对多", kind: KindER, nodes: 2, edges: 1, src: "erDiagram\nCUSTOMER ||--o{ ORDER : places"},
		{name: "一对一", kind: KindER, nodes: 2, edges: 1, src: "erDiagram\nA ||--|| B : x"},
		{name: "零多对多", kind: KindER, nodes: 2, edges: 1, src: "erDiagram\nA }o--o{ B : x"},
		{name: "属性与键", kind: KindER, nodes: 1, edges: 0, src: "erDiagram\nC {\n  string name PK\n  int age\n  string ref FK\n}"},
		{name: "属性注释", kind: KindER, nodes: 1, edges: 0, src: "erDiagram\nC {\n  string name PK \"主键\"\n}"},
		{name: "自引用", kind: KindER, nodes: 1, edges: 1, src: "erDiagram\nA ||--o{ A : 上级"},
		{name: "中文标识", kind: KindER, nodes: 2, edges: 1, src: "erDiagram\n读者 ||--o{ 借阅 : 产生"},
		{name: "属性表加关系", kind: KindER, nodes: 2, edges: 1, src: "erDiagram\n读者 ||--o{ 借阅 : 产生\n借阅 {\n  string 编号 PK\n  date 日期\n}"},
		{name: "虚线非识别关系", kind: KindER, nodes: 2, edges: 1, src: "erDiagram\nA ||..o{ B : 可选"},
	})
}

// 基数写法要按原样保留，绘制时才能两头画对。
func TestERCardinalityIsKept(t *testing.T) {
	for _, item := range []struct {
		src, relation, from, to string
		line                    LineStyle
	}{
		{"erDiagram\nA ||--o{ B : x", "||--o{", "A", "B", LineSolid},
		{"erDiagram\nA ||--|| B : x", "||--||", "A", "B", LineSolid},
		{"erDiagram\nA }o--o{ B : x", "}o--o{", "A", "B", LineSolid},
		{"erDiagram\nA |o--|{ B : x", "|o--|{", "A", "B", LineSolid},
		{"erDiagram\nA o|--|{ B : x", "o|--|{", "A", "B", LineSolid},
		{"erDiagram\nA }|..o{ B : x", "}|..o{", "A", "B", LineDotted},
	} {
		g := mustParse(t, item.src)
		if len(g.Edges) != 1 {
			t.Fatalf("%q：连线数=%d", item.src, len(g.Edges))
		}
		e := g.Edges[0]
		if e.Relation != item.relation || e.From != item.from || e.To != item.to || e.Line != item.line {
			t.Fatalf("%q 解析为 %+v", item.src, *e)
		}
	}
}

// 实体属性表的每一行都要画出来，键标记与注释紧随其后。
func TestERAttributesAreDrawn(t *testing.T) {
	svg := svgOf(t, "erDiagram\n借阅 {\n  string 编号 PK \"主键\"\n  date 日期\n}\n读者 ||--o{ 借阅 : 产生")
	// 属性表按类型、名称、键、注释四栏分别排字。
	requireTexts(t, svg, "借阅", "string", "编号", "PK", "主键", "date", "日期", "读者", "产生")
}

// 关系标签要画在连线上，不能变成实体。
func TestEREdgeLabelIsNotAnEntity(t *testing.T) {
	g := mustParse(t, "erDiagram\nA ||--o{ B : 产生")
	if len(g.Nodes) != 2 {
		ids := make([]string, 0, len(g.Nodes))
		for _, n := range g.Nodes {
			ids = append(ids, n.ID)
		}
		t.Fatalf("标签被当成了实体：%v", ids)
	}
	if g.Edges[0].Label != "产生" {
		t.Fatalf("连线标签=%q", g.Edges[0].Label)
	}
}

// 非识别关系（..）要画成虚线，而识别关系（--）是实线。
func TestERDottedLineDrawsDashed(t *testing.T) {
	solid := svgOf(t, "erDiagram\nA ||--o{ B : 必须")
	dotted := svgOf(t, "erDiagram\nA ||..o{ B : 可选")
	if countOf(solid, "stroke-dasharray=") != 0 {
		t.Fatalf("实线关系不应出现虚线属性")
	}
	if countOf(dotted, "stroke-dasharray=") == 0 {
		t.Fatalf("非识别关系应画成虚线")
	}
}
