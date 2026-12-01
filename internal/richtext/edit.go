package richtext

import (
	"strings"
	"unicode/utf8"
)

func (d *Document) clampAt(at int) int {
	if at < 0 {
		return 0
	}
	if at > len(d.text) {
		return len(d.text)
	}
	return at
}

// rawCaret 报告光标是否正停在 Raw 占位符上。
func (d *Document) rawCaret(at int) bool {
	if at < 0 || at >= len(d.index) {
		return false
	}
	sp := d.index[at]
	return !sp.gap && sp.block >= 0 && sp.block < len(d.blocks) && d.blocks[sp.block].Kind == Raw
}

// Insert 在 at 插入文本。换行会拆成新块。落在 Raw 占位上时文档不变。
func (d *Document) Insert(at int, text string) Selection {
	at = d.clampAt(at)
	if text == "" || d.rawCaret(at) || (d.blocks[d.BlockIndexAt(at)].Kind == TableBlock && strings.ContainsAny(text, "\n\t\r")) {
		return Selection{Start: at, End: at}
	}
	if d.InlineMathOrigin(at) >= 0 && (strings.Contains(text, "$") || strings.ContainsAny(text, "\n\r")) {
		return Selection{Start: at, End: at}
	}
	marks, link := d.typingStyle(at)
	d.rememberType(Selection{Start: at, End: at})
	parts := strings.Split(text, "\n")
	p := at
	for i, part := range parts {
		if i > 0 {
			p = d.splitAt(p)
		}
		if part != "" {
			p = d.insertPlain(p, part, marks, link)
			if i+1 < len(parts) {
				d.reindex()
			}
		}
	}
	d.reindex()
	return d.noteAfter(Selection{Start: p, End: p})
}

func (d *Document) insertPlain(at int, text string, marks Mark, link *Link) int {
	bi := d.BlockIndexAt(at)
	if bi < 0 || bi >= len(d.blocks) {
		return at
	}
	b := &d.blocks[bi]
	start, _ := d.blockRange(bi)
	local := at - start
	if local < 0 {
		local = 0
	}
	switch b.Kind {
	case ReferenceDef:
		nb := editBlock{Block: Block{Kind: Paragraph, Runs: []Run{{Text: text}}}, dirty: true}
		d.blocks = insertEdit(d.blocks, bi, nb)
		d.reindex()
		ns, _ := d.blockRange(bi)
		return ns + utf8.RuneCountInString(text)
	case Image, Horizontal, Raw:
		nb := editBlock{Block: Block{Kind: Paragraph, Runs: []Run{{Text: text}}}, dirty: true}
		d.blocks = insertEdit(d.blocks, bi+1, nb)
		d.reindex()
		ns, _ := d.blockRange(bi + 1)
		return ns + utf8.RuneCountInString(text)
	case Code:
		rs := []rune(b.Code)
		if local > len(rs) {
			local = len(rs)
		}
		b.Code = string(rs[:local]) + text + string(rs[local:])
		b.dirty = true
		return at + utf8.RuneCountInString(text)
	case TableBlock:
		return d.insertTableText(bi, at, text, marks, link)
	default:
		b.Runs = insertRuns(b.Runs, local, text, marks, link)
		b.dirty = true
		return at + utf8.RuneCountInString(text)
	}
}

func (d *Document) linkOf(at int) *Link {
	if at < 0 || at >= len(d.index) {
		return nil
	}
	sp := d.index[at]
	if sp.gap || sp.run < 0 {
		return nil
	}
	runs := d.runsAt(sp)
	if runs == nil || sp.run >= len(runs) {
		return nil
	}
	return cloneLink(runs[sp.run].Link)
}

// styleAt 返回这个 rune 自身的样式，供替换继承命中处而不是它左边。
func (d *Document) styleAt(at int) (Mark, *Link) {
	if at < 0 || at >= len(d.index) {
		return 0, nil
	}
	return d.marksOf(at), d.linkOf(at)
}

// typingStyle 取插入点应继承的样式。待输入格式优先于左侧字符。
func (d *Document) typingStyle(at int) (Mark, *Link) {
	marks := Mark(0)
	var link *Link
	bi := d.BlockIndexAt(at)
	inherit := at > 0 && d.index[at-1].block == bi && !d.index[at-1].gap
	if d.blocks[bi].Kind == TableBlock {
		_, local := d.tableCaret(bi, at)
		inherit = inherit && local > 0
	}
	if inherit {
		marks = d.marksOf(at - 1)
		link = d.linkOf(at - 1)
		// 公式右侧继续输入的是普通正文，只有落在公式内部才延续。
		if marks&MarkMath != 0 && (at >= len(d.index) || d.index[at].gap || d.index[at].block != bi || d.marksOf(at)&MarkMath == 0) {
			marks &^= MarkMath
		}
	}
	if d.pending != nil && d.pending.at == at {
		marks = (marks &^ d.pending.set) | (d.pending.marks & d.pending.set)
		if d.pending.hasL {
			link = d.pending.link
		}
	}
	return marks, cloneLink(link)
}

// insertTableText 把文本写入 at 所在单元格。
// tableCaret 按整个单元格计算位置，包括空单元格和分隔符前的行尾。
func (d *Document) tableCaret(bi, at int) (cell, local int) {
	b := &d.blocks[bi]
	if b.Table == nil {
		return -1, 0
	}
	pos, _ := d.blockRange(bi)
	cell = 0
	for ri, row := range b.Table.Rows {
		if ri > 0 {
			pos++
		}
		for ci, c := range row {
			if ci > 0 {
				pos++
			}
			n := runCount(c.Runs)
			if at >= pos && at <= pos+n {
				return cell, at - pos
			}
			pos += n
			cell++
		}
	}
	return -1, 0
}

func (d *Document) insertTableText(bi, at int, text string, marks Mark, link *Link) int {
	b := &d.blocks[bi]
	cell, local := d.tableCaret(bi, at)
	if cell < 0 {
		return at
	}
	runs := d.cellRuns(b, cell)
	d.setCellRuns(b, cell, insertRuns(runs, local, text, marks, link))
	b.dirty = true
	return at + utf8.RuneCountInString(text)
}

func insertRuns(runs []Run, local int, text string, marks Mark, link *Link) []Run {
	if local < 0 {
		local = 0
	}
	if len(runs) == 0 {
		return []Run{{Text: text, Marks: marks, Link: cloneLink(link)}}
	}
	off := 0
	for i := range runs {
		rs := []rune(runs[i].Text)
		if local <= off+len(rs) {
			at := local - off
			head, tail := string(rs[:at]), string(rs[at:])
			// 调用方已结合当前位置与待输入格式，新文字必须使用解析后的样式。
			mid := Run{Text: text, Marks: marks, Link: cloneLink(link)}
			var next []Run
			next = append(next, runs[:i]...)
			if head != "" {
				next = append(next, Run{Text: head, Marks: runs[i].Marks, Link: cloneLink(runs[i].Link), Image: cloneInlineImage(runs[i].Image)})
			}
			next = append(next, mid)
			if tail != "" {
				next = append(next, Run{Text: tail, Marks: runs[i].Marks, Link: cloneLink(runs[i].Link), Image: cloneInlineImage(runs[i].Image)})
			}
			next = append(next, runs[i+1:]...)
			return mergeRuns(next)
		}
		off += len(rs)
	}
	return mergeRuns(append(runs, Run{Text: text, Marks: marks, Link: cloneLink(link)}))
}

func insertEdit(blocks []editBlock, at int, b editBlock) []editBlock {
	if at < 0 {
		at = 0
	}
	if at > len(blocks) {
		at = len(blocks)
	}
	blocks = append(blocks, editBlock{})
	copy(blocks[at+1:], blocks[at:])
	blocks[at] = b
	return blocks
}

func (d *Document) splitAt(at int) int {
	bi := d.BlockIndexAt(at)
	b := &d.blocks[bi]
	start, _ := d.blockRange(bi)
	if b.Kind == Raw || b.Kind == Image || b.Kind == Horizontal || b.Kind == TableBlock {
		nb := editBlock{Block: Block{Kind: Paragraph}, dirty: true}
		d.blocks = insertEdit(d.blocks, bi+1, nb)
		d.reindex()
		ns, _ := d.blockRange(bi + 1)
		return ns
	}
	if b.Kind == Callout {
		local := max(0, min(at-start, runCount(b.Runs)))
		marks, link := d.typingStyle(at)
		b.Runs = insertRuns(b.Runs, local, "\n", marks, link)
		b.dirty = true
		d.reindex()
		return at + 1
	}
	if b.Kind == Code {
		rs := []rune(b.Code)
		local := at - start
		if local < 0 {
			local = 0
		}
		if local > len(rs) {
			local = len(rs)
		}
		b.Code = string(rs[:local]) + "\n" + string(rs[local:])
		b.dirty = true
		d.reindex()
		return at + 1
	}
	if len(b.Containers) > 0 && runCount(b.Runs) == 0 {
		d.leaveContainer(bi)
		d.reindex()
		return at
	}
	if len(b.Containers) == 0 && (b.Kind == List || b.Kind == Task) && runCount(b.Runs) == 0 {
		b.Kind = Paragraph
		b.Level = 0
		b.Ordered = false
		b.Start = 0
		b.Checked = false
		b.indent = ""
		b.dirty = true
		d.reindex()
		return at
	}
	rs := []rune(plainRuns(b.Runs))
	local := at - start
	if local < 0 {
		local = 0
	}
	if local > len(rs) {
		local = len(rs)
	}
	tail := sliceRuns(b.Runs, local, len(rs))
	b.Runs = sliceRuns(b.Runs, 0, local)
	b.dirty = true
	kind, level := b.Kind, b.Level
	if kind == Heading {
		kind, level = Paragraph, 0
	}
	nextStart := 0
	if b.Ordered {
		nextStart = max(1, b.Start) + 1
	}
	nb := editBlock{Block: Block{Kind: kind, Level: level, Ordered: b.Ordered, Start: nextStart, Runs: tail}, dirty: true, gap: b.gap, indent: b.indent}
	b.gap = ""
	nb.group = b.group
	nb.Containers = append([]Container(nil), b.Containers...)
	nb.Footnote = b.Footnote
	nb.source = trailingLineBreak(b.source)
	if ci := listContext(*b); ci >= 0 && (b.Kind == List || b.Kind == Task) {
		// 首段拆成新项，原项的续段留在原项，避免被重新归入新项。
		ctx := nb.Containers[ci]
		ctx.ID, ctx.Start, ctx.Checked = d.nextContainerID(), ctx.Start+1, false
		nb.Containers[ci] = ctx
		nb.Checked = false
		insertAt := bi + 1
		if local == len(rs) {
			for insertAt < len(d.blocks) && len(d.blocks[insertAt].Containers) > ci && d.blocks[insertAt].Containers[ci].ID == b.Containers[ci].ID {
				insertAt++
			}
		}
		if insertAt > bi+1 {
			nb.gap = d.blocks[insertAt-1].gap
			d.blocks[insertAt-1].gap = ""
		}
		d.dirtyGroup(bi)
		d.blocks = insertEdit(d.blocks, insertAt, nb)
		d.reindex()
		ns, _ := d.blockRange(insertAt)
		return ns
	}
	if b.group != 0 {
		b.source = trailingLineBreak(b.source)
		d.dirtyGroup(bi)
	} else {
		b.source = ""
	}
	d.blocks = insertEdit(d.blocks, bi+1, nb)
	d.reindex()
	ns, _ := d.blockRange(bi + 1)
	return ns
}

func plainRuns(runs []Run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

func sliceRuns(runs []Run, from, to int) []Run {
	if from < 0 {
		from = 0
	}
	var out []Run
	off := 0
	for _, r := range runs {
		rs := []rune(r.Text)
		n := len(rs)
		a, z := off, off+n
		if z > from && a < to {
			if a < from {
				a = from
			}
			if z > to {
				z = to
			}
			out = append(out, Run{Text: string(rs[a-off : z-off]), Marks: r.Marks, Link: cloneLink(r.Link), Image: cloneInlineImage(r.Image)})
		}
		off += n
	}
	return mergeRuns(out)
}

// Split 在 at 处换行。
func (d *Document) Split(at int) Selection {
	at = d.clampAt(at)
	if d.rawCaret(at) || d.InlineMathOrigin(at) >= 0 || d.blocks[d.BlockIndexAt(at)].Kind == TableBlock {
		return Selection{Start: at, End: at}
	}
	d.remember(Selection{Start: at, End: at})
	p := d.splitAt(at)
	return d.noteAfter(Selection{Start: p, End: p})
}

// Join 把 at 所在块并入前一块。
func (d *Document) Join(at int) Selection {
	at = d.clampAt(at)
	bi := d.BlockIndexAt(at)
	if bi <= 0 {
		return Selection{Start: at, End: at}
	}
	prev, cur := &d.blocks[bi-1], &d.blocks[bi]
	if !textKind(prev.Kind) || !textKind(cur.Kind) {
		return Selection{Start: at, End: at}
	}
	d.remember(Selection{Start: at, End: at})
	prev.Runs = mergeRuns(append(cloneRuns(prev.Runs), cur.Runs...))
	prev.dirty = true
	d.blocks = append(d.blocks[:bi], d.blocks[bi+1:]...)
	d.reindex()
	if at > 0 {
		at--
	}
	return d.noteAfter(Selection{Start: at, End: at})
}

func textKind(k Kind) bool {
	return k == Paragraph || k == Heading || k == Quote || k == List || k == Task || k == Callout
}

// Delete 删除半开区间；Raw 与表格结构边界保持只读。
func (d *Document) Delete(start, end int) Selection {
	start, end = d.clampAt(start), d.clampAt(end)
	if start > end {
		start, end = end, start
	}
	if start == end {
		return Selection{Start: start, End: start}
	}
	if !d.editableRange(start, end) {
		return Selection{Start: start, End: start}
	}
	bi := d.BlockIndexAt(end)
	if end-start == 1 && bi >= 0 && start < len(d.text) && d.text[start] == '\n' && d.index[start].gap {
		blockStart, _ := d.blockRange(bi)
		if end == blockStart {
			if len(d.blocks[bi].Containers) > 0 {
				d.remember(Selection{start, end})
				d.leaveContainer(bi)
				d.reindex()
				return d.noteAfter(Selection{end, end})
			}
			leftIdx := d.index[start].block
			if leftIdx >= 0 && leftIdx < bi && textKind(d.blocks[leftIdx].Kind) && textKind(d.blocks[bi].Kind) {
				d.remember(Selection{start, end})
				left, right := &d.blocks[leftIdx], &d.blocks[bi]
				left.Runs = mergeRuns(append(cloneRuns(left.Runs), right.Runs...))
				left.gap = right.gap
				left.dirty = true
				d.blocks = append(d.blocks[:bi], d.blocks[bi+1:]...)
				d.reindex()
				return d.noteAfter(Selection{Start: start, End: start})
			}
		}
	}
	d.remember(Selection{Start: start, End: end})
	bs, be := d.blockAt(start), d.blockAt(end-1)
	if bs == be {
		d.deleteInside(bs, start, end)
		d.reindex()
		return d.noteAfter(Selection{Start: start, End: start})
	}
	for i := bs; i <= be && i < len(d.blocks); i++ {
		if d.blocks[i].group != 0 {
			d.dirtyGroup(i)
		}
	}
	left, right := &d.blocks[bs], &d.blocks[be]
	ls, _ := d.blockRange(bs)
	rs, _ := d.blockRange(be)
	rightGap := right.gap
	if textKind(left.Kind) {
		head := sliceRuns(left.Runs, 0, start-ls)
		if textKind(right.Kind) {
			tail := sliceRuns(right.Runs, end-rs, runCount(right.Runs))
			left.Runs = mergeRuns(append(head, tail...))
			left.gap = rightGap
			left.dirty = true
			d.blocks = append(d.blocks[:bs+1], d.blocks[be+1:]...)
		} else if right.Kind == Code {
			codeRS := []rune(right.Code)
			cut := max(0, min(end-rs, len(codeRS)))
			left.Runs = head
			left.dirty = true
			if cut < len(codeRS) {
				right.Code = string(codeRS[cut:])
				right.dirty = true
				d.blocks = append(d.blocks[:bs+1], d.blocks[be:]...)
			} else {
				left.gap = rightGap
				d.blocks = append(d.blocks[:bs+1], d.blocks[be+1:]...)
			}
		} else {
			left.Runs = head
			left.gap = rightGap
			left.dirty = true
			d.blocks = append(d.blocks[:bs+1], d.blocks[be+1:]...)
		}
		if bs < len(d.blocks) && d.blocks[bs].group != 0 {
			d.dirtyGroup(bs)
		}
	} else {
		keepLeft := true
		switch left.Kind {
		case Code:
			codeRS := []rune(left.Code)
			cut := max(0, min(start-ls, len(codeRS)))
			left.Code = string(codeRS[:cut])
			left.dirty = true
		case Image, Horizontal:
			if start <= ls {
				keepLeft = false
			}
		}
		keepRight := false
		if textKind(right.Kind) {
			tail := sliceRuns(right.Runs, end-rs, runCount(right.Runs))
			if len(tail) > 0 || keepLeft {
				right.Runs = tail
				right.dirty = true
				keepRight = true
			}
		} else if right.Kind == Code {
			codeRS := []rune(right.Code)
			cut := max(0, min(end-rs, len(codeRS)))
			if cut < len(codeRS) {
				right.Code = string(codeRS[cut:])
				right.dirty = true
				keepRight = true
			}
		}
		if keepLeft && !keepRight {
			left.gap = rightGap
		}
		if !keepLeft && !keepRight && bs > 0 {
			d.blocks[bs-1].gap = rightGap
		}
		headEnd := bs + 1
		if !keepLeft {
			headEnd = bs
		}
		tailStart := be + 1
		if keepRight {
			tailStart = be
		}
		d.blocks = append(d.blocks[:headEnd], d.blocks[tailStart:]...)
	}
	if len(d.blocks) == 0 {
		d.blocks = []editBlock{{Block: Block{Kind: Paragraph}, dirty: true}}
	}
	d.reindex()
	return d.noteAfter(Selection{Start: start, End: start})
}

func (d *Document) blockAt(at int) int {
	if at < 0 {
		return 0
	}
	if at >= len(d.index) {
		for i := len(d.blocks) - 1; i >= 0; i-- {
			if d.blocks[i].Kind != ReferenceDef {
				return i
			}
		}
		if len(d.blocks) == 0 {
			return 0
		}
		return len(d.blocks) - 1
	}
	return d.index[at].block
}

func runCount(runs []Run) int {
	n := 0
	for _, r := range runs {
		n += utf8.RuneCountInString(r.Text)
	}
	return n
}

func (d *Document) deleteInside(bi, start, end int) {
	if bi < 0 || bi >= len(d.blocks) {
		return
	}
	b := &d.blocks[bi]
	s0, _ := d.blockRange(bi)
	switch b.Kind {
	case Raw, Image, Horizontal:
		gap := b.gap
		if b.group != 0 {
			d.dirtyGroup(bi)
		}
		d.blocks = append(d.blocks[:bi], d.blocks[bi+1:]...)
		if len(d.blocks) == 0 {
			d.blocks = []editBlock{{Block: Block{Kind: Paragraph}, dirty: true}}
		} else if bi == len(d.blocks) && bi > 0 {
			d.blocks[bi-1].gap = gap
		}
	case TableBlock:
		cell, local := d.tableCaret(bi, start)
		if cell >= 0 {
			d.setCellRuns(b, cell, deleteRunRange(d.cellRuns(b, cell), local, local+end-start))
			b.dirty = true
		}
	case Code:
		rs := []rune(b.Code)
		a, z := start-s0, end-s0
		if a < 0 {
			a = 0
		}
		if z > len(rs) {
			z = len(rs)
		}
		b.Code = string(rs[:a]) + string(rs[z:])
		b.dirty = true
	default:
		b.Runs = deleteRunRange(b.Runs, start-s0, end-s0)
		b.dirty = true
	}
}

func deleteRunRange(runs []Run, from, to int) []Run {
	var out []Run
	off := 0
	for _, r := range runs {
		var keep []rune
		for _, ch := range r.Text {
			if off < from || off >= to {
				keep = append(keep, ch)
			}
			off++
		}
		if len(keep) > 0 {
			out = append(out, Run{Text: string(keep), Marks: r.Marks, Link: cloneLink(r.Link), Image: cloneInlineImage(r.Image)})
		}
	}
	return mergeRuns(out)
}

// SetBlock 改变光标所在块的类型。
func (d *Document) SetBlock(sel Selection, kind Kind, level int) {
	bi := d.BlockIndexAt(d.clampAt(sel.Start))
	if bi < 0 || bi >= len(d.blocks) || (!textKind(d.blocks[bi].Kind) && d.blocks[bi].Kind != Code) || (!textKind(kind) && kind != Code) {
		return
	}
	if d.blocks[bi].Kind == kind && d.blocks[bi].Level == level {
		return
	}
	d.remember(sel)
	if kind == Code {
		d.blocks[bi].Code = plainRuns(d.blocks[bi].Runs)
		d.blocks[bi].Runs = nil
	} else if d.blocks[bi].Kind == Code {
		d.blocks[bi].Runs = []Run{{Text: d.blocks[bi].Code}}
		d.blocks[bi].Code = ""
	}
	b := &d.blocks[bi]
	if ci := listContext(*b); ci >= 0 {
		if kind == List || kind == Task {
			id := b.Containers[ci].ID
			for j := range d.blocks {
				if len(d.blocks[j].Containers) > ci && d.blocks[j].Containers[ci].ID == id {
					d.blocks[j].Containers[ci].Kind = kind
					if kind == Task {
						d.blocks[j].Containers[ci].Ordered = false
					} else {
						d.blocks[j].Containers[ci].Checked = false
					}
					refreshContainerBlock(&d.blocks[j])
					d.blocks[j].dirty = true
				}
			}
		} else {
			b.Containers = append(append([]Container(nil), b.Containers[:ci]...), b.Containers[ci+1:]...)
			for k := range b.Containers {
				b.Containers[k].Level = k + 1
			}
			b.Kind = kind
			b.Level = level
			b.Ordered = false
			b.Checked = false
			b.indent = ""
		}
		d.dirtyGroup(bi)
		d.reindex()
		return
	}
	b.Kind = kind
	b.Level = level
	if kind != List {
		b.Ordered = false
	}
	if kind != Task {
		b.Checked = false
	}
	if kind != List && kind != Task {
		b.indent = ""
	}
	b.dirty = true
	d.reindex()
}

// SetList 把光标所在块转为无序或有序列表，整个操作是一步撤销。
func (d *Document) SetList(sel Selection, level int, ordered bool) {
	bi := d.BlockIndexAt(d.clampAt(sel.Start))
	if bi < 0 || bi >= len(d.blocks) || (!textKind(d.blocks[bi].Kind) && d.blocks[bi].Kind != Code) {
		return
	}
	b := &d.blocks[bi]
	if b.Kind == List && b.Level == level && b.Ordered == ordered {
		return
	}
	d.remember(sel)
	if b.Kind == Code {
		b.Runs = []Run{{Text: b.Code}}
		b.Code = ""
	}
	if ci := listContext(*b); ci >= 0 {
		id := b.Containers[ci].ID
		for j := range d.blocks {
			if len(d.blocks[j].Containers) > ci && d.blocks[j].Containers[ci].ID == id {
				d.blocks[j].Containers[ci].Kind = List
				d.blocks[j].Containers[ci].Ordered = ordered
				d.blocks[j].Containers[ci].Checked = false
				refreshContainerBlock(&d.blocks[j])
				d.blocks[j].dirty = true
			}
		}
		d.dirtyGroup(bi)
		d.reindex()
		return
	}
	b.Kind = List
	b.Level = level
	b.Ordered = ordered
	b.Checked = false
	b.dirty = true
	d.reindex()
}

// SetOrdered 标记列表是否有序。
func (d *Document) SetOrdered(blockIndex int, ordered bool) {
	if blockIndex < 0 || blockIndex >= len(d.blocks) || d.blocks[blockIndex].Kind != List {
		return
	}
	if d.blocks[blockIndex].Ordered == ordered {
		return
	}
	at, _ := d.blockRange(blockIndex)
	d.remember(Selection{Start: at, End: at})
	d.blocks[blockIndex].Ordered = ordered
	if ci := listContext(d.blocks[blockIndex]); ci >= 0 {
		id := d.blocks[blockIndex].Containers[ci].ID
		for j := range d.blocks {
			if len(d.blocks[j].Containers) > ci && d.blocks[j].Containers[ci].ID == id {
				d.blocks[j].Containers[ci].Ordered = ordered
				refreshContainerBlock(&d.blocks[j])
				d.blocks[j].dirty = true
			}
		}
		d.dirtyGroup(blockIndex)
	}
	d.blocks[blockIndex].dirty = true
	d.invalidateCache()
}

// SetChecked 设置任务是否完成。
func (d *Document) SetChecked(blockIndex int, checked bool) {
	if blockIndex < 0 || blockIndex >= len(d.blocks) || d.blocks[blockIndex].Kind != Task {
		return
	}
	if d.blocks[blockIndex].Checked == checked {
		return
	}
	at, _ := d.blockRange(blockIndex)
	d.remember(Selection{Start: at, End: at})
	d.blocks[blockIndex].Checked = checked
	if ci := listContext(d.blocks[blockIndex]); ci >= 0 {
		id := d.blocks[blockIndex].Containers[ci].ID
		for j := range d.blocks {
			for k := range d.blocks[j].Containers {
				if d.blocks[j].Containers[k].ID == id {
					d.blocks[j].Containers[k].Checked = checked
					d.blocks[j].dirty = true
				}
			}
		}
	}
	d.blocks[blockIndex].dirty = true
	d.invalidateCache()
}

// InsertImage 在光标所在块之后插入图片块。
func (d *Document) InsertImage(at int, alt, url string) Selection {
	at = d.clampAt(at)
	d.remember(Selection{Start: at, End: at})
	bi := d.BlockIndexAt(at)
	d.splitGroupAfter(bi)
	nb := editBlock{Block: Block{Kind: Image, Alt: alt, URL: url}, dirty: true}
	d.blocks = insertEdit(d.blocks, bi+1, nb)
	d.reindex()
	ns, ne := d.blockRange(bi + 1)
	if ne <= ns {
		ne = ns + 1
	}
	return d.noteAfter(Selection{Start: ns, End: ne})
}

// SliceMarkdown 把选区写成可粘贴的 Markdown。
func (d *Document) SliceMarkdown(sel Selection) string {
	if sel.Start > sel.End {
		sel.Start, sel.End = sel.End, sel.Start
	}
	sel.Start, sel.End = d.clampAt(sel.Start), d.clampAt(sel.End)
	if sel.Start == sel.End {
		return ""
	}
	bs, be := d.blockAt(sel.Start), d.blockAt(sel.End-1)
	if bs == be {
		b := &d.blocks[bs]
		s0, _ := d.blockRange(bs)
		if textKind(b.Kind) {
			var buf strings.Builder
			writeRunsMD(&buf, sliceRuns(b.Runs, sel.Start-s0, sel.End-s0))
			return buf.String()
		}
		if b.Kind == Image || b.Kind == Horizontal || b.Kind == Raw {
			var buf strings.Builder
			writeBlockMD(&buf, b)
			return buf.String()
		}
		return string(d.text[sel.Start:sel.End])
	}
	var parts []string
	for i := bs; i <= be && i < len(d.blocks); i++ {
		bl := d.blocks[i]
		if bl.Kind == ReferenceDef {
			continue
		}
		s0, e0 := d.blockRange(i)
		var part strings.Builder
		partialStart := i == bs && sel.Start > s0
		partialEnd := i == be && sel.End < e0
		if partialStart || partialEnd {
			switch {
			case textKind(bl.Kind):
				from, to := 0, runCount(bl.Runs)
				if partialStart {
					from = sel.Start - s0
				}
				if partialEnd {
					to = sel.End - s0
				}
				runs := sliceRuns(bl.Runs, from, to)
				if len(runs) == 0 {
					continue
				}
				writeRunsMD(&part, runs)
			case bl.Kind == Code:
				rs := []rune(bl.Code)
				from, to := 0, len(rs)
				if partialStart {
					from = min(max(0, sel.Start-s0), len(rs))
				}
				if partialEnd {
					to = min(max(0, sel.End-s0), len(rs))
				}
				if from >= to {
					continue
				}
				part.WriteString(string(rs[from:to]))
			default:
				if partialStart || (partialEnd && sel.End <= s0) {
					continue
				}
				writeBlockMD(&part, &bl)
			}
		} else {
			writeBlockMD(&part, &bl)
		}
		if s := part.String(); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

// Paste 在 at 粘贴 Markdown 片段。
func (d *Document) Paste(at int, markdown string) Selection {
	at = d.clampAt(at)
	if markdown == "" || d.rawCaret(at) {
		return Selection{at, at}
	}
	bi := d.BlockIndexAt(at)
	if d.blocks[bi].Kind == Code {
		return d.Insert(at, markdown)
	}
	frag := Parse(markdown)
	if d.blocks[bi].Kind == TableBlock {
		if strings.ContainsAny(markdown, "\n\r\t") {
			return Selection{at, at}
		}
		return d.Insert(at, frag.Text())
	}
	if !textKind(d.blocks[bi].Kind) {
		// 落在图片或分隔线等非文本块上时，将粘贴内容插在其后（ReferenceDef 插在其前）。
		d.remember(Selection{at, at})
		pieces := cloneEdit(frag.blocks)
		d.remapFragmentIDs(pieces)
		insertAt := bi + 1
		if d.blocks[bi].Kind == ReferenceDef {
			insertAt = bi
		} else {
			d.splitGroupAfter(bi)
		}
		for i := range pieces {
			if pieces[i].Kind != Raw {
				pieces[i].dirty = true
				pieces[i].source = "\n"
			}
			pieces[i].gap = "\n"
		}
		last := len(pieces) - 1
		pieces[last].gap = d.blocks[bi].gap
		if d.blocks[bi].Kind != ReferenceDef {
			if !strings.HasSuffix(d.blocks[bi].source, "\n") && !strings.HasSuffix(d.blocks[bi].gap, "\n") {
				d.blocks[bi].gap = "\n\n"
			} else if d.blocks[bi].gap == "" {
				d.blocks[bi].gap = "\n"
			}
		}
		next := append([]editBlock(nil), d.blocks[:insertAt]...)
		next = append(next, pieces...)
		next = append(next, d.blocks[insertAt:]...)
		d.blocks = next
		d.reindex()
		pos, _ := d.blockRange(insertAt + last)
		caretLocal := d.blockTextLength(d.blocks[insertAt+last])
		return d.noteAfter(Selection{pos + caretLocal, pos + caretLocal})
	}
	start, _ := d.blockRange(bi)
	local := at - start
	original := d.blocks[bi]
	head := sliceRuns(original.Runs, 0, local)
	tail := sliceRuns(original.Runs, local, runCount(original.Runs))
	d.remember(Selection{at, at})
	pieces := cloneEdit(frag.blocks)
	d.remapFragmentIDs(pieces)
	firstPara := pieces[0].Kind == Paragraph
	lastPara := pieces[len(pieces)-1].Kind == Paragraph
	// 普通段落的首尾与插入位置相接；复杂块保留独立源码。
	if firstPara {
		pieces[0].Runs = mergeRuns(append(head, pieces[0].Runs...))
		pieces[0].Kind = original.Kind
		pieces[0].Level = original.Level
		pieces[0].Ordered = original.Ordered
		pieces[0].Start = original.Start
		pieces[0].Checked = original.Checked
		pieces[0].Callout = cloneBlock(original.Block).Callout
		pieces[0].Containers = append([]Container(nil), original.Containers...)
		pieces[0].group = original.group
		pieces[0].Footnote = original.Footnote
		pieces[0].indent = original.indent
		pieces[0].dirty = true
	} else if len(head) > 0 {
		prefix := original
		prefix.Runs = head
		prefix.source = ""
		prefix.gap = ""
		prefix.dirty = true
		pieces = append([]editBlock{prefix}, pieces...)
	}
	last := len(pieces) - 1
	caretLocal := d.blockTextLength(pieces[last])
	if lastPara {
		pieces[last].Runs = mergeRuns(append(pieces[last].Runs, tail...))
		if last > 0 && len(original.Containers) > 0 {
			pieces[last].Containers = append([]Container(nil), original.Containers...)
			pieces[last].group = original.group
			pieces[last].Footnote = original.Footnote
			pieces[last].indent = original.indent
		}
		pieces[last].dirty = true
	} else if len(tail) > 0 {
		suffix := original
		suffix.Runs = tail
		suffix.source = ""
		suffix.gap = original.gap
		suffix.dirty = true
		pieces = append(pieces, suffix)
	}
	if len(pieces) == 1 && firstPara {
		pieces[0].source = trailingLineBreak(original.source)
	}
	pieces[len(pieces)-1].gap = original.gap
	origGroup := original.group
	if origGroup != 0 {
		d.dirtyGroup(bi)
	}
	next := append([]editBlock(nil), d.blocks[:bi]...)
	next = append(next, pieces...)
	next = append(next, d.blocks[bi+1:]...)
	d.blocks = next
	if origGroup != 0 {
		broken := false
		for k := bi; k < bi+len(pieces); k++ {
			if d.blocks[k].group != origGroup {
				broken = true
				break
			}
		}
		if broken {
			newGroup := d.nextGroupID()
			sawBreak := false
			for k := bi; k < len(d.blocks); k++ {
				if k < bi+len(pieces) && d.blocks[k].group != origGroup {
					sawBreak = true
					continue
				}
				if sawBreak && d.blocks[k].group == origGroup {
					d.blocks[k].group = newGroup
					d.blocks[k].dirty = true
				} else if k >= bi+len(pieces) && d.blocks[k].group != origGroup {
					break
				}
			}
		}
	}
	d.reindex()
	pos, _ := d.blockRange(bi + last)
	return d.noteAfter(Selection{pos + caretLocal, pos + caretLocal})
}

func (d *Document) blockTextLength(b editBlock) int {
	switch b.Kind {
	case Raw, Image, Horizontal:
		return 1
	case Code:
		return utf8.RuneCountInString(b.Code)
	case TableBlock:
		return tableRuneLen(b.Table)
	default:
		return runCount(b.Runs)
	}
}

// Replace 原子替换选区；结构边界与 Raw 上的替换保持原文。
func (d *Document) Replace(sel Selection, text string) Selection {
	if d.blocks[d.BlockIndexAt(d.clampAt(sel.Start))].Kind == TableBlock && strings.ContainsAny(text, "\n\r\t") {
		return sel
	}
	return d.atomicEdit(sel, func(at int) Selection { return d.Insert(at, text) })
}

// PasteSelection 原子替换选区并粘贴 Markdown。
func (d *Document) PasteSelection(sel Selection, markdown string) Selection {
	if d.blocks[d.BlockIndexAt(d.clampAt(sel.Start))].Kind == TableBlock && strings.ContainsAny(markdown, "\n\r\t") {
		return sel
	}
	return d.atomicEdit(sel, func(at int) Selection { return d.Paste(at, markdown) })
}

// InsertLinkSelection 原子替换选区并给新文本设置链接。
func (d *Document) InsertLinkSelection(sel Selection, label, url string) Selection {
	return d.atomicEdit(sel, func(at int) Selection {
		end := d.Insert(at, label)
		d.SetLink(Selection{Start: at, End: end.End}, &Link{URL: url})
		return end
	})
}

func (d *Document) atomicEdit(sel Selection, action func(int) Selection) Selection {
	sel.Start, sel.End = d.clampAt(sel.Start), d.clampAt(sel.End)
	if sel.Start > sel.End {
		sel.Start, sel.End = sel.End, sel.Start
	}
	if d.rawCaret(sel.Start) || !d.editableRange(sel.Start, sel.End) {
		return sel
	}
	before := cloneEdit(d.blocks)
	oldUndo := append([]snapshot(nil), d.undo...)
	oldRedo := append([]snapshot(nil), d.redo...)
	oldClean := d.clean
	beforeRunes := len(d.text)
	revBefore := d.Revision()
	d.coalesce = coalesceNone
	if sel.Start != sel.End {
		d.Delete(sel.Start, sel.End)
	}
	result := action(sel.Start)
	if d.Revision() == revBefore {
		return result
	}
	d.undo = append(oldUndo, snapshot{blocks: before, sel: sel, runes: beforeRunes})
	d.trimUndo()
	d.redo = nil
	d.coalesce = coalesceNone
	d.after = result
	// 拒绝的操作不应留下撤销或脏标记。
	var beforeMD Document
	beforeMD.blocks = before
	beforeMD.prefix = d.prefix
	if d.Markdown() == beforeMD.Markdown() {
		d.undo = oldUndo
		d.redo = oldRedo
		d.clean = oldClean
	}
	return result
}

// InsertParagraphAfter 在指定块后插入空段落，供退出代码、表格与只读占位使用。
func (d *Document) InsertParagraphAfter(blockIndex int) Selection {
	if blockIndex < 0 || blockIndex >= len(d.blocks) {
		return d.after
	}
	_, end := d.blockRange(blockIndex)
	d.remember(Selection{end, end})
	d.splitGroupAfter(blockIndex)
	// 新段落需要独立空行，围栏与 Raw 的原始片段保持不变。
	b := &d.blocks[blockIndex]
	if !strings.HasSuffix(b.gap, "\n\n") {
		if strings.HasSuffix(b.source, "\n") || strings.HasSuffix(b.gap, "\n") {
			b.gap += "\n"
		} else {
			b.gap += "\n\n"
		}
	}
	d.blocks = insertEdit(d.blocks, blockIndex+1, editBlock{Block: Block{Kind: Paragraph}, dirty: true})
	d.reindex()
	start, _ := d.blockRange(blockIndex + 1)
	return d.noteAfter(Selection{start, start})
}

// CreateParagraphAfter 使用光标位置定位要退出的块。
func (d *Document) CreateParagraphAfter(at int) Selection {
	return d.InsertParagraphAfter(d.BlockIndexAt(d.clampAt(at)))
}

func trailingLineBreak(source string) string {
	if strings.HasSuffix(source, "\r\n") {
		return "\r\n"
	}
	if strings.HasSuffix(source, "\n") {
		return "\n"
	}
	return ""
}
