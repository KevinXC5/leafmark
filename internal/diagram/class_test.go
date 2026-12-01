package diagram

import "testing"

// 类图的语法覆盖面：六种关系、成员栏、注解与泛型。
func TestClassSyntax(t *testing.T) {
	checkSyntax(t, []syntaxCase{
		{name: "继承", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nA <|-- B"},
		{name: "组合", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nA *-- B"},
		{name: "聚合", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nA o-- B"},
		{name: "依赖", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nA ..> B"},
		{name: "关联", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nA --> B"},
		{name: "实现关系", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nA ..|> B"},
		{name: "反向实现关系", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nA <|.. B"},
		{name: "实现关系带标签", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nIShape ..|> Circle : 实现"},
		{name: "成员栏", kind: KindClass, nodes: 1, edges: 0, src: "classDiagram\nclass 动物 {\n  +int 年龄\n  +叫()\n  -隐藏\n  #保护\n  ~包内\n}"},
		{name: "独立注解", kind: KindClass, nodes: 1, edges: 0, src: "classDiagram\n<<interface>> Shape"},
		{name: "注解加关系", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\n<<interface>> Shape\nShape <|.. Circle"},
		{name: "关系标签", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nA --> B : 使用"},
		{name: "泛型", kind: KindClass, nodes: 1, edges: 0, src: "classDiagram\nclass Box~T~ {\n  +T value\n}"},
		{name: "direction", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\ndirection LR\nA --> B"},
		{name: "单行补充成员", kind: KindClass, nodes: 1, edges: 0, src: "classDiagram\nclass A\nA : +run()"},
		{name: "多重性标签", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\nA \"1\" --> \"许多\" B : 拥有"},
		{name: "中文类名", kind: KindClass, nodes: 2, edges: 1, src: "classDiagram\n猫 --|> 动物 : 是"},
		{name: "interface 块", kind: KindClass, nodes: 1, edges: 0, src: "classDiagram\ninterface IShape {\n  +draw()\n}"},
		{name: "行内注解", kind: KindClass, nodes: 1, edges: 0, src: "classDiagram\nclass IShape <<interface>> {\n  +draw()\n}"},
		{name: "类显示名", kind: KindClass, nodes: 1, edges: 0, src: "classDiagram\nclass A[自定义类名]"},
	})
}

// 每种类关系都要留下来源写法，绘制时才能画成对应的箭头与线型。
func TestClassRelationKinds(t *testing.T) {
	for _, item := range []struct {
		op, relation, from, to string
		head                   Arrow
		line                   LineStyle
	}{
		{"<|--", "<|--", "B", "A", ArrowTriangle, LineSolid},
		{"--|>", "--|>", "A", "B", ArrowTriangle, LineSolid},
		{"<|..", "<|..", "B", "A", ArrowTriangle, LineDotted},
		{"..|>", "..|>", "A", "B", ArrowTriangle, LineDotted},
		{"*--", "*--", "B", "A", ArrowDiamondFilled, LineSolid},
		{"--*", "--*", "A", "B", ArrowDiamondFilled, LineSolid},
		{"o--", "o--", "B", "A", ArrowDiamond, LineSolid},
		{"--o", "--o", "A", "B", ArrowDiamond, LineSolid},
		{"<..", "<..", "B", "A", ArrowOpen, LineDotted},
		{"..>", "..>", "A", "B", ArrowOpen, LineDotted},
		{"<--", "<--", "B", "A", ArrowOpen, LineSolid},
		{"-->", "-->", "A", "B", ArrowOpen, LineSolid},
		{"..", "..", "A", "B", ArrowNone, LineDotted},
		{"--", "--", "A", "B", ArrowNone, LineSolid},
	} {
		g := mustParse(t, "classDiagram\nA "+item.op+" B")
		if len(g.Edges) != 1 {
			t.Fatalf("%s：连线数=%d", item.op, len(g.Edges))
		}
		e := g.Edges[0]
		if e.Relation != item.relation || e.From != item.from || e.To != item.to || e.Head != item.head || e.Line != item.line {
			t.Fatalf("%s 解析为 %+v", item.op, *e)
		}
	}
}

// 成员栏的每一行都要画出来，包括可见性符号。
func TestClassMembersAreDrawn(t *testing.T) {
	svg := svgOf(t, "classDiagram\nclass 动物 {\n  +int 年龄\n  +叫()\n  -隐藏\n}")
	requireTexts(t, svg, "动物", "+int 年龄", "+叫()", "-隐藏")
}

// 注解与多重性标签都要画到图上。
func TestClassStereotypeAndCardinalityDrawn(t *testing.T) {
	svg := svgOf(t, "classDiagram\ninterface IShape {\n  +draw()\n}\nA \"1\" --> \"许多\" B : 拥有")
	requireTexts(t, svg, "&lt;&lt;interface&gt;&gt;", "IShape", "+draw()", "1", "许多", "拥有")
}

// 关系标签要画在连线上，而不是变成一个新节点。
func TestClassEdgeLabelIsNotANode(t *testing.T) {
	g := mustParse(t, "classDiagram\nA <|-- B : 继承")
	if len(g.Nodes) != 2 {
		ids := make([]string, 0, len(g.Nodes))
		for _, n := range g.Nodes {
			ids = append(ids, n.ID)
		}
		t.Fatalf("标签被当成了节点：%v", ids)
	}
	if g.Edges[0].Label != "继承" {
		t.Fatalf("连线标签=%q", g.Edges[0].Label)
	}
	requireTexts(t, mustParse(t, "classDiagram\nA <|-- B : 继承").Layout(testStyle(), 640).SVG(), "继承")
}
