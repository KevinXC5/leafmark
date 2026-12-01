package diagram

import "testing"

// 时序图的语法覆盖面：参与者声明、各种箭头、分片、备注与激活。
func TestSequenceSyntax(t *testing.T) {
	checkSyntax(t, []syntaxCase{
		{name: "基础箭头", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nAlice->>Bob: 你好\nBob-->>Alice: 收到"},
		{name: "实线与虚线箭头", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nA->B: x\nA-->>B: y"},
		{name: "开口与叉号箭头", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nA-)B: z\nA--)B: w\nA-xB: p\nA--xB: q"},
		{name: "自消息", kind: KindSequence, nodes: 1, edges: 0, src: "sequenceDiagram\nA->>A: 自处理"},
		{name: "alt 与 else", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nA->>B: x\nalt 成功\nB->>A: ok\nelse 失败\nB->>A: err\nend"},
		{name: "loop", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nloop 每秒\nA->>B: ping\nend"},
		{name: "opt", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nopt 可选\nA->>B: y\nend"},
		{name: "par 与 and", kind: KindSequence, nodes: 3, edges: 0, src: "sequenceDiagram\npar 并行\nA->>B: x\nand 另一路\nA->>C: y\nend"},
		{name: "break", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nbreak 中断\nA->>B: x\nend"},
		{name: "critical", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\ncritical 关键\nA->>B: x\nend"},
		{name: "rect 底色", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nrect rgb(200,220,255)\nA->>B: x\nend"},
		{name: "Note over 跨两方", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nA->>B: x\nNote over A,B: 跨两方"},
		{name: "Note right of", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nA->>B: x\nNote right of B: 右侧"},
		{name: "activate 与 deactivate", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nactivate A\nA->>B: x\ndeactivate A"},
		{name: "箭头上的简写激活", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nA->>+B: x\nB->>-A: y"},
		{name: "autonumber", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nautonumber\nA->>B: x\nB->>A: y"},
		{name: "participant 与 actor 别名", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nparticipant A as 客户端\nactor U as 用户\nU->>A: 点击"},
		{name: "title", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\ntitle 问候\nA->>B: x"},
		{name: "Note left of", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nA->>B: x\nNote left of A: 左侧"},
		{name: "多行备注", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nA->>B: x\nnote right of B: 第一行<br/>第二行"},
		{name: "critical 与 option", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\ncritical 关键\nA->>B: x\noption 超时\nB->>A: 重试\nend"},
		{name: "未关闭的激活", kind: KindSequence, nodes: 2, edges: 0, src: "sequenceDiagram\nactivate A\nA->>B: x"},
		{name: "box 参与者分组", kind: KindSequence, gap: "参与者分组框尚未实现", src: "sequenceDiagram\nbox 分组\nparticipant A\nend\nA->>B: x"},
	})
}

// 分片、备注与激活都要真的画出额外的框，而不只是解析掉关键字。
func TestSequenceDrawsFragments(t *testing.T) {
	plain := svgOf(t, "sequenceDiagram\nA->>B: x")
	base := countOf(plain, "<rect")
	for _, item := range []struct {
		name, src string
		texts     []string
	}{
		// 分片标题把关键字和标签排在同一行，else 分支只排标签。
		{"alt", "sequenceDiagram\nA->>B: x\nalt 成功\nB->>A: ok\nelse 失败\nB->>A: err\nend", []string{"alt 成功", "失败"}},
		{"loop", "sequenceDiagram\nloop 每秒\nA->>B: ping\nend", []string{"loop 每秒"}},
		{"opt", "sequenceDiagram\nopt 可选\nA->>B: y\nend", []string{"opt 可选"}},
		{"break", "sequenceDiagram\nbreak 中断\nA->>B: x\nend", []string{"break 中断"}},
		{"critical", "sequenceDiagram\ncritical 关键\nA->>B: x\nend", []string{"critical 关键"}},
		{"critical-option", "sequenceDiagram\ncritical 关键\nA->>B: x\noption 超时\nB->>A: y\nend", []string{"critical 关键", "超时"}},
		{"par-and", "sequenceDiagram\npar 一路\nA->>B: x\nand 二路\nA->>C: y\nend", []string{"par 一路", "二路"}},
		{"rect", "sequenceDiagram\nrect rgb(200,220,255)\nA->>B: x\nend", []string{"rect rgb(200,220,255)"}},
	} {
		svg := svgOf(t, item.src)
		if n := countOf(svg, "<rect"); n <= base {
			t.Fatalf("%s：没有画出分片框，矩形数 %d 未超过基础 %d", item.name, n, base)
		}
		requireTexts(t, svg, item.texts...)
	}
}

// 备注与激活条各占一个矩形，且文字要出现在图上。
func TestSequenceNotesAndActivations(t *testing.T) {
	base := countOf(svgOf(t, "sequenceDiagram\nA->>B: x"), "<rect")
	for _, item := range []struct{ name, src, text string }{
		{"右侧备注", "sequenceDiagram\nA->>B: x\nNote right of B: 右侧备注", "右侧备注"},
		{"左侧备注", "sequenceDiagram\nA->>B: x\nNote left of A: 左侧备注", "左侧备注"},
	} {
		note := svgOf(t, item.src)
		if countOf(note, "<rect") <= base {
			t.Fatalf("%s 没有画出外框", item.name)
		}
		requireTexts(t, note, item.text)
	}

	for _, src := range []string{
		"sequenceDiagram\nactivate A\nA->>B: x\ndeactivate A",
		"sequenceDiagram\nA->>+B: x\nB->>-A: y",
		"sequenceDiagram\nactivate A\nA->>B: x",
	} {
		act := svgOf(t, src)
		if countOf(act, "<rect") <= base {
			t.Fatalf("%q 激活条没有画出来", src)
		}
	}
}

// autonumber 要在每条消息前加序号。
func TestSequenceAutonumber(t *testing.T) {
	svg := svgOf(t, "sequenceDiagram\nautonumber\nA->>B: x\nB->>A: y")
	// 序号和消息文字排在同一段。
	requireTexts(t, svg, "1. x", "2. y")
}

// 每种箭头都要画成对应的形状。Mermaid 的约定是：
// -->> 实心箭头、-->> 虚线实心箭头、-) 开口箭头、--) 虚线开口箭头、-x 叉号。
func TestSequenceArrowShapes(t *testing.T) {
	svg := func(a string) string { return svgOf(t, "sequenceDiagram\nA"+a+"B: 消息") }

	// 虚线箭头与实线箭头必须不同。
	for _, pair := range [][2]string{
		{"->", "-->"}, {"->>", "-->>"}, {"-)", "--)"}, {"-x", "--x"},
	} {
		if svg(pair[0]) == svg(pair[1]) {
			t.Fatalf("%s 与 %s 画出的结果相同", pair[0], pair[1])
		}
	}
	// 实心箭头与开口箭头必须不同：Mermaid 把 >> 画成实心，把 ) 画成开口。
	for _, pair := range [][2]string{{"->>", "-)"}, {"-->>", "--)"}} {
		if svg(pair[0]) == svg(pair[1]) {
			t.Fatalf("%s 与 %s 画出的箭头相同", pair[0], pair[1])
		}
	}
	// 无箭头直线、实心箭头与叉号三者必须互不相同。
	for _, pair := range [][2]string{{"->", "->>"}, {"-->", "-->>"}, {"-x", "->"}, {"--x", "-->"}, {"-x", "->>"}, {"--x", "-->>"}} {
		if svg(pair[0]) == svg(pair[1]) {
			t.Fatalf("%s 与 %s 画出的结果相同", pair[0], pair[1])
		}
	}
}

// 右侧长备注撑宽画布时，标题应重新居中，已打开的分片框应随之拉宽。
func TestSequenceRightNoteRecenterTitleAndFrame(t *testing.T) {
	g := mustParse(t, "sequenceDiagram\ntitle 标题\nloop 重试\nA->>B: x\nNote right of B: 一段足够长用来撑宽画布的右侧备注文字\nend")
	geo := arrange(g, fakeMetrics())
	var titleX, frameW float32
	for _, mk := range geo.marks {
		if mk.kind == "text" && mk.text == "标题" {
			titleX = mk.x
		}
		if mk.kind == "frame" {
			frameW = mk.w
		}
	}
	if abs(titleX-geo.width/2) > 0.5 {
		t.Fatalf("标题未按最终宽度居中：titleX=%v width/2=%v", titleX, geo.width/2)
	}
	if abs(frameW-(geo.width-24)) > 0.5 {
		t.Fatalf("分片框未随画布拉宽：frameW=%v expect=%v", frameW, geo.width-24)
	}
}

// 非法或未闭合的时序图语法必须被拒绝。
func TestSequenceRejectsBadSyntax(t *testing.T) {
	for _, src := range []string{
		"sequenceDiagram\nautonumber extra",
		"sequenceDiagram\nelse 孤立",
		"sequenceDiagram\nend",
		"sequenceDiagram\nalt 未闭合\nA->>B: x",
	} {
		if g, err := Parse(src); err == nil {
			t.Fatalf("%q 应返回错误，得到 %+v", src, g)
		}
	}
}

// 长备注或跨多列的消息不应把所有无关相邻参与者的间距一起拉爆。
func TestSequenceNoteAndCrossSpanDoNotInflateAllGaps(t *testing.T) {
	base := arrange(mustParse(t, "sequenceDiagram\nA->>B: 短\nB->>C: 短\nC->>D: 短"), fakeMetrics())
	withNote := arrange(mustParse(t, "sequenceDiagram\nA->>B: 短\nB->>C: 短\nC->>D: 短\nNote over A: 这是一段非常非常长用来测试不会撑爆全部列间距的备注文字说明"), fakeMetrics())
	if withNote.width > base.width+1 {
		t.Fatalf("长备注撑宽了整张时序图：base=%v withNote=%v", base.width, withNote.width)
	}
	cross := arrange(mustParse(t, "sequenceDiagram\nA->>B: 短\nB->>C: 短\nC->>D: 短\nA->>D: 一条跨越四列的长消息标签内容"), fakeMetrics())
	if cross.width > base.width+1 {
		t.Fatalf("已有足够跨度的跨列消息不应额外撑宽列间距：base=%v cross=%v", base.width, cross.width)
	}
}
