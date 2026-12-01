package desktop

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"leafmark/internal/diagram"
	"leafmark/internal/nativeeditor"
)

// diagramPreviewer 由真实编辑器实现：请求全屏放大预览 Mermaid 图表。
type diagramPreviewer interface {
	SetPreviewDiagram(fn func(index int, source string))
}

type diagramPreviewKey struct {
	src   string
	scale int
	dark  bool
}

const (
	diagramPreviewMinScale = 0.25
	diagramPreviewMaxScale = 3.0
	diagramPreviewStep     = 0.25
	diagramPreviewBaseFont = 16.0
	diagramPreviewPad      = 32.0
)

// openDiagramPreview 打开 Mermaid 图表全局预览灯箱，默认以 100% 原始清晰字号展示。
func (a *nativeApp) openDiagramPreview(editor rawEditor, index int, source string) {
	graph, err := diagram.Parse(source)
	if err != nil || graph == nil {
		a.notice = "当前 Mermaid 图表无法预览"
		return
	}
	title := strings.TrimSpace(graph.Title)
	if title == "" {
		title = "Mermaid 图表预览"
	}
	a.diagramPreviewOpen = true
	a.diagramPreviewSrc = source
	a.diagramPreviewTitle = title
	a.diagramPreviewBlock = index
	a.diagramPreviewEditor = editor
	a.diagramPreviewGraph = graph
	a.diagramPreviewScale = 1.0
	a.diagramPreviewLayout = nil
	a.diagramPreviewCache = diagramPreviewKey{}
	a.diagramPreviewScroll = ui.ScrollState{}
	a.diagramPreviewDrag = false
}

func (a *nativeApp) closeDiagramPreview() {
	a.diagramPreviewOpen = false
	a.diagramPreviewDrag = false
	a.diagramPreviewLayout = nil
	a.diagramPreviewGraph = nil
	a.diagramPreviewEditor = nil
}

func (a *nativeApp) setDiagramPreviewScale(scale float32) {
	scale = max(diagramPreviewMinScale, min(diagramPreviewMaxScale, scale))
	// 规整到 1% 精度，避免浮点抖动导致重复布局。
	a.diagramPreviewScale = float32(math.Round(float64(scale)*100)) / 100
}

func (a *nativeApp) diagramPreviewRendered(theme *ui.Theme) *diagram.Layout {
	if a.diagramPreviewGraph == nil {
		return nil
	}
	scaleKey := int(math.Round(float64(a.diagramPreviewScale) * 100))
	key := diagramPreviewKey{src: a.diagramPreviewSrc, scale: scaleKey, dark: theme.Dark}
	if a.diagramPreviewLayout != nil && a.diagramPreviewCache == key {
		return a.diagramPreviewLayout
	}
	style := nativeeditor.DiagramStyle(theme)
	style.Font.Size = diagramPreviewBaseFont
	lay := a.diagramPreviewGraph.LayoutScale(style, a.diagramPreviewScale)
	a.diagramPreviewLayout = lay
	a.diagramPreviewCache = key
	return lay
}

func (a *nativeApp) fitDiagramPreview(theme *ui.Theme, viewW, viewH float32) {
	if a.diagramPreviewGraph == nil || viewW <= diagramPreviewPad*2 || viewH <= diagramPreviewPad*2 {
		return
	}
	targetW := viewW - diagramPreviewPad*2
	targetH := viewH - diagramPreviewPad*2
	style := nativeeditor.DiagramStyle(theme)
	style.Font.Size = diagramPreviewBaseFont
	base := a.diagramPreviewGraph.LayoutScale(style, 1.0)
	if base == nil || base.Width <= 0 || base.Height <= 0 {
		return
	}
	// 向下规整到 1% 并复核实际排版尺寸，保证整张图连同画布留白完整落在视口内。
	scale := min(1.5, min(targetW/base.Width, targetH/base.Height))
	scale = max(diagramPreviewMinScale, min(diagramPreviewMaxScale, scale))
	scale = float32(math.Floor(float64(scale)*100)) / 100
	for try := 0; try < 3; try++ {
		lay := a.diagramPreviewGraph.LayoutScale(style, scale)
		if lay == nil || (lay.Width <= targetW && lay.Height <= targetH) || scale <= diagramPreviewMinScale {
			break
		}
		ratio := min(targetW/lay.Width, targetH/lay.Height)
		next := max(diagramPreviewMinScale, float32(math.Floor(float64(scale*ratio)*100))/100)
		if next >= scale {
			next = max(diagramPreviewMinScale, float32(math.Round(float64(scale)*100)-1)/100)
		}
		scale = next
	}
	a.setDiagramPreviewScale(scale)
	a.diagramPreviewScroll = ui.ScrollState{}
}

func (a *nativeApp) viewDiagramPreview(c *ui.Context) {
	if !a.diagramPreviewOpen {
		return
	}
	winW, winH := c.Size()
	if winW <= 0 || winH <= 0 {
		return
	}
	theme := c.Theme()
	panelW := max(320, winW-48)
	panelH := max(240, winH-48)
	viewW := max(200, panelW-2)
	viewH := max(160, panelH-52)

	backdrop := ui.RGBA(20, 18, 16, .48)
	shadow := ui.Hex("#70523938")
	if theme.Dark {
		backdrop = ui.RGBA(0, 0, 0, .64)
		shadow = ui.Hex("#00000080")
	}

	// 全屏半透明遮罩，拦截底层输入并支持点击空白边缘关闭。
	ui.Overlay(c, func() {
		mask := ui.Box(c.Key("diagram-preview-mask")).Absolute().Left(0).Top(0).Width(winW).Height(winH).Background(backdrop).Center().Modal()
		// Modal 遮罩会让外层的 c.Shortcut 等待，预览快捷键须注册在遮罩上。
		if mask.OverlayShortcut(0, ui.KeyEscape) {
			a.closeDiagramPreview()
			return
		}
		if mask.OverlayShortcut(ui.Cmd, ui.KeyEqual) {
			a.setDiagramPreviewScale(a.diagramPreviewScale + diagramPreviewStep)
		}
		if mask.OverlayShortcut(ui.Cmd, ui.KeyMinus) {
			a.setDiagramPreviewScale(a.diagramPreviewScale - diagramPreviewStep)
		}
		if mask.OverlayShortcut(ui.Cmd, ui.Key0) {
			a.setDiagramPreviewScale(1.0)
		}
		lay := a.diagramPreviewRendered(theme)

		mask.Children(func() {
			panel := ui.Column(c.Key("diagram-preview-panel")).Width(panelW).Height(panelH).Radius(18).Background(theme.Background).Shadow(0, 12, 36, 0, shadow).Clip().Children(func() {
				// 顶部工具栏
				ui.Row(c).Height(50).Shrink(0).Padding(0, 16).Gap(6).AlignItems(ui.Center).Background(theme.Surface).Children(func() {
					ui.Icon(c, nativeIcons["maximize-2"]).Size(scaled(c, 15), scaled(c, 15)).Shrink(0).TextColor(theme.TextMuted)
					ui.Text(c, a.diagramPreviewTitle).FontSize(scaled(c, 14)).FontWeight(600).TextColor(theme.Text).SingleLine().Grow(1).MinWidth(0)

					if nativeIconButton(c, "minus", "缩小图表").Clicked() {
						a.setDiagramPreviewScale(a.diagramPreviewScale - diagramPreviewStep)
					}
					pct := fmt.Sprintf("%d%%", int(math.Round(float64(a.diagramPreviewScale)*100)))
					ui.Text(c, pct).FontSize(scaled(c, 12)).TextColor(theme.TextMuted).SingleLine().Padding(0, 4)
					if nativeIconButton(c, "plus", "放大图表").Clicked() {
						a.setDiagramPreviewScale(a.diagramPreviewScale + diagramPreviewStep)
					}
					if nativeTextButton(c, "100%").Clicked() {
						a.setDiagramPreviewScale(1.0)
					}
					if nativeTextButton(c, "适应窗口").Clicked() {
						a.fitDiagramPreview(theme, viewW, viewH)
					}
					if !a.reading && a.diagramPreviewEditor != nil {
						if nativeTextButton(c, "编辑源码").Clicked() {
							editor, block := a.diagramPreviewEditor, a.diagramPreviewBlock
							src := "```mermaid\n" + a.diagramPreviewSrc + "\n```"
							a.closeDiagramPreview()
							a.editRaw(editor, block, src)
							return
						}
					}
					if nativeIconButton(c, "x", "关闭预览").Clicked() {
						a.closeDiagramPreview()
						return
					}
				})

				// 可缩放、可双向滚动、可拖拽平移的矢量图表画布
				scroll := ui.ScrollBoth(c.Key("diagram-preview-scroll")).Grow(1).FillWidth().MinHeight(0).TrackScroll(&a.diagramPreviewScroll)
				if lay == nil {
					scroll.Children(func() {
						ui.Box(c).Fill().Center().Children(func() {
							ui.Text(c, "无法渲染此图表").FontSize(scaled(c, 13)).TextColor(theme.TextMuted)
						})
					})
					return
				}

				pad := float32(diagramPreviewPad)
				contentW := max(viewW, lay.Width+pad*2)
				contentH := max(viewH, lay.Height+pad*2)
				offsetX := max(pad, (contentW-lay.Width)/2)
				offsetY := max(pad, (contentH-lay.Height)/2)

				scroll.HandleInput(func(ev ui.InputEvent) bool {
					switch ev.Kind {
					case ui.InputPointerDown:
						if ev.Button == 0 {
							a.diagramPreviewDrag = true
							a.diagramPreviewDragX, a.diagramPreviewDragY = ev.X, ev.Y
							a.diagramPreviewStartX, a.diagramPreviewStartY = a.diagramPreviewScroll.X, a.diagramPreviewScroll.Y
							return true
						}
					case ui.InputPointerMove:
						if a.diagramPreviewDrag && ev.Button >= 0 {
							maxX := max(float32(0), contentW-viewW)
							maxY := max(float32(0), contentH-viewH)
							a.diagramPreviewScroll.X = max(0, min(maxX, a.diagramPreviewStartX-(ev.X-a.diagramPreviewDragX)))
							a.diagramPreviewScroll.Y = max(0, min(maxY, a.diagramPreviewStartY-(ev.Y-a.diagramPreviewDragY)))
							return true
						}
					case ui.InputPointerUp:
						if a.diagramPreviewDrag && ev.Button == 0 {
							moved := math.Hypot(float64(ev.X-a.diagramPreviewDragX), float64(ev.Y-a.diagramPreviewDragY))
							a.diagramPreviewDrag = false
							if moved < 4 {
								cx := ev.X + a.diagramPreviewScroll.X - offsetX
								cy := ev.Y + a.diagramPreviewScroll.Y - offsetY
								if h, ok := lay.HitTest(cx, cy); ok && h.URL != "" {
									if err := validateExternalURL(h.URL); err == nil {
										url := h.URL
										go func() {
											if err := mygo.Shell.OpenExternal(url); err != nil {
												a.update(func() { a.notice = err.Error() })
											}
										}()
									}
								}
							}
							return true
						}
					}
					return false
				})

				scroll.Children(func() {
					ui.Box(c).Width(contentW).Height(contentH).MinHeight(contentH).Draw(func(p *ui.Painter, r ui.Rect) {
						lay.Paint(p, r.X+offsetX, r.Y+offsetY)
					})
				})
			})
			if a.diagramPreviewOpen && panel.PressedOutside() {
				a.closeDiagramPreview()
			}
		})
	})
}
