package nativeeditor

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"leafmark/internal/richtext"
)

// hotKind 是指针下可点击内容的种类。
type hotKind uint8

const (
	hotNone           hotKind = iota
	hotTask                   // 任务复选框
	hotFootRef                // 脚注引用，跳到定义
	hotFootBack               // 脚注定义的编号或回跳箭头，跳回引用
	hotLink                   // 行内链接或图表节点的链接
	hotRaw                    // 可双击编辑源码的占位卡片、公式与图表
	hotDetails                // 折叠块标题
	hotDiagramPreview         // Mermaid 图表右上角的全局预览按钮
)

// diagramPreviewButtonRect 返回 Mermaid 图表块右上角预览按钮在内容坐标系中的矩形。
func diagramPreviewButtonRect(b blockBox) ui.Rect {
	if b.diagram == nil || b.w < 44 || b.h < 34 {
		return ui.Rect{}
	}
	return ui.Rect{X: b.x + b.w - 32, Y: b.y + 8, W: 26, H: 26}
}

func diagramMaxScroll(b blockBox) float32 {
	if b.diagram == nil || b.diagram.Width <= b.w {
		return 0
	}
	return b.diagram.Width - b.w
}

func (e *Editor) diagramScrollOffset(b blockBox) float32 {
	maxX := diagramMaxScroll(b)
	if maxX <= 0 || e.diagramScroll == nil {
		return 0
	}
	return min(maxX, max(0, e.diagramScroll[b.index]))
}

func (e *Editor) setDiagramScroll(b blockBox, x float32) bool {
	maxX := diagramMaxScroll(b)
	if maxX <= 0 {
		return false
	}
	next := min(maxX, max(0, x))
	if e.diagramScroll == nil {
		e.diagramScroll = map[int]float32{}
	}
	if e.diagramScroll[b.index] == next {
		return false
	}
	e.diagramScroll[b.index] = next
	return true
}

func diagramDrawX(b blockBox, scrollX float32) float32 {
	if b.diagram != nil && b.diagram.Width > b.w {
		return b.x - scrollX
	}
	return b.x + max(0, (b.w-b.diagram.Width)/2)
}

// diagramScrollbarRects 返回超宽图表底部横向滚动条的命中区、轨道与滑块矩形（内容坐标）。
func diagramScrollbarRects(b blockBox, scrollX float32) (hit, track, thumb ui.Rect, ok bool) {
	maxX := diagramMaxScroll(b)
	if maxX <= 0 || b.w < 32 {
		return ui.Rect{}, ui.Rect{}, ui.Rect{}, false
	}
	hit = ui.Rect{X: b.x, Y: b.y + b.h - diagramScrollbarH, W: b.w, H: diagramScrollbarH}
	track = ui.Rect{X: b.x + 6, Y: b.y + b.h - diagramScrollbarH + 4, W: b.w - 12, H: 6}
	thumbW := min(track.W, max(24, track.W*(b.w/b.diagram.Width)))
	frac := min(1, max(0, scrollX/maxX))
	thumb = ui.Rect{X: track.X + (track.W-thumbW)*frac, Y: track.Y, W: thumbW, H: track.H}
	return hit, track, thumb, true
}

func (e *Editor) diagramScrollbarAt(x, y float32) (blockBox, bool) {
	for _, b := range e.lay.blocks {
		if hit, _, _, ok := diagramScrollbarRects(b, e.diagramScrollOffset(b)); ok && hit.Contains(x, y) {
			return b, true
		}
	}
	return blockBox{}, false
}

// hot 是一次命中的结果。value 是脚注标签或链接地址，block 是所在块。
type hot struct {
	kind  hotKind
	value string
	block int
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

// SetOpenLink 设置打开链接的回调。只会收到 http、https 与 mailto 地址。
func (e *Editor) SetOpenLink(fn func(url string)) { e.openLink = fn }

// openable 只放行交给系统打开的链接协议。
func openable(url string) bool {
	low := strings.ToLower(strings.TrimSpace(url))
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "mailto:") {
		return false
	}
	return safeURL(url, false)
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
				scrollX := e.diagramScrollOffset(b)
				if hit, _, _, ok := diagramScrollbarRects(b, scrollX); ok && hit.Contains(x, y) {
					return hot{}
				}
				if e.previewDiagram != nil && diagramPreviewButtonRect(b).Contains(x, y) {
					return hot{kind: hotDiagramPreview, block: b.index}
				}
				dx, dy := diagramDrawX(b, scrollX), b.y+8
				if h, ok := b.diagram.HitTest(x-dx, y-dy); ok && openable(h.URL) {
					return hot{kind: hotLink, value: h.URL, block: b.index}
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
				return hot{kind: hotLink, value: span.link, block: ln.block}
			}
		}
	}
	return hot{}
}

// clickable 报告在当前模式和修饰键下，单击 h 是否触发动作。
// 链接在阅读模式下单击打开，编辑模式下要按住 Mod，普通单击仍用于放置光标。
func (e *Editor) clickable(h hot, mods ui.Modifiers) bool {
	switch h.kind {
	case hotFootRef, hotFootBack, hotDetails, hotDiagramPreview:
		return true
	case hotLink:
		return e.readOnly || mods&ui.Cmd != 0
	default:
		return false
	}
}

// diagramAt 返回坐标 (x, y) 所在的 Mermaid 图表块下标，未命中时返回 -1。
func (e *Editor) diagramAt(x, y float32) int {
	for _, b := range e.lay.blocks {
		if b.diagram != nil && x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h {
			return b.index
		}
	}
	return -1
}

// updatePointer 按指针位置决定是否显示小手以及是否悬停在图表上，返回是否有变化。
func (e *Editor) updatePointer(x, y float32, mods ui.Modifiers) bool {
	hand := false
	hoverDiagram := -1
	if !e.dragging {
		hoverDiagram = e.diagramAt(x, y)
		if _, ok := e.diagramScrollbarAt(x, y); ok {
			hand = true
		} else {
			switch h := e.hotAt(x, y); h.kind {
			case hotTask:
				hand = !e.readOnly
			case hotRaw:
				hand = !e.readOnly && e.editRaw != nil
			default:
				hand = e.clickable(h, mods)
			}
		}
	}
	changed := hand != e.hand || hoverDiagram != e.hoverDiagram
	e.hand = hand
	e.hoverDiagram = hoverDiagram
	return changed
}

// activate 执行单击动作：图表预览、折叠块、脚注往返跳转或打开链接。
func (e *Editor) activate(services ui.Services, h hot) {
	switch h.kind {
	case hotDiagramPreview:
		e.requestDiagramPreview(h.block)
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
		} else {
			services.OpenURL(h.value)
		}
	}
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
