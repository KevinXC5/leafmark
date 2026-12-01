package nativeeditor

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"leafmark/internal/richtext"
)

// hotKind 是指针下可点击内容的种类。
type hotKind uint8

const (
	hotNone     hotKind = iota
	hotTask             // 任务复选框
	hotFootRef          // 脚注引用，跳到定义
	hotFootBack         // 脚注定义的编号或回跳箭头，跳回引用
	hotLink             // 行内链接或图表节点的链接
	hotRaw              // 可双击编辑源码的占位卡片、公式与图表
	hotDetails          // 折叠块标题
)

// hot 是一次命中的结果。value 是脚注标签或链接地址，block 是所在块，offset 是行内命中的文档偏移。
type hot struct {
	kind   hotKind
	value  string
	block  int
	offset int
}

// SetReadOnly 开关阅读模式：禁止输入、格式化、任务框切换、源码编辑与剪切粘贴，
// 仍可选择、复制、查找、滚动和点击链接。
func (e *Editor) SetReadOnly(on bool) {
	if e.readOnly == on {
		return
	}
	e.readOnly = on
	e.cancelCompose()
	e.pending = 0
	e.pressHot = hot{}
}

// ReadOnly 报告是否处于阅读模式。
func (e *Editor) ReadOnly() bool { return e.readOnly }

// SetOpenLink 设置打开链接的回调。可收到外链、相对路径链接与页内锚点。
func (e *Editor) SetOpenLink(fn func(url string)) { e.openLink = fn }

// isExternalOpenable 报告地址是否是可直接交给系统外部打开的协议。
func isExternalOpenable(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "mailto:") {
		return false
	}
	return safeURL(raw, false)
}

// openable 放行 http、https、mailto、页内 #锚点 以及安全的相对路径链接。
func openable(raw string) bool {
	u := strings.TrimSpace(raw)
	if u == "" || !safeURL(u, false) {
		return false
	}
	if isExternalOpenable(u) {
		return true
	}
	if strings.HasPrefix(u, "#") {
		return len(u) > 1
	}
	if strings.HasPrefix(u, "//") {
		return false
	}
	scheme, _, hasColon := strings.Cut(u, ":")
	if !hasColon || strings.ContainsAny(scheme, "/?#") {
		return true
	}
	return false
}

// hotAt 返回内容坐标下的可点击内容，不考虑当前模式是否允许触发。
func (e *Editor) hotAt(x, y float32) hot {
	if bi, ok := e.taskAt(x, y); ok {
		return hot{kind: hotTask, block: bi}
	}
	for _, f := range e.lay.frames {
		if f.details && (ui.Rect{X: f.x, Y: f.y, W: min(f.w, 280), H: 32}).Contains(x, y) {
			return hot{kind: hotDetails, block: f.foldID}
		}
		if f.foot == "" {
			continue
		}
		if f.backRect.W > 0 && f.backRect.Contains(x, y) {
			return hot{kind: hotFootBack, value: f.foot}
		}
		if (ui.Rect{X: f.x - 2, Y: f.lineY, W: f.labelW + 4, H: f.lineH}).Contains(x, y) {
			return hot{kind: hotFootBack, value: f.foot}
		}
	}
	for _, b := range e.lay.blocks {
		if y < b.y || y >= b.y+b.h || x < b.x || x >= b.x+b.w {
			continue
		}
		if b.raw {
			if b.diagram != nil {
				dx, dy := b.x+max(0, (b.w-b.diagram.Width)/2), b.y+8
				if h, ok := b.diagram.HitTest(x-dx, y-dy); ok && openable(h.URL) {
					return hot{kind: hotLink, value: h.URL, block: b.index, offset: -1}
				}
			}
			return hot{kind: hotRaw, block: b.index}
		}
		break
	}
	for _, ln := range e.lay.lines {
		if y < ln.y || y >= ln.y+ln.height || len(ln.spans) == 0 {
			continue
		}
		bx := e.blockBox(ln.block).x
		for _, span := range ln.spans {
			if len(span.glyphs) == 0 || span.footnote == "" && span.link == "" {
				continue
			}
			if x < bx+span.glyphs[0].X || x >= bx+span.endX {
				continue
			}
			if span.footnote != "" {
				return hot{kind: hotFootRef, value: span.footnote, block: ln.block}
			}
			if span.linkSafe && openable(span.link) {
				return hot{kind: hotLink, value: span.link, block: ln.block, offset: ln.origin + span.glyphs[0].Cluster}
			}
		}
	}
	return hot{}
}

// clickable 报告在当前模式和修饰键下，单击 h 是否触发动作。
// 链接在阅读模式下单击打开，编辑模式下要按住 Mod，普通单击仍用于放置光标。
func (e *Editor) clickable(h hot, mods ui.Modifiers) bool {
	switch h.kind {
	case hotFootRef, hotFootBack, hotDetails:
		return true
	case hotLink:
		return e.readOnly || mods&ui.Cmd != 0
	default:
		return false
	}
}

// updatePointer 按指针位置决定是否显示小手以及是否悬停在链接上，返回是否有变化。
func (e *Editor) updatePointer(x, y float32, mods ui.Modifiers) bool {
	hand := false
	hoverLink := ""
	hoverLinkBlock := -1
	hoverLinkStart := -1
	hoverLinkEnd := -1
	if !e.dragging {
		switch h := e.hotAt(x, y); h.kind {
		case hotTask:
			hand = !e.readOnly
		case hotRaw:
			hand = !e.readOnly && e.editRaw != nil
		case hotLink:
			hoverLink = h.value
			hoverLinkBlock = h.block
			if h.offset >= 0 {
				if lsel, _, _, ok := e.doc.LinkSpanAt(h.offset); ok {
					hoverLinkStart, hoverLinkEnd = lsel.Start, lsel.End
				}
			}
			hand = e.clickable(h, mods)
		default:
			hand = e.clickable(h, mods)
		}
	}
	changed := hand != e.hand || hoverLink != e.hoverLink || hoverLinkBlock != e.hoverLinkBlock || hoverLinkStart != e.hoverLinkStart || hoverLinkEnd != e.hoverLinkEnd
	e.hand = hand
	e.hoverLink = hoverLink
	e.hoverLinkBlock = hoverLinkBlock
	e.hoverLinkStart = hoverLinkStart
	e.hoverLinkEnd = hoverLinkEnd
	return changed
}

// activate 执行单击动作：脚注往返跳转或打开链接。
func (e *Editor) activate(services ui.Services, h hot) {
	switch h.kind {
	case hotDetails:
		if e.collapsed == nil {
			e.collapsed = map[int]bool{}
		}
		folded := true
		for _, f := range e.lay.frames {
			if f.details && f.foldID == h.block {
				folded = f.folded
			}
		}
		if folded {
			e.collapsed[h.block] = false
		} else {
			e.collapsed[h.block] = true
		}
		e.collapseRev++
	case hotFootRef, hotFootBack:
		if at, ok := e.doc.FootnoteTarget(h.value, h.kind == hotFootBack); ok {
			e.cancelCompose()
			e.anchor, e.focus = at, at
			e.pending = 0
			e.hasGoalX = false
			e.reveal = true
		}
	case hotLink:
		if !openable(h.value) {
			return
		}
		if e.openLink != nil {
			e.openLink(h.value)
		} else if frag, ok := strings.CutPrefix(strings.TrimSpace(h.value), "#"); ok {
			e.JumpToHeading(frag)
		} else if isExternalOpenable(h.value) {
			services.OpenURL(h.value)
		}
	}
}

// JumpToHeading 按标题原文或 Markdown 锚点 slug 跳转到对应标题，找到返回 true。
func (e *Editor) JumpToHeading(fragment string) bool {
	frag := strings.TrimSpace(strings.TrimPrefix(fragment, "#"))
	if frag == "" {
		return false
	}
	if unescaped, err := url.PathUnescape(frag); err == nil && unescaped != "" {
		frag = unescaped
	}
	wantExact := strings.ToLower(frag)
	wantSlug := headingSlug(frag)
	blocks := e.doc.Blocks()
	at := 0
	for i, b := range blocks {
		if b.Kind == richtext.ReferenceDef {
			continue
		}
		if b.Kind == richtext.Heading {
			var sb strings.Builder
			for _, r := range b.Runs {
				sb.WriteString(r.Text)
			}
			title := strings.TrimSpace(sb.String())
			if strings.ToLower(title) == wantExact || (wantSlug != "" && headingSlug(title) == wantSlug) {
				e.cancelCompose()
				e.anchor, e.focus = at, at
				e.pending = 0
				e.hasGoalX = false
				e.reveal = true
				return true
			}
		}
		at += blockRuneLen(b)
		for j := i + 1; j < len(blocks); j++ {
			if blocks[j].Kind != richtext.ReferenceDef {
				at++
				break
			}
		}
	}
	return false
}

func headingSlug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			dash = false
		case r == ' ' || r == '-' || r == '_':
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}

func blockRuneLen(b richtext.Block) int {
	n := 0
	count := func(runs []richtext.Run) {
		for _, r := range runs {
			n += utf8.RuneCountInString(r.Text)
		}
	}
	switch b.Kind {
	case richtext.Code:
		return utf8.RuneCountInString(b.Code)
	case richtext.Horizontal, richtext.Image, richtext.Raw:
		return 1
	case richtext.TableBlock:
		if b.Table != nil {
			for ri, row := range b.Table.Rows {
				if ri > 0 {
					n++
				}
				for ci, cell := range row {
					if ci > 0 {
						n++
					}
					count(cell.Runs)
				}
			}
		}
	default:
		count(b.Runs)
	}
	return n
}

// taskAt 返回坐标下的任务复选框所在块，涵盖普通任务块与首块非正文的任务容器装饰。
func (e *Editor) taskAt(x, y float32) (int, bool) {
	for _, b := range e.lay.blocks {
		if b.kind != richtext.Task || len(b.lines) == 0 {
			continue
		}
		ln := e.lay.lines[b.lines[0]]
		if x < b.x+b.indent || x > b.x+b.indent+20 || y < ln.y || y > ln.y+ln.height {
			continue
		}
		return b.index, true
	}
	for _, f := range e.lay.frames {
		if !f.marker || f.kind != richtext.Task {
			continue
		}
		if x < f.x || x > f.x+20 || y < f.lineY || y > f.lineY+f.lineH {
			continue
		}
		return f.block, true
	}
	return 0, false
}

// Replace 把 query 替换成 replacement，返回替换的处数。query 为空或处于阅读模式时不做任何事。
// 公式、脚注引用、原文占位和图片里的匹配不算可替换的命中：单处替换会继续找下一处可编辑的匹配，
// 全文确实没有可编辑匹配时返回 0。
// all 为 false 时替换当前选中的匹配（没有选中匹配时替换光标后的下一处），再选中其后的一处；
// all 为 true 时替换全文。全部替换只走文档模型的 ReplaceAll，整个操作是一步撤销。
func (e *Editor) Replace(query, replacement string, all bool) int {
	if query == "" || e.readOnly {
		return 0
	}
	e.cancelCompose()
	if all {
		n, sel := e.doc.ReplaceAll(query, replacement)
		if n > 0 {
			e.anchor, e.focus = sel.Start, sel.End
			e.pending = 0
			e.hasGoalX = false
			e.dirty, e.reveal = true, true
		}
		return n
	}
	q := []rune(query)
	sel := e.selection()
	if !e.matchAt(sel.Start, q) || sel.End-sel.Start != len(q) {
		at := e.nextEditable(query, sel.Start, false)
		if at < 0 {
			return 0
		}
		sel = richtext.Selection{Start: at, End: at + len(q)}
	}
	before := e.doc.Markdown()
	out := e.doc.Replace(sel, replacement)
	if before == e.doc.Markdown() {
		// 选区落在原子结构上：不改文档，从这里继续找下一处可编辑匹配。
		if at := e.nextEditable(query, sel.End, false); at >= 0 {
			sel = richtext.Selection{Start: at, End: at + len(q)}
			before = e.doc.Markdown()
			out = e.doc.Replace(sel, replacement)
		}
		if before == e.doc.Markdown() {
			return 0
		}
	}
	e.anchor, e.focus = out.End, out.End
	e.pending = 0
	e.hasGoalX = false
	e.dirty, e.reveal = true, true
	e.Find(query)
	return 1
}

// nextEditable 返回 from 起下一处完全落在可编辑文本里的匹配。
// 当前有选区时从选区终点继续，避免重复命中正在看的这一处。
func (e *Editor) nextEditable(query string, from int, selected bool) int {
	q := []rune(query)
	text := []rune(e.doc.Text())
	start := from
	if selected {
		start = max(e.anchor, e.focus)
	}
	if at := e.editableFrom(text, q, start); at >= 0 {
		return at
	}
	if start > 0 {
		if at := e.editableFrom(text, q, 0); at >= 0 && at < start {
			return at
		}
	}
	return -1
}

// editableFrom 从 from 起找第一处不与原子结构相交的匹配。
func (e *Editor) editableFrom(text, q []rune, from int) int {
	for at := indexFrom(text, q, from); at >= 0; at = indexFrom(text, q, at+1) {
		if e.editableSpan(at, at+len(q)) {
			return at
		}
	}
	return -1
}

// matchAt 报告 at 处是否正好是一段可编辑的匹配。
func (e *Editor) matchAt(at int, q []rune) bool {
	text := []rune(e.doc.Text())
	return indexFrom(text, q, at) == at && e.editableSpan(at, at+len(q))
}

// editableSpan 报告半开区间是否完全落在可直接编辑的文本上，委托给文档索引零拷贝判定。
func (e *Editor) editableSpan(start, end int) bool {
	return e.doc.EditableSpan(start, end)
}

// expandToCaret 在光标落在收起的 details 正文里时展开祖先。返回是否展开了容器。
func (e *Editor) expandToCaret() bool {
	blocks := e.doc.Blocks()
	bi := e.doc.BlockIndexAt(e.focus)
	if bi < 0 || bi >= len(blocks) {
		return false
	}
	opened := false
	for _, c := range blocks[bi].Containers {
		if !detailsContainer(c) {
			continue
		}
		folded := c.Callout != nil && c.Callout.Fold != "+"
		if e.collapsed != nil {
			if on, ok := e.collapsed[c.ID]; ok {
				folded = on
			}
		}
		if !folded {
			continue
		}
		if e.collapsed == nil {
			e.collapsed = map[int]bool{}
		}
		e.collapsed[c.ID] = false
		opened = true
	}
	if opened {
		e.cache.collapsed = e.collapsed
		e.collapseRev++
	}
	return opened
}
