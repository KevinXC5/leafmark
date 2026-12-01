//go:build desktoptest

package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"leafmark/internal/nativeeditor"
)

func TestDiagramPreviewBlocksBackgroundEditingAndRestoresFocus(t *testing.T) {
	app, _ := newTestApp(t)
	previous := newDocumentEditor
	newDocumentEditor = func(markdown string) documentEditor { return nativeeditor.New(markdown) }
	t.Cleanup(func() { newDocumentEditor = previous })
	app.adopt(app.files.Current(), "正文")
	editor := app.active().editor.(*nativeeditor.Editor)
	view := ui.NewTester(app.View, 1100, 760)
	editor.Focus()
	view.Frame()

	before := editor.Markdown()
	app.openDiagramPreview(editor, 0, "flowchart TD\nA-->B")
	view.Frame()
	if !app.diagramPreviewOpen {
		t.Fatal("图表预览没有打开")
	}
	view.Type("x")
	if editor.Markdown() != before {
		t.Fatalf("预览打开时后台编辑器仍接收了输入：%q", editor.Markdown())
	}
	initialScale := app.diagramPreviewScale
	view.Key(ui.Cmd, ui.KeyEqual)
	if app.diagramPreviewScale <= initialScale {
		t.Fatal("预览打开时 Cmd+= 未调整图表缩放")
	}
	view.Key(ui.Cmd, ui.KeyMinus)
	if app.diagramPreviewScale != initialScale {
		t.Fatalf("预览打开时 Cmd+- 未缩小图表，得到 %v", app.diagramPreviewScale)
	}
	view.Key(ui.Cmd, ui.Key0)
	if app.diagramPreviewScale != 1 {
		t.Fatalf("Cmd+0 应恢复原始缩放，得到 %v", app.diagramPreviewScale)
	}
	view.KeyDown(ui.KeyEscape)
	view.Frame()
	if app.diagramPreviewOpen {
		t.Fatal("Escape 未关闭图表预览")
	}
	view.Type("y")
	if editor.Markdown() == before {
		t.Fatal("关闭预览后正文没有取回键盘焦点")
	}
}

func TestDiagramPreviewToolbarButtons(t *testing.T) {
	app, _ := newTestApp(t)
	previous := newDocumentEditor
	newDocumentEditor = func(markdown string) documentEditor { return nativeeditor.New(markdown) }
	t.Cleanup(func() { newDocumentEditor = previous })
	app.adopt(app.files.Current(), "```mermaid\nflowchart TD\nA-->B\n```")
	editor := app.active().editor.(*nativeeditor.Editor)
	view := ui.NewTester(app.View, 1100, 760)
	view.Frame()

	app.openDiagramPreview(editor, 0, "flowchart TD\nA-->B")
	view.Frame()

	if err := view.Click("放大图表"); err != nil {
		t.Fatalf("点击放大图表失败：%v", err)
	}
	if app.diagramPreviewScale <= 1.0 {
		t.Fatalf("点击放大图表后缩放未增大：%v", app.diagramPreviewScale)
	}

	if err := view.Click("缩小图表"); err != nil {
		t.Fatalf("点击缩小图表失败：%v", err)
	}
	if app.diagramPreviewScale != 1.0 {
		t.Fatalf("点击缩小图表后应回到 1.0，得到 %v", app.diagramPreviewScale)
	}

	if err := view.Click("适应窗口"); err != nil {
		t.Fatalf("点击适应窗口失败：%v", err)
	}
	if app.diagramPreviewScale == 1.0 {
		t.Fatalf("点击适应窗口后缩放应按窗口尺寸调整，仍为 %v", app.diagramPreviewScale)
	}

	if err := view.Click("100%"); err != nil {
		t.Fatalf("点击 100%% 失败：%v", err)
	}
	if app.diagramPreviewScale != 1.0 {
		t.Fatalf("点击 100%% 后应恢复 1.0，得到 %v", app.diagramPreviewScale)
	}

	if err := view.Click("编辑源码"); err != nil {
		t.Fatalf("点击编辑源码失败：%v", err)
	}
	if app.diagramPreviewOpen {
		t.Fatal("点击编辑源码后应关闭图表预览")
	}
	if !app.rawOpen {
		t.Fatal("点击编辑源码后应打开源码编辑弹窗")
	}
	app.rawOpen = false
	view.Frame()

	app.openDiagramPreview(editor, 0, "flowchart TD\nA-->B")
	view.Frame()
	if err := view.Click("关闭预览"); err != nil {
		t.Fatalf("点击关闭预览失败：%v", err)
	}
	if app.diagramPreviewOpen {
		t.Fatal("点击关闭预览后应关闭图表预览")
	}
}

func TestDiagramPreviewFitWindowFitsWideSequence(t *testing.T) {
	app, _ := newTestApp(t)
	previous := newDocumentEditor
	newDocumentEditor = func(markdown string) documentEditor { return nativeeditor.New(markdown) }
	t.Cleanup(func() { newDocumentEditor = previous })
	src := "sequenceDiagram\n" +
		"P1->>P2: GET /api/v1/agent/ping\n" +
		"P2->>P3: dispatch scan\n" +
		"P3->>P4: query commit hash\n" +
		"P3->>P5: submit scan job\n" +
		"P3->>P6: notify report\n"
	app.adopt(app.files.Current(), "```mermaid\n"+src+"```")
	editor := app.active().editor.(*nativeeditor.Editor)
	view := ui.NewTester(app.View, 1100, 760)
	view.Frame()

	app.openDiagramPreview(editor, 0, src)
	view.Frame()
	if err := view.Click("适应窗口"); err != nil {
		t.Fatalf("点击适应窗口失败：%v", err)
	}
	view.Frame()

	viewW := float32(1100-48) - 2
	viewH := float32(760-48) - 52
	if app.diagramPreviewLayout == nil {
		t.Fatal("适应窗口后预览布局为空")
	}
	if app.diagramPreviewLayout.Width+diagramPreviewPad*2 > viewW+.5 {
		t.Fatalf("适应窗口后图表仍超出视口宽度：layoutW=%v pad=%v viewW=%v scale=%v", app.diagramPreviewLayout.Width, diagramPreviewPad, viewW, app.diagramPreviewScale)
	}
	if app.diagramPreviewLayout.Height+diagramPreviewPad*2 > viewH+.5 {
		t.Fatalf("适应窗口后图表仍超出视口高度：layoutH=%v pad=%v viewH=%v scale=%v", app.diagramPreviewLayout.Height, diagramPreviewPad, viewH, app.diagramPreviewScale)
	}
}
