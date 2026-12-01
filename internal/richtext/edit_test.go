package richtext

import "testing"

func TestInsertInherit(t *testing.T) {
	d := Parse("**bold**\n")
	sel := d.Insert(4, "X")
	if sel.Start != 5 {
		t.Fatalf("caret %v", sel)
	}
	b := d.Blocks()[0]
	if len(b.Runs) != 1 || b.Runs[0].Text != "boldX" || b.Runs[0].Marks != MarkBold {
		t.Fatalf("runs %+v", b.Runs)
	}
	md := d.Markdown()
	if md != "**boldX**" && md != "**boldX**\n" {
		t.Fatalf("md %q", md)
	}
}

func TestPendingMark(t *testing.T) {
	d := Parse("ab\n")
	d.ToggleMark(Selection{1, 1}, MarkItalic)
	d.Insert(1, "Z")
	b := d.Blocks()[0]
	found := false
	for _, r := range b.Runs {
		if r.Text == "Z" && r.Marks&MarkItalic != 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("runs %+v md %q", b.Runs, d.Markdown())
	}
}

func TestDeleteAcross(t *testing.T) {
	d := Parse("abcd\n\nEFGH\n")
	// text: abcd \n EFGH
	if d.Text() != "abcd\nEFGH" {
		t.Fatalf("text %q", d.Text())
	}
	d.Delete(2, 7) // cd \n EF
	if d.Text() != "abGH" {
		t.Fatalf("text %q md %q", d.Text(), d.Markdown())
	}
}

func TestUndoRedo(t *testing.T) {
	d := Parse("ab\n")
	d.Insert(1, "X")
	d.Insert(2, "Y")
	if _, ok := d.Undo(); !ok {
		t.Fatal("undo")
	}
	if d.Text() != "ab" {
		t.Fatalf("after undo %q", d.Text())
	}
	if _, ok := d.Redo(); !ok {
		t.Fatal("redo")
	}
	if d.Text() != "aXYb" {
		t.Fatalf("after redo %q", d.Text())
	}
}

func TestRawReject(t *testing.T) {
	d := Parse("<script>\nx\n</script>\n")
	before := d.Markdown()
	d.Insert(0, "Z")
	if d.Markdown() != before {
		t.Fatalf("raw changed %q", d.Markdown())
	}
	if err := d.ReplaceRaw(0, "hello"); err != nil {
		t.Fatal(err)
	}
	if d.Text() != "hello" {
		t.Fatalf("replaced %q", d.Text())
	}
}

func TestImage(t *testing.T) {
	d := Parse("hello\n")
	d.InsertImage(5, "a", "./a.png")
	md := d.Markdown()
	if !contains(md, "![a](./a.png)") {
		t.Fatalf("md %q", md)
	}
	found := false
	for _, b := range d.Blocks() {
		if b.Kind == Image && b.Alt == "a" && b.URL == "./a.png" {
			found = true
		}
	}
	if !found {
		t.Fatalf("blocks %+v", d.Blocks())
	}
}

func TestEscape(t *testing.T) {
	d := Parse("hello\n")
	d.Insert(5, "*")
	md := d.Markdown()
	again := Parse(md)
	if again.Text() != "hello*" {
		t.Fatalf("md %q text %q", md, again.Text())
	}
}

func TestTableEdit(t *testing.T) {
	d := Parse("| a | b |\n| --- | --- |\n| 1 | 2 |\n")
	if d.Text() != "a\tb\n1\t2" {
		t.Fatalf("text %q", d.Text())
	}
	d.Insert(1, "X")
	if d.Text() != "aX\tb\n1\t2" {
		t.Fatalf("text %q", d.Text())
	}
}

func TestCode(t *testing.T) {
	d := Parse("```go\nfmt\n```\n")
	if d.Blocks()[0].Kind != Code || d.Blocks()[0].Lang != "go" {
		t.Fatalf("%+v", d.Blocks()[0])
	}
	d.Insert(3, "!")
	if d.Blocks()[0].Code != "fmt!\n" && d.Blocks()[0].Code != "fmt!" {
		t.Fatalf("code %q", d.Blocks()[0].Code)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || (func() bool { return len([]rune(s)) > 0 && (index(s, sub) >= 0) })())
}
func index(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestTableAndCrossBlockToggleMarkAndLink(t *testing.T) {
	d := Parse("| ab | cd |\n| --- | --- |\n| ef | gh |\n")
	d.ToggleMark(Selection{0, 2}, MarkBold)
	if !contains(d.Markdown(), "| **ab** | cd |") {
		t.Fatalf("表格加粗失败：%q", d.Markdown())
	}
	d.SetLink(Selection{3, 5}, &Link{URL: "https://example.com"})
	if !contains(d.Markdown(), "[cd](https://example.com)") {
		t.Fatalf("表格设链失败：%q", d.Markdown())
	}

	multi := Parse("first\n\nsecond\n")
	multi.ToggleMark(Selection{2, 9}, MarkItalic)
	if !contains(multi.Markdown(), "fi*rst*") || !contains(multi.Markdown(), "*sec*ond") {
		t.Fatalf("跨块斜体失败：%q", multi.Markdown())
	}
}

func TestDeleteAcrossNonTextBlockKeepsTrailingParagraph(t *testing.T) {
	d := Parse("---\n\nImportant text\n")
	// text: ￼ \n Important text
	d.Delete(1, 4) // \n + "Im"
	if d.Text() != "\ufffc\nportant text" || !contains(d.Markdown(), "portant text") {
		t.Fatalf("跨分隔线删除丢失正文：text=%q md=%q", d.Text(), d.Markdown())
	}

	c := Parse("```go\nabc\n```\n\nImportant text\n")
	// text: abc\n (4) + \n (1) + Important text
	c.Delete(2, 7) // "c\n\nIm"
	if !contains(c.Text(), "portant text") {
		t.Fatalf("跨代码块删除丢失正文：text=%q md=%q", c.Text(), c.Markdown())
	}
}

func TestEmptySimpleListEnterExitsAndOrderedStartIncrements(t *testing.T) {
	d := Parse("- item\n")
	s1 := d.Split(4)
	if d.Blocks()[1].Kind != List {
		t.Fatalf("首次回车应生成列表项：%+v", d.Blocks())
	}
	d.Split(s1.Start)
	if d.Blocks()[1].Kind != Paragraph {
		t.Fatalf("空列表项回车应退出为正文：%+v", d.Blocks())
	}

	ord := Parse("1. first\n")
	ord.Split(5)
	if !contains(ord.Markdown(), "2. ") {
		t.Fatalf("有序列表回车编号未递增：%q", ord.Markdown())
	}
}

func TestContainerListSetBlockAndSetOrdered(t *testing.T) {
	d := Parse("- 父项\n\n  说明\n")
	d.SetOrdered(0, true)
	if !contains(d.Markdown(), "1. 父项") {
		t.Fatalf("容器列表切换有序未写回：%q", d.Markdown())
	}
	sel, ok := d.Undo()
	if !ok || sel.Start != 0 {
		t.Fatalf("容器列表撤销选区异常：%v %v", sel, ok)
	}
	d.SetBlock(Selection{0, 0}, Paragraph, 0)
	if d.Blocks()[0].Kind != Paragraph || len(d.Blocks()[0].Containers) != 0 {
		t.Fatalf("容器列表转正文未同步容器：%+v", d.Blocks()[0])
	}
	if contains(d.Markdown(), "- 父项") {
		t.Fatalf("容器列表转正文回写仍带列表标记：%q", d.Markdown())
	}
}

func TestUnderlineAndKbdMarkdownRoundTrip(t *testing.T) {
	d := Parse("hello <u>under</u> and <kbd>Cmd+C</kbd>\n")
	d.Insert(5, "!")
	md := d.Markdown()
	if !contains(md, "<u>under</u>") || !contains(md, "<kbd>Cmd+C</kbd>") {
		t.Fatalf("编辑后丢失 u/kbd 标签：%q", md)
	}
}

func TestDeleteParagraphToCodePrefixKeepsCodeTail(t *testing.T) {
	d := Parse("前文\n\n```go\nabcde\n```\n")
	// text: 前文 (2) + \n (1) + abcde\n (6)
	d.Delete(1, 5) // "文\n\nab"
	if d.Text() != "前\ncde\n" {
		t.Fatalf("正文到代码块跨块删除丢了代码后半段：text=%q md=%q", d.Text(), d.Markdown())
	}
	if !contains(d.Markdown(), "```go\ncde\n```") {
		t.Fatalf("代码块回写异常：%q", d.Markdown())
	}
}

func TestInsertAtEndBeforeReferenceDef(t *testing.T) {
	d := Parse("[text][id]\n\n[id]: https://example.com\n")
	d.Insert(d.Len(), "XYZ")
	if d.Text() != "textXYZ" {
		t.Fatalf("可见正文末尾输入未生效：text=%q", d.Text())
	}
	md := d.Markdown()
	if !contains(md, "[id]: https://example.com") {
		t.Fatalf("引用定义被覆盖：%q", md)
	}
	again := Parse(md)
	if again.Blocks()[0].Runs[0].Link == nil || again.Blocks()[0].Runs[0].Link.URL != "https://example.com" {
		t.Fatalf("重新打开后链接失效：%+v", again.Blocks())
	}
}

func TestSliceMarkdownPartialCrossBlockAndInlineImage(t *testing.T) {
	d := Parse("alpha\n\nbeta\n")
	// alpha (0..5), \n (5), beta (6..10)
	got := d.SliceMarkdown(Selection{3, 8})
	if got != "ha\n\nbe" {
		t.Fatalf("跨段落部分剪切结果异常：%q", got)
	}

	imgDoc := Parse("前 ![alt](a.png) 后\n")
	// "前 " (2) + "\ufffc" (1)
	imgSlice := imgDoc.SliceMarkdown(Selection{2, 3})
	if imgSlice != "![alt](a.png)" {
		t.Fatalf("单独剪切行内图片应返回 Markdown：%q", imgSlice)
	}
}

func TestToggleMarkAndLinkInsideInlineMathDoesNotSplit(t *testing.T) {
	d := Parse("a $x+1$ b\n")
	// "a " (2) + "x+1" (3) -> '+' at index 3..4
	d.ToggleMark(Selection{3, 4}, MarkBold)
	if d.Markdown() != "a $x+1$ b\n" {
		t.Fatalf("行内公式内加粗不应拆分公式：%q", d.Markdown())
	}
	again := Parse(d.Markdown())
	if again.Blocks()[0].Kind == Raw {
		t.Fatalf("再次解析退化成 Raw：%+v", again.Blocks())
	}
}

func TestPasteSingleLineInHeadingListTaskAndQuote(t *testing.T) {
	for _, tc := range []struct {
		src  string
		at   int
		want string
	}{
		{"# abcd\n", 2, "# abXYcd\n"},
		{"- abcd\n", 2, "- abXYcd\n"},
		{"- [ ] abcd\n", 2, "- [ ] abXYcd\n"},
		{"> > abcd\n", 2, "> > abXYcd\n"},
	} {
		d := Parse(tc.src)
		d.Paste(tc.at, "XY")
		if len(d.Blocks()) != 1 {
			t.Fatalf("单行粘贴拆分了块 %q -> %+v", tc.src, d.Blocks())
		}
		if d.Markdown() != tc.want {
			t.Fatalf("粘贴结果不符：got %q want %q", d.Markdown(), tc.want)
		}
	}

	nested := Parse("> - abcd\n")
	nested.Paste(2, "XY")
	if len(nested.Blocks()) != 1 || len(nested.Blocks()[0].Containers) != 2 {
		t.Fatalf("复杂引用粘贴丢失容器层级：%+v", nested.Blocks())
	}
	if !contains(nested.Markdown(), "> - abXYcd") {
		t.Fatalf("复杂引用回写异常：%q", nested.Markdown())
	}
}

func TestHeaderOnlyTableEditRoundTrip(t *testing.T) {
	d := Parse("| A | B |\n| --- | --- |\n")
	d.Insert(1, "1")
	md := d.Markdown()
	again := Parse(md)
	if len(again.Blocks()) != 1 || again.Blocks()[0].Kind != TableBlock {
		t.Fatalf("表格重新解析结构异常：%+v", again.Blocks())
	}
	if len(again.Blocks()[0].Table.Rows) != 1 {
		t.Fatalf("只有表头和分隔行的表格不应多出数据行：rows=%d md=%q", len(again.Blocks()[0].Table.Rows), md)
	}
}

func TestDeleteStructuralNewlineMergesParagraphs(t *testing.T) {
	d := Parse("first\n\nsecond\n")
	sel := d.Delete(5, 6)
	if d.Text() != "firstsecond" || d.Markdown() != "firstsecond\n" {
		t.Fatalf("第二段开头退格未合并段落：text=%q md=%q", d.Text(), d.Markdown())
	}
	if sel.Start != 5 || sel.End != 5 {
		t.Fatalf("合并后光标位置异常：%v", sel)
	}
	if _, ok := d.Undo(); !ok || d.Markdown() != "first\n\nsecond\n" {
		t.Fatalf("撤销未恢复两段：%q", d.Markdown())
	}
}

func TestMultiLineInsertInNonLastCodeBlockDoesNotCorruptNextBlock(t *testing.T) {
	d := Parse("```go\na\n```\n\n后文段落\n")
	d.Insert(1, "1\n2\n3")
	if d.Blocks()[0].Kind != Code || d.Blocks()[1].Kind != Paragraph {
		t.Fatalf("多行插入代码后块结构损坏：%+v", d.Blocks())
	}
	if d.Blocks()[1].Runs[0].Text != "后文段落" {
		t.Fatalf("后续段落被破坏：%+v", d.Blocks()[1])
	}
	if !contains(d.Markdown(), "```go\na1\n2\n3\n```") || !contains(d.Markdown(), "后文段落") {
		t.Fatalf("Markdown 回写异常：%q", d.Markdown())
	}
}

func TestSingleBlockDetailsPreservesWrapperAfterEdit(t *testing.T) {
	d := Parse("<details><summary>标题</summary><p>内容</p></details>\n")
	d.Insert(2, "新增")
	md := d.Markdown()
	if !contains(md, "<details><summary>标题</summary>") || !contains(md, "</details>") {
		t.Fatalf("单块 details 编辑后丢失外壳：%q", md)
	}
}

func TestContainerInsertMidDoesNotDuplicateTail(t *testing.T) {
	d := Parse("> 第一段\n>\n> 第二段\n")
	d.InsertParagraphAfter(0)
	md := d.Markdown()
	if countOccurrences(md, "第二段") != 1 {
		t.Fatalf("容器中间插入段落导致后半段重复：%q", md)
	}

	d2 := Parse("> 第一段\n>\n> 第二段\n")
	d2.Paste(2, "甲\n\n---\n\n乙")
	md2 := d2.Markdown()
	if countOccurrences(md2, "第二段") != 1 {
		t.Fatalf("容器中间粘贴多块导致后半段重复：%q", md2)
	}
}

func countOccurrences(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); {
		if s[i:i+len(sub)] == sub {
			n++
			i += len(sub)
			continue
		}
		i++
	}
	return n
}

func TestTableCellPipesAndFootnotesAndIrregularRows(t *testing.T) {
	d := Parse("| A | B |\n| --- | --- |\n| `x | y` | z |\n")
	d.Insert(d.Len(), "1")
	md := d.Markdown()
	again := Parse(md)
	if len(again.Blocks()) != 1 || again.Blocks()[0].Kind != TableBlock {
		t.Fatalf("含竖线代码的表格重新解析异常：%q", md)
	}
	if len(again.Blocks()[0].Table.Rows[1]) != 2 {
		t.Fatalf("未转义竖线导致表格被拆列：%d 列, md=%q", len(again.Blocks()[0].Table.Rows[1]), md)
	}

	irr := Parse("| A | B |\n| --- | --- |\n| 1 |\n")
	if len(irr.Blocks()[0].Table.Rows[1]) != 2 {
		t.Fatalf("不规则表格未补齐列数：%d", len(irr.Blocks()[0].Table.Rows[1]))
	}

	fn := Parse("| A[^x] |\n| --- |\n| B |\n\n[^x]: 说明\n")
	if fn.Blocks()[1].Footnote == nil || fn.Blocks()[1].Footnote.Number != 1 {
		t.Fatalf("表格内脚注未参与编号：%+v", fn.Blocks()[1].Footnote)
	}
}

func TestInlineMathRejectsDollarAndNewline(t *testing.T) {
	d := Parse("a $x+1$ b\n")
	before := d.Markdown()
	d.Insert(3, "$")
	d.Insert(3, "\n")
	d.Split(3)
	if d.Markdown() != before {
		t.Fatalf("行内公式内不应插入 $ 或换行：%q", d.Markdown())
	}
}

func TestContainerShiftListLevelNoDoubleShiftOrJump(t *testing.T) {
	d := Parse("- 父项\n\n  续段\n\n- 子项\n")
	sel := Selection{0, 6}
	d.ShiftListLevel(sel, 1)
	for _, b := range d.Blocks() {
		if b.Level > 2 {
			t.Fatalf("容器列表缩进越级：%+v", b)
		}
	}

	ind := Parse("    fmt.Println(1)\n")
	ind.Insert(3, "X")
	if contains(ind.Markdown(), "```") {
		t.Fatalf("缩进代码块编辑后不应变成围栏代码块：%q", ind.Markdown())
	}
}

func TestDeleteCrossBlockKeepsGapAndPasteOnImageInsertsAfter(t *testing.T) {
	d := Parse("第一段\n\n第二段\n\n第三段\n")
	d.Delete(2, 7)
	if !contains(d.Markdown(), "\n\n第三段") {
		t.Fatalf("跨块删除丢失后续段落间隔：%q", d.Markdown())
	}

	img := Parse("![a](a.png)\n\n![b](b.png)\n")
	img.PasteSelection(Selection{0, 2}, "插入文本")
	if !contains(img.Text(), "插入文本") {
		t.Fatalf("选区删掉图片后落在下一张图片时粘贴内容丢失：%q", img.Text())
	}
}



func TestPasteContainerIntoContainerRemapsIDs(t *testing.T) {
	d := Parse("> 第一段\n>\n> 第二段\n")
	// 粘贴一个同样包含容器组的片段，不能与目标文档的 group/Container.ID 冲突。
	d.Paste(2, "> 引用甲\n>\n> 引用乙")
	md := d.Markdown()
	if countOccurrences(md, "第二段") != 1 || countOccurrences(md, "引用甲") != 1 || countOccurrences(md, "引用乙") != 1 {
		t.Fatalf("容器内粘贴容器发生 ID 碰撞或内容丢失：%q", md)
	}
}

func TestCrossBlockDeleteDirtiesEndingContainerGroup(t *testing.T) {
	d := Parse("前文\n\n> 引用一\n>\n> 引用二\n")
	// "前文" (0..2), "\n" (2), "引用一" (3..6), "\n" (6), "引用二" (7..10)
	d.Delete(1, 5) // 删除 "文\n引用"，截断了容器组首块
	md := d.Markdown()
	if !contains(md, "前") || !contains(md, "一") || !contains(md, "引用二") {
		t.Fatalf("跨块删除截断后续容器组后内容异常：%q", md)
	}
	if countOccurrences(md, "引用二") != 1 {
		t.Fatalf("跨块删除后后续容器组重复输出：%q", md)
	}
}

func TestSetListAndSetOrderedSyncMultiParagraphListItem(t *testing.T) {
	d := Parse("- 首段\n\n  续段\n")
	d.SetList(Selection{0, 0}, 1, true)
	if len(d.Blocks()) != 2 {
		t.Fatalf("块数异常：%d", len(d.Blocks()))
	}
	for i, b := range d.Blocks() {
		if len(b.Containers) == 0 || !b.Containers[0].Ordered {
			t.Fatalf("SetList 未同步同列表项第 %d 块的 Ordered 状态：%+v", i, b.Containers)
		}
	}
	d.SetOrdered(0, false)
	for i, b := range d.Blocks() {
		if len(b.Containers) == 0 || b.Containers[0].Ordered {
			t.Fatalf("SetOrdered 未同步同列表项第 %d 块的 Ordered 状态：%+v", i, b.Containers)
		}
	}
}
