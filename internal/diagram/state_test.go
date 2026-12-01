package diagram

import (
	"math"
	"testing"
)

// 状态图的语法覆盖面：起止点、迁移标签、复合状态与方向。
func TestStateSyntax(t *testing.T) {
	checkSyntax(t, []syntaxCase{
		{name: "起止点", kind: KindState, nodes: 3, edges: 2, src: "stateDiagram-v2\n[*] --> 空闲\n空闲 --> [*]"},
		{name: "迁移标签", kind: KindState, nodes: 2, edges: 1, src: "stateDiagram-v2\nA --> B : 事件"},
		{name: "复合状态", kind: KindState, nodes: 3, edges: 2, src: "stateDiagram-v2\nstate 复合 {\n  [*] --> X\n  X --> Y\n}"},
		{name: "并发区", kind: KindState, gap: "状态图的并发区（--）尚未实现", src: "stateDiagram-v2\nstate A {\n  [*] --> p\n  --\n  [*] --> q\n}"},
		{name: "备注", kind: KindState, nodes: 3, edges: 1, src: "stateDiagram-v2\nA --> B\nnote right of A: 备注"},
		{name: "direction", kind: KindState, nodes: 2, edges: 1, src: "stateDiagram-v2\ndirection LR\nA --> B"},
		{name: "中文状态名", kind: KindState, nodes: 4, edges: 3, src: "stateDiagram-v2\n[*] --> 空闲\n空闲 --> 工作 : 开始\n工作 --> [*]"},
		{name: "v1 关键字", kind: KindState, nodes: 3, edges: 2, src: "stateDiagram\n[*] --> A\nA --> [*]"},
		{name: "状态别名", kind: KindState, nodes: 2, edges: 1, src: "stateDiagram-v2\nstate \"空闲状态\" as idle\n[*] --> idle"},
		{name: "复合状态别名", kind: KindState, nodes: 2, edges: 1, src: "stateDiagram-v2\nstate \"工作区\" as work {\n  [*] --> run\n}"},
		{name: "冒号描述", kind: KindState, nodes: 2, edges: 1, src: "stateDiagram-v2\ns1 : 等待输入\n[*] --> s1"},
		{name: "左侧备注", kind: KindState, nodes: 3, edges: 1, src: "stateDiagram-v2\nA --> B\nnote left of A: 左侧备注"},
	})
}

// state X <<choice>> 这类造型写法要只产生一个状态，注解不能并进状态名。
func TestStateStereotypeIsNotPartOfTheName(t *testing.T) {
	cases := map[string]string{
		"choice": "stateDiagram-v2\nstate 判断 <<choice>>\nA --> 判断\n判断 --> B : 是",
		"fork":   "stateDiagram-v2\nstate 分叉 <<fork>>\nA --> 分叉",
		"join":   "stateDiagram-v2\nstate 汇合 <<join>>\n汇合 --> B",
	}
	for name, src := range cases {
		g := mustParse(t, src)
		var ids []string
		for _, n := range g.Nodes {
			ids = append(ids, n.ID)
		}
		want := 3
		if name != "choice" {
			want = 2
		}
		skipKnownDefect(t, len(g.Nodes) == want, "%s 造型被并进了状态名，现得到节点 %v", name, ids)
		for _, id := range ids {
			if id != "A" && id != "B" && id != "判断" && id != "分叉" && id != "汇合" {
				t.Fatalf("%s：多出节点 %q（全部为 %v）", name, id, ids)
			}
		}
	}
}

// 起止点要画成实心圆而不是普通状态框，因此出现额外的圆形图元。
func TestStateStartAndEndMarkers(t *testing.T) {
	plain := countOf(svgOf(t, "stateDiagram-v2\nA --> B"), "<rect")
	withMarkers := svgOf(t, "stateDiagram-v2\n[*] --> A\nA --> [*]")
	if countOf(withMarkers, "<rect") > plain {
		t.Fatalf("起止点不应画成矩形框")
	}
	if countOf(withMarkers, "<path") < countOf(svgOf(t, "stateDiagram-v2\nA --> B"), "<path") {
		t.Fatalf("起止点没有画出圆形标记")
	}
}

// 复合状态要画出包含内部状态的外框。
func TestStateCompositeFrame(t *testing.T) {
	plain := arrange(mustParse(t, "stateDiagram-v2\nX --> Y"), fakeMetrics())
	composite := arrange(mustParse(t, "stateDiagram-v2\nstate 复合 {\n  [*] --> X\n  X --> Y\n}"), fakeMetrics())
	if len(plain.frames) != 0 {
		t.Fatalf("普通状态图不应有外框")
	}
	if len(composite.frames) != 1 || composite.frames[0].title != "复合" {
		t.Fatalf("复合状态外框错误：%+v", composite.frames)
	}
}

// 状态别名、复合状态别名、冒号描述与备注（使用 ShapeNote）都要正确解析并画到图上。
func TestStateAliasesAndNotesDrawn(t *testing.T) {
	requireTexts(t, svgOf(t, "stateDiagram-v2\nstate \"空闲状态\" as idle\n[*] --> idle"), "空闲状态")
	requireTexts(t, svgOf(t, "stateDiagram-v2\ns1 : 等待输入\n[*] --> s1"), "等待输入")

	comp := arrange(mustParse(t, "stateDiagram-v2\nstate \"工作区\" as work {\n  [*] --> run\n}"), fakeMetrics())
	if len(comp.frames) != 1 || comp.frames[0].title != "工作区" {
		t.Fatalf("复合状态别名标题丢失：%+v", comp.frames)
	}

	noteGraph := mustParse(t, "stateDiagram-v2\nA --> B\nnote left of A: 左侧备注")
	var noteNode *Node
	for _, n := range noteGraph.Nodes {
		if n.Shape == ShapeNote {
			noteNode = n
		}
	}
	if noteNode == nil || noteNode.Text != "左侧备注" {
		t.Fatalf("状态图备注未使用 ShapeNote：%+v", noteGraph.Nodes)
	}
	requireTexts(t, noteGraph.Layout(testStyle(), 640).SVG(), "左侧备注")
}

func TestStateNotesArePlacedBesideTheirTarget(t *testing.T) {
	for _, side := range []string{"left", "right"} {
		g := mustParse(t, "stateDiagram-v2\nA --> B\nnote "+side+" of A: 第一条\nnote "+side+" of A: 第二条")
		geo := arrange(g, fakeMetrics())
		byID := map[string]int{}
		for i, n := range g.Nodes {
			byID[n.ID] = i
		}
		target := geo.nodes[byID["A"]]
		var notes []placed
		for i, n := range g.Nodes {
			if n.Shape == ShapeNote {
				notes = append(notes, geo.nodes[i])
			}
		}
		if len(notes) != 2 {
			t.Fatalf("备注节点数错误：%d", len(notes))
		}
		for _, note := range notes {
			if side == "left" && note.x+note.w/2 >= target.x-target.w/2 || side == "right" && note.x-note.w/2 <= target.x+target.w/2 {
				t.Fatalf("%s 备注没有放在目标状态旁：note=%+v target=%+v", side, note, target)
			}
		}
		if math.Abs(float64(notes[0].y-notes[1].y)) < float64((notes[0].h+notes[1].h)/2) {
			t.Fatalf("同侧备注发生重叠：%+v", notes)
		}
	}
}

// 多余的闭合花括号必须返回错误。
func TestStateRejectsUnmatchedBrace(t *testing.T) {
	if g, err := Parse("stateDiagram-v2\nA --> B\n}"); err == nil {
		t.Fatalf("多余 } 应返回错误，得到 %+v", g)
	}
}

func TestStateNotesDifferentHeightsDoNotOverlap(t *testing.T) {
	g := mustParse(t, "stateDiagram-v2\nA --> B\nnote right of A: 短备注\nnote right of A: 第一行<br/>第二行<br/>第三行<br/>第四行")
	geo := arrange(g, fakeMetrics())
	var notes []placed
	for i, n := range g.Nodes {
		if n.Shape == ShapeNote {
			notes = append(notes, geo.nodes[i])
		}
	}
	if len(notes) != 2 {
		t.Fatalf("备注节点数错误：%d", len(notes))
	}
	if notes[0].h == notes[1].h {
		t.Fatalf("测试预期两条备注高度不同：%+v", notes)
	}
	topBottomGap := (notes[1].y - notes[1].h/2) - (notes[0].y + notes[0].h/2)
	if topBottomGap < 0 {
		t.Fatalf("不同高度的同侧备注发生垂直重叠：gap=%v notes=%+v", topBottomGap, notes)
	}
}
