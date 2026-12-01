package richtext

import (
	"unicode/utf8"
)

// ToggleMark 切换一种行内样式。折叠光标只记录待输入格式。
func (d *Document) ToggleMark(sel Selection, mark Mark) {
	if sel.Start > sel.End {
		sel.Start, sel.End = sel.End, sel.Start
	}
	sel.Start, sel.End = d.clampAt(sel.Start), d.clampAt(sel.End)
	if sel.Start == sel.End {
		if d.InlineMathOrigin(sel.Start) >= 0 {
			return
		}
		base, _ := d.typingStyle(sel.Start)
		next := base ^ mark
		// 只记录被切换的那一位，其余样式留给插入时从左侧继承。
		if d.pending == nil || d.pending.at != sel.Start {
			d.pending = &pendingMark{at: sel.Start}
		}
		d.pending.marks = next
		d.pending.set |= mark
		d.coalesce = coalesceNone
		return
	}
	bs, be := d.blockAt(sel.Start), d.blockAt(sel.End-1)
	if bs == be && d.blocks[bs].Kind == TableBlock {
		b := &d.blocks[bs]
		cell, local := d.tableCaret(bs, sel.Start)
		runs := d.cellRuns(b, cell)
		n := sel.End - sel.Start
		if cell < 0 || n <= 0 || n > runCount(runs)-local {
			return
		}
		from, to := local, local+n
		if !runsHaveNonMath(runs, from, to) {
			return
		}
		d.remember(sel)
		all := runsHaveMark(runs, from, to, mark)
		d.setCellRuns(b, cell, mapMarks(runs, from, to, func(m Mark) Mark {
			if all {
				return m &^ mark
			}
			return m | mark
		}))
		b.dirty = true
		d.reindex()
		return
	}
	all := true
	hasEditable := false
	for bi := bs; bi <= be && bi < len(d.blocks); bi++ {
		b := &d.blocks[bi]
		if !textKind(b.Kind) {
			continue
		}
		s0, e0 := d.blockRange(bi)
		from, to := max(sel.Start, s0)-s0, min(sel.End, e0)-s0
		if from >= to || !runsHaveNonMath(b.Runs, from, to) {
			continue
		}
		hasEditable = true
		if !runsHaveMark(b.Runs, from, to, mark) {
			all = false
			break
		}
	}
	if !hasEditable {
		return
	}
	d.remember(sel)
	for bi := bs; bi <= be && bi < len(d.blocks); bi++ {
		b := &d.blocks[bi]
		if !textKind(b.Kind) {
			continue
		}
		s0, e0 := d.blockRange(bi)
		from, to := max(sel.Start, s0)-s0, min(sel.End, e0)-s0
		if from >= to {
			continue
		}
		b.Runs = mapMarks(b.Runs, from, to, func(m Mark) Mark {
			if all {
				return m &^ mark
			}
			return m | mark
		})
		b.dirty = true
	}
	d.reindex()
}

func runsHaveNonMath(runs []Run, from, to int) bool {
	off := 0
	for _, r := range runs {
		n := utf8.RuneCountInString(r.Text)
		if off < to && off+n > from && r.Marks&MarkMath == 0 {
			return true
		}
		off += n
	}
	return false
}

func runsHaveMark(runs []Run, from, to int, mark Mark) bool {
	off := 0
	for _, r := range runs {
		n := utf8.RuneCountInString(r.Text)
		if off < to && off+n > from && r.Marks&MarkMath == 0 && r.Marks&mark == 0 {
			return false
		}
		off += n
	}
	return true
}

func mapMarks(runs []Run, from, to int, fn func(Mark) Mark) []Run {
	var out []Run
	off := 0
	for _, r := range runs {
		rs := []rune(r.Text)
		n := len(rs)
		if off >= to || off+n <= from || r.Marks&MarkMath != 0 {
			out = append(out, r)
			off += n
			continue
		}
		if off < from {
			out = append(out, Run{Text: string(rs[:from-off]), Marks: r.Marks, Link: cloneLink(r.Link), Image: cloneInlineImage(r.Image)})
		}
		a, z := max(off, from), min(off+n, to)
		out = append(out, Run{Text: string(rs[a-off : z-off]), Marks: fn(r.Marks), Link: cloneLink(r.Link), Image: cloneInlineImage(r.Image)})
		if off+n > to {
			out = append(out, Run{Text: string(rs[to-off:]), Marks: r.Marks, Link: cloneLink(r.Link), Image: cloneInlineImage(r.Image)})
		}
		off += n
	}
	return mergeRuns(out)
}

// SetLink 设置或取消选区链接。
func (d *Document) SetLink(sel Selection, link *Link) {
	if sel.Start > sel.End {
		sel.Start, sel.End = sel.End, sel.Start
	}
	sel.Start, sel.End = d.clampAt(sel.Start), d.clampAt(sel.End)
	if sel.Start == sel.End {
		return
	}
	bi := d.blockAt(sel.Start)
	if bi != d.blockAt(sel.End-1) {
		return
	}
	b := &d.blocks[bi]
	if b.Kind == TableBlock {
		cell, local := d.tableCaret(bi, sel.Start)
		runs := d.cellRuns(b, cell)
		n := sel.End - sel.Start
		if cell < 0 || n <= 0 || n > runCount(runs)-local || !runsHaveNonMath(runs, local, local+n) {
			return
		}
		d.remember(sel)
		d.setCellRuns(b, cell, mapLink(runs, local, local+n, link))
		b.dirty = true
		d.reindex()
		return
	}
	if !textKind(b.Kind) {
		return
	}
	s0, _ := d.blockRange(bi)
	if !runsHaveNonMath(b.Runs, sel.Start-s0, sel.End-s0) {
		return
	}
	d.remember(sel)
	b.Runs = mapLink(b.Runs, sel.Start-s0, sel.End-s0, link)
	b.dirty = true
	d.reindex()
}

func mapLink(runs []Run, from, to int, link *Link) []Run {
	var out []Run
	off := 0
	for _, r := range runs {
		rs := []rune(r.Text)
		n := len(rs)
		if off >= to || off+n <= from || r.Marks&MarkMath != 0 {
			out = append(out, r)
			off += n
			continue
		}
		if off < from {
			out = append(out, Run{Text: string(rs[:from-off]), Marks: r.Marks, Link: cloneLink(r.Link), Image: cloneInlineImage(r.Image)})
		}
		a, z := max(off, from), min(off+n, to)
		out = append(out, Run{Text: string(rs[a-off : z-off]), Marks: r.Marks, Link: cloneLink(link), Image: cloneInlineImage(r.Image)})
		if off+n > to {
			out = append(out, Run{Text: string(rs[to-off:]), Marks: r.Marks, Link: cloneLink(r.Link), Image: cloneInlineImage(r.Image)})
		}
		off += n
	}
	return mergeRuns(out)
}
