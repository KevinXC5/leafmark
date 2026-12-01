package diagram

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// updateGolden 重写 testdata/golden 下的布局快照：
//
//	go test ./internal/diagram -run TestLayoutGolden -update-diagram-golden
var updateGolden = flag.Bool("update-diagram-golden", false, "重写 testdata/golden 下的布局快照")

// goldenCases 是纳入布局快照的样例，每种图至少一条，另加几条流程图的典型结构。
var goldenCases = []struct{ name, src string }{
	{"flowchart-td", "flowchart TD\nA([开始]) --> B{条件成立？}\nB -->|是| C[处理数据]\nB -->|否| D[/输入/]\nC --> E[(数据库)]\nD -.-> E\nE ==> F((结束))\nF --o G{{六边形}}\nG --x H>旗形]\nC --> C\nH --> A"},
	{"flowchart-lr", "graph LR\nA --> B & C\nB --> D\nC --> D\nD --> E\nE --> A"},
	{"flowchart-subgraph", "graph TD\nS --> A\nsubgraph 外层\n A --> B\n subgraph 内层\n  C --> D\n end\n B --> C\nend\nD --> T"},
	{"flowchart-shapes", "graph LR\nA[矩形] --> B(圆角) --> C([体育场]) --> D[[子程序]] --> E((圆形))\nE --> F{菱形} --> G{{六边形}} --> H[(圆柱)]\nH --> I[/平行四边形/] --> J[\\反向平行四边形\\]\nJ --> K[/梯形\\] --> L[\\反向梯形/] --> M>旗形]"},
	{"sequence", "sequenceDiagram\ntitle 问候\nparticipant 甲\nactor 乙\n甲->>乙: 你好\n乙-->>甲: 收到\nNote right of 乙: 备注\nloop 重试\n甲->乙: 再问\nend\nalt 成功\n 乙->>甲: ok\nelse 失败\n 乙->>甲: err\nend\nactivate 甲\n甲->>乙: 结束\ndeactivate 甲"},
	{"class", "classDiagram\ndirection LR\nclass 动物 {\n  +int 年龄\n  +叫()\n}\nclass 猫\n猫 --|> 动物 : 是\n猫 --> 鱼 : 吃"},
	{"state", "stateDiagram-v2\n[*] --> 空闲\nstate 工作 {\n  [*] --> 处理\n  处理 --> 完成\n}\n空闲 --> 工作 : 开始\n工作 --> [*]"},
	{"er", "erDiagram\n读者 ||--o{ 借阅 : 产生\n借阅 {\n  string 编号 PK\n  date 日期\n}"},
	{"gantt", "gantt\ntitle 计划\ndateFormat YYYY-MM-DD\nsection 准备\n调研 :done, a, 2024-01-01, 3d\n开发 :active, crit, after a, 5d"},
	{"pie", "pie showData\ntitle 占比\n\"阅读\" : 40\n\"写作\" : 35\n\"修改\" : 25"},
}

// TestLayoutGolden 用固定文字度量把布局结果拍成快照，坐标出现非预期变化时失败。
// 快照不依赖系统字体，因此各平台得到的是同一份结果。
func TestLayoutGolden(t *testing.T) {
	dir := filepath.Join("testdata", "golden")
	if *updateGolden {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range goldenCases {
		t.Run(c.name, func(t *testing.T) {
			g := mustParse(t, c.src)
			got := dumpGeometry(g)
			path := filepath.Join(dir, c.name+".txt")
			if *updateGolden {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("读取快照失败，先运行 -update-diagram-golden 生成：%v", err)
			}
			if string(want) == got {
				return
			}
			t.Fatalf("布局与快照不一致。\n实际：\n%s\n快照：\n%s\n确认改动符合预期后运行 go test ./internal/diagram -run TestLayoutGolden -update-diagram-golden",
				got, want)
		})
	}
}

// dumpGeometry 把布局结果写成稳定的纯文本：不依赖字体，也不含浮动的迭代顺序。
func dumpGeometry(g *Graph) string {
	geo := arrange(g, fakeMetrics())
	var b strings.Builder
	fmt.Fprintf(&b, "kind=%q direction=%d size=%.2fx%.2f\n", g.Kind, g.Direction, geo.width, geo.height)
	for _, n := range geo.nodes {
		fmt.Fprintf(&b, "node %s x=%.2f y=%.2f w=%.2f h=%.2f\n", n.node.ID, n.x, n.y, n.w, n.h)
	}
	for _, f := range geo.frames {
		fmt.Fprintf(&b, "frame %s x=%.2f y=%.2f w=%.2f h=%.2f\n", f.title, f.x, f.y, f.w, f.h)
	}
	for _, r := range geo.routes {
		fmt.Fprintf(&b, "route %s->%s loop=%t horiz=%t label=%q pts=", r.edge.From, r.edge.To, r.loop, r.horizontal, strings.Join(r.labelLines, "\\n"))
		for _, p := range r.pts {
			fmt.Fprintf(&b, " %.2f,%.2f", p[0], p[1])
		}
		b.WriteString("\n")
	}
	for _, o := range geo.ops {
		if o.kind == opText {
			fmt.Fprintf(&b, "text %q x=%.2f y=%.2f anchor=%d\n", o.text, o.x, o.y, o.anchor)
		}
	}
	return b.String()
}
