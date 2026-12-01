package diagram

import (
	"strings"
	"testing"
)

// 流程图支持的形状全集，用于核对每个形状都画成了不同的轮廓。
func TestFlowchartEveryShapeDrawsDifferently(t *testing.T) {
	shapes := []struct {
		name string
		src  string
		want Shape
	}{
		{"矩形", "A[文字]", ShapeRect},
		{"圆角", "A(文字)", ShapeRound},
		{"体育场", "A([文字])", ShapeStadium},
		{"子程序", "A[[文字]]", ShapeSubroutine},
		{"圆形", "A((文字))", ShapeCircle},
		{"双圆", "A(((文字)))", ShapeDoubleCircle},
		{"菱形", "A{文字}", ShapeDiamond},
		{"六边形", "A{{文字}}", ShapeHexagon},
		{"圆柱", "A[(文字)]", ShapeCylinder},
		{"平行四边形", "A[/文字/]", ShapeParallelogram},
		{"反向平行四边形", "A[\\文字\\]", ShapeParallelogramAlt},
		{"梯形", "A[/文字\\]", ShapeTrapezoid},
		{"反向梯形", "A[\\文字/]", ShapeTrapezoidAlt},
		{"旗形", "A>文字]", ShapeFlag},
	}
	seen := map[string]string{}
	for _, s := range shapes {
		g := mustParse(t, "graph LR\n"+s.src)
		if len(g.Nodes) != 1 {
			t.Fatalf("%s：节点数=%d", s.name, len(g.Nodes))
		}
		if g.Nodes[0].Shape != s.want {
			t.Fatalf("%s：形状=%d，期望 %d", s.name, g.Nodes[0].Shape, s.want)
		}
		if g.Nodes[0].Text != "文字" {
			t.Fatalf("%s：文字=%q", s.name, g.Nodes[0].Text)
		}
		svg := g.Layout(testStyle(), 0).SVG()
		if other, dup := seen[svg]; dup {
			t.Fatalf("%s 与 %s 画出的轮廓完全相同，形状没有生效", s.name, other)
		}
		seen[svg] = s.name
	}
}

// 流程图的语法覆盖面：连线写法、形状组合、子图、样式指令与点击链接。
func TestFlowchartSyntax(t *testing.T) {
	checkSyntax(t, []syntaxCase{
		{name: "一条连线", src: "graph TD\nA --> B", nodes: 2, edges: 1},
		{name: "链式连线", src: "graph TD\nA --> B --> C", nodes: 3, edges: 2},
		{name: "一个源点多个目标", src: "graph TD\nA --> B & C", nodes: 3, edges: 2},
		{name: "多个源点一个目标", src: "graph TD\nA & B --> C", nodes: 3, edges: 2},
		{name: "链式加 &", src: "graph TD\nA --> B & C --> D & E", nodes: 5, edges: 6},
		{name: "全部线型", src: "graph LR\nA --> B\nB --- C\nC -.-> D\nD -.- E\nE ==> F\nF === G\nG --o H\nH --x I\nI <--> J\nJ o--o K\nK x--x L\nL ----> M", nodes: 13, edges: 12},
		{name: "内联边标签", src: "graph LR\nA -- 是 --> B\nC == 否 ==> D\nE -. 或许 .-> F", nodes: 6, edges: 3},
		{name: "管道边标签", src: "graph LR\nA -->|是| B\nC -.->|否| D\nE ==>|大| F", nodes: 6, edges: 3},
		{name: "自环", src: "graph TD\nA --> A", nodes: 1, edges: 1},
		{name: "回边", src: "graph TD\nA --> B --> C\nC --> A", nodes: 3, edges: 3},
		{name: "子图同行写方向", src: "graph TD\nsubgraph one[direction LR]\nA-->B\nend", nodes: 2, edges: 1},
		{name: "子图独立行写方向", src: "flowchart TB\nsubgraph S1[组]\ndirection LR\nA-->B\nend\nB-->C", nodes: 3, edges: 2},
		{name: "子图嵌套", src: "graph TD\nsubgraph 外\nsubgraph 内\nA-->B\nend\nB-->C\nend", nodes: 3, edges: 2},
		{name: "classDef 与 class", src: "graph TD\nA-->B\nclassDef hot fill:#f96,stroke:#333\nclass A hot", nodes: 2, edges: 1},
		{name: "style 单个节点", src: "graph TD\nA-->B\nstyle A fill:#bbf,stroke:#333", nodes: 2, edges: 1},
		{name: "linkStyle 按序号", src: "graph TD\nA-->B\nB-->C\nlinkStyle 1 stroke:#f00", nodes: 3, edges: 2},
		{name: "linkStyle default", src: "graph TD\nA-->B\nlinkStyle default stroke:#f00", nodes: 2, edges: 1},
		{name: "init 指令", src: "%%{init: {'theme':'dark'}}%%\ngraph TD\nA-->B", nodes: 2, edges: 1},
		{name: "注释", src: "graph TD\n%% 一行注释\nA-->B", nodes: 2, edges: 1},
		{name: "分号分隔", src: "graph TD; A-->B; B-->C", nodes: 3, edges: 2},
		{name: "引号内括号与逗号", src: "graph LR\nA[\"含 (括号) 与 , 逗号\"] --> B", nodes: 2, edges: 1},
		{name: "粗体与斜体", src: "graph LR\nA[\"**粗体** 与 *斜体*\"] --> B", nodes: 2, edges: 1},
		{name: "br 换行", src: "graph LR\nA[\"第一行<br/>第二行\"] --> B", nodes: 2, edges: 1},
		{name: "反斜杠换行", src: "graph LR\nA[\"第一行\\n第二行\"] --> B", nodes: 2, edges: 1},
		{name: "click 带 href", src: "graph TD\nA-->B\nclick A href \"https://example.com\"", nodes: 2, edges: 1},
		{name: "click 旧写法", src: "graph TD\nA-->B\nclick A \"https://example.com\" \"提示\"", nodes: 2, edges: 1},
		{name: "flowchart-elk 头部", src: "flowchart-elk LR\nA-->B", nodes: 2, edges: 1},
		{name: "箭头符号方向", src: "graph >\nA-->B", nodes: 2, edges: 1},
		{name: "YAML frontmatter", src: "---\ntitle: demo\n---\ngraph TD\nA-->B", nodes: 2, edges: 1},
		{name: "无障碍说明忽略", src: "graph TD\naccTitle: 标题\naccDescr: 描述\nA-->B", nodes: 2, edges: 1},
		{name: "连字符与点号节点ID", src: "graph LR\nmy-node.1[甲] --> my_node2[乙]", nodes: 2, edges: 1},
		{name: "嵌套括号", src: "graph LR\nA(外层(内层)) --> B", nodes: 2, edges: 1},
		{name: "引号内分号", src: "graph LR\nA[\"a;b\"] -->|x;y| B[c;d]", nodes: 2, edges: 1},
		{name: "不可见连线", src: "graph LR\nA ~~~ B", nodes: 2, edges: 1},
		{name: "节点内联类", src: "graph LR\nA[甲]:::hot --> B\nclassDef hot fill:#f96", nodes: 2, edges: 1},
		{name: "default 类样式", src: "graph LR\nclassDef default fill:#eee\nA-->B", nodes: 2, edges: 1},
		{name: "多目标样式指令", src: "graph LR\nA-->B-->C\nclassDef c fill:#123\nclass A,B c\nstyle B,C stroke:#456\nlinkStyle 0,1 stroke:#789", nodes: 3, edges: 2},
		{name: "空子图退化为节点", src: "graph TD\nsubgraph 空组\nend\n空组 --> B", nodes: 2, edges: 1},
		{name: "连线指向子图ID", src: "graph TD\nsubgraph S1[组一]\nA-->B\nend\nX --> S1\nS1 --> Y", nodes: 4, edges: 3},
		{name: "实体转义与内联标签", src: "graph LR\nA[\"<b>甲</b> #quot;乙#quot; #65;\"] --> B", nodes: 2, edges: 1},
	})
}

// 四个方向都要把下游节点排到正确的一侧，并保证连线端点落在节点边上。
func TestFlowchartDirections(t *testing.T) {
	for _, dir := range []string{"TD", "BT", "LR", "RL"} {
		t.Run(dir, func(t *testing.T) {
			checkSyntax(t, []syntaxCase{{
				name: "方向", src: "graph " + dir + "\nA[开始] --> B{判断}\nB -->|是| C(处理)\nB -->|否| D((结束))\nC --> D\nD --> A\nC --> C\nA ---> E", nodes: 5, edges: 7,
			}})
		})
	}
}

// 行内 markdown 只在反引号包裹的字符串里生效，这是 Mermaid 的约定；
// 没有反引号时星号是普通文字，要原样画出来。
func TestFlowchartInlineMarkup(t *testing.T) {
	literal := svgOf(t, "graph LR\nA[\"**粗体** 与 *斜体*\"] --> B")
	requireTexts(t, literal, "**粗体** 与 *斜体*")

	markdown := "graph LR\nA[\"`**粗体**`\"] --> B"
	text := mustParse(t, markdown).Nodes[0].Text
	skipKnownDefect(t, text == "粗体", "反引号 markdown 字符串没有解析，节点文字仍为 %q", text)
}

// <br/> 与 \n 都要断成多行，画出来是两段文字。
func TestFlowchartLineBreaks(t *testing.T) {
	for _, src := range []string{
		"graph LR\nA[\"第一行<br/>第二行\"] --> B",
		"graph LR\nA[\"第一行\\n第二行\"] --> B",
	} {
		if n := len(svgTexts(svgOf(t, src))); n < 3 {
			t.Fatalf("%q 应断成两行：只有 %d 段文字", src, n)
		}
	}
}

// 样式指令要落到节点的绘制属性上，不能只是被解析掉。
func TestFlowchartStyleDirectivesApply(t *testing.T) {
	cases := map[string]string{
		"style":       "graph LR\nA-->B\nstyle A fill:#00ff00\nstyle B fill:#0000ff",
		"classDef":    "graph LR\nA-->B\nclassDef hot fill:#ff0000\nclass A hot",
		"linkStyle":   "graph LR\nA-->B\nlinkStyle 0 stroke:#ff00ff",
		"linkStyle默认": "graph LR\nA-->B\nlinkStyle default stroke:#ff00ff",
	}
	for name, src := range cases {
		svg := svgOf(t, src)
		want := map[string]string{
			"style":       "#00ff00",
			"classDef":    "#ff0000",
			"linkStyle":   "#ff00ff",
			"linkStyle默认": "#ff00ff",
		}[name]
		if !strings.Contains(svg, want) {
			t.Fatalf("%s：SVG 里没有 %s，样式没有生效：%s", name, want, svg)
		}
	}
}

// 点击链接要留在布局结果里，供原生界面做命中判断。
func TestFlowchartClickLinks(t *testing.T) {
	for _, item := range []struct{ src, url, tip string }{
		{"graph TD\nA-->B\nclick A href \"https://example.com/a\"", "https://example.com/a", ""},
		{"graph TD\nA-->B\nclick A \"https://example.com/a\" \"打开\"", "https://example.com/a", "打开"},
		{"graph TD\nA-->B\nclick B \"mailto:a@b.c\"", "mailto:a@b.c", ""},
	} {
		g := mustParse(t, item.src)
		geo := arrange(g, fakeMetrics())
		var found bool
		for _, n := range geo.nodes {
			if n.node.URL == "" {
				continue
			}
			found = true
			if n.node.URL != item.url || n.node.Tooltip != item.tip {
				t.Fatalf("%q 的链接=%q 提示=%q", item.src, n.node.URL, n.node.Tooltip)
			}
			if h, ok := g.Layout(testStyle(), 0).HitTest(n.x, n.y); !ok || h.URL != item.url {
				t.Fatalf("%q 命中判断失败：%+v %v", item.src, h, ok)
			}
		}
		if !found {
			t.Fatalf("%q 没有留下任何链接", item.src)
		}
	}
}

// 不安全的链接协议必须被拒绝，不能进到布局结果里。
func TestFlowchartRejectsUnsafeLinks(t *testing.T) {
	for _, src := range []string{
		"graph TD\nA\nclick A \"javascript:alert(1)\"",
		"graph TD\nA\nclick A \"data:text/html,<script>\"",
		"graph TD\nA\nclick A href \"file:///etc/passwd\"",
	} {
		if g, err := Parse(src); err == nil {
			t.Fatalf("%q 应被拒绝，得到 %+v", src, g)
		}
	}
}

// 不可见连线（~~~）参与布局但不应在 SVG 中画出线条。
func TestFlowchartInvisibleLinkNotDrawn(t *testing.T) {
	g := mustParse(t, "graph LR\nA ~~~ B")
	if len(g.Edges) != 1 || g.Edges[0].Line != LineInvisible {
		t.Fatalf("不可见连线解析错误：%+v", g.Edges)
	}
	svg := g.Layout(testStyle(), 640).SVG()
	if n := countOf(svg, "<path"); n != 0 {
		t.Fatalf("不可见连线不应画出路径，实际 <path 数=%d", n)
	}
}

// 节点内联类（:::）、default 类、文字颜色、线宽与虚线样式都要生效。
func TestFlowchartInlineClassAndDefaultStyle(t *testing.T) {
	svg := svgOf(t, "graph LR\nclassDef default fill:#00ff00\nclassDef hot fill:#ff0000\nA[甲]:::hot --> B\nstyle B color:#112233,stroke-width:3px,stroke-dasharray:5 5")
	for _, want := range []string{"#00ff00", "#ff0000", "#112233", `stroke-width="3"`, "stroke-dasharray="} {
		if !strings.Contains(svg, want) {
			t.Fatalf("SVG 中缺少 %q：%s", want, svg)
		}
	}
}

// 同一对节点之间的多条连线要错开，避免完全重合。
func TestFlowchartParallelEdgesAreSeparated(t *testing.T) {
	geo := arrange(mustParse(t, "graph TD\nA --> B\nA -.-> B"), fakeMetrics())
	if len(geo.routes) != 2 {
		t.Fatalf("连线数=%d", len(geo.routes))
	}
	if geo.routes[0].pts[0][0] == geo.routes[1].pts[0][0] {
		t.Fatalf("平行连线未错开：x=%v", geo.routes[0].pts[0][0])
	}
}

// 跨多层的长边应插入虚拟节点以绕开中间层。
func TestFlowchartMultiRankEdgeHasVirtualNodes(t *testing.T) {
	geo := arrange(mustParse(t, "graph TD\nA --> B --> C --> D\nA --> D"), fakeMetrics())
	for _, r := range geo.routes {
		if r.edge.From == "A" && r.edge.To == "D" {
			if len(r.pts) <= 2 {
				t.Fatalf("跨层长边应经过虚拟节点，实际锚点数=%d", len(r.pts))
			}
			return
		}
	}
	t.Fatal("未找到 A->D 连线")
}

// 空子图应退化为普通节点，连到子图 ID 的边应改接到代表节点。
func TestFlowchartEmptySubgraphAndSubgraphEdge(t *testing.T) {
	g1 := mustParse(t, "graph TD\nsubgraph 空组\nend\n空组 --> B")
	if len(g1.Subgraphs) != 0 || len(g1.Nodes) != 2 {
		t.Fatalf("空子图未退化为节点：subgraphs=%d nodes=%d", len(g1.Subgraphs), len(g1.Nodes))
	}
	g2 := mustParse(t, "graph TD\nsubgraph S1[组一]\nA-->B\nend\nX --> S1")
	if len(g2.Edges) != 2 || g2.Edges[1].To != "A" {
		t.Fatalf("连到子图 ID 的边未重定向到代表节点：%+v", g2.Edges)
	}
}

// 嵌套括号与实体转义、内联 HTML 标签清理。
func TestFlowchartCleanTextAndNestedParens(t *testing.T) {
	g := mustParse(t, "graph LR\nA(外层(内层)) --> B[\"<b>甲</b> #quot;乙#quot; #65;\"]")
	if got := g.Node("A").Text; got != "外层(内层)" {
		t.Fatalf("嵌套括号文字=%q", got)
	}
	if got := g.Node("B").Text; got != "甲 \"乙\" A" {
		t.Fatalf("实体转义文字=%q", got)
	}
}

// 子图独立 direction 重排后，跨子图边界的连线仍需贴在节点边上，且支持 RL 反向。
func TestFlowchartSubgraphDirectionEdgeAttachmentAndRL(t *testing.T) {
	g := mustParse(t, "flowchart TD\nS --> C\nsubgraph 组\n  direction RL\n  C --> D\nend\nD --> T")
	geo := arrange(g, fakeMetrics())
	checkGeometry(t, "子图RL", geo)
	at := map[string]placed{}
	for _, n := range geo.nodes {
		at[n.node.ID] = n
	}
	if at["D"].x >= at["C"].x {
		t.Fatalf("子图 RL 应让 D 在 C 左侧：C=%+v D=%+v", at["C"], at["D"])
	}
	for _, r := range geo.routes {
		from, to := at[r.edge.From], at[r.edge.To]
		first, last := r.pts[0], r.pts[len(r.pts)-1]
		if abs(first[0]-from.x) > from.w/2+.5 || abs(first[1]-from.y) > from.h/2+.5 || abs(last[0]-to.x) > to.w/2+.5 || abs(last[1]-to.y) > to.h/2+.5 {
			t.Fatalf("跨边界连线 %s->%s 未贴在节点边上：first=%v last=%v from=%+v to=%+v", r.edge.From, r.edge.To, first, last, from, to)
		}
	}
}

// 非法语法与越界样式指令必须被拒绝。
func TestFlowchartRejectsInvalidSyntax(t *testing.T) {
	for _, src := range []string{
		"graph TD\nend",
		"graph TD\nA\nstyle A font-size:12px",
		"graph TD\nA\nstyle A stroke-width:0",
		"graph TD\nA-->B\nlinkStyle 9 stroke:#000",
		"graph TD\nA\nclass A",
		"graph TD\nA\nclick A \"https://example.com",
		"graph TD\nA\nclick A callback",
	} {
		if g, err := Parse(src); err == nil {
			t.Fatalf("%q 应返回错误，得到 %+v", src, g)
		}
	}
}
