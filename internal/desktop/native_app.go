package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"leafmark/internal/documents"
	"leafmark/internal/nativeeditor"
	"leafmark/internal/workspace"
)

// documentEditor 是原生编辑器对桌面装配暴露的能力。真实类型由其他包实现。
type documentEditor interface {
	View(c *ui.Context)
	Markdown() string
	Changed() bool
	Undo()
	Redo()
	Format(name string)
	InsertLink(label, url string)
	InsertImage(alt, path string)
	Find(query string) bool
	FontSize(size float32)
	// SetReadPicture 的参数是 Markdown 里的图片路径，不是调用方已经准备好的 data URI。
	// 桌面闭包用当前文档授权读取；返回 nil 时编辑器保留替代文字。
	SetReadPicture(fn func(markdownPath string) *nativeeditor.Picture)
	Text() string
	Selection() (start, end int)
	SetSelection(start, end int)
	HandleInput(c *ui.Context, ev ui.InputEvent) bool
}

// newDocumentEditor 创建始终排版的原生编辑器。正式文件接 nativeeditor，测试文件换成桩。

// nativeTab 一个标签持有自己的编辑器，切换时保留撤销栈。
type nativeTab struct {
	id     string
	editor documentEditor
}

// nativeSettings 是原生窗口的偏好设置，保存在本机配置目录。
type nativeSettings struct {
	Font         string          `json:"font"` // newsreader、serif、sans、mono
	FontSize     float32         `json:"fontSize"`
	LineHeight   float32         `json:"lineHeight"`
	ReadingWidth string          `json:"readingWidth"` // narrow、comfort、wide
	Theme        string          `json:"theme"`
	AutoSave     bool            `json:"autoSave"`
	FocusMode    bool            `json:"focusMode"`
	Typewriter   bool            `json:"typewriter"`
	SidebarWidth float32         `json:"sidebarWidth"` // 侧栏宽度，含四周外边距
	Shortcuts    nativeShortcuts `json:"shortcuts"`
}

func defaultNativeSettings() nativeSettings {
	return nativeSettings{Font: "newsreader", FontSize: 16, LineHeight: 1.4, ReadingWidth: "comfort", Theme: "system", AutoSave: true, SidebarWidth: sidebarDefaultWidth, Shortcuts: defaultNativeShortcuts()}
}

// editorFonts 是四种正文字体的回退列表；空串表示编辑器内置的默认列表。
var editorFonts = map[string]string{
	"newsreader": "",
	"serif":      `"Songti SC", "STSong", "Noto Serif CJK SC", "SimSun", Georgia, serif`,
	"sans":       `system-ui, -apple-system, "Segoe UI", "PingFang SC", "Noto Sans CJK SC", "Microsoft YaHei", sans-serif`,
	"mono":       `"Geist Mono", "SFMono-Regular", "Consolas", monospace`,
}

var readingWidths = map[string]float32{"narrow": 600, "comfort": 856, "wide": 1040}

// normalized 逐字段校验设置，不合法的值回落默认。
func (s nativeSettings) normalized() nativeSettings {
	out := defaultNativeSettings()
	if _, ok := editorFonts[s.Font]; ok {
		out.Font = s.Font
	}
	if s.FontSize >= 12 && s.FontSize <= 28 {
		out.FontSize = float32(int(s.FontSize + .5))
	}
	if s.LineHeight >= 1.3 && s.LineHeight <= 2.2 {
		out.LineHeight = s.LineHeight
	}
	if _, ok := readingWidths[s.ReadingWidth]; ok {
		out.ReadingWidth = s.ReadingWidth
	}
	switch s.Theme {
	case "light", "dark", "system":
		out.Theme = s.Theme
	}
	out.AutoSave, out.FocusMode, out.Typewriter = s.AutoSave, s.FocusMode, s.Typewriter
	if s.SidebarWidth >= sidebarMinWidth && s.SidebarWidth <= sidebarMaxWidth {
		out.SidebarWidth = float32(int(s.SidebarWidth + .5))
	}
	out.Shortcuts = checkedShortcuts(s.Shortcuts)
	return out
}

// 侧栏宽度的默认值与拖动范围。
const (
	sidebarDefaultWidth = 240
	sidebarMinWidth     = 200
	sidebarMaxWidth     = 520
)

// nativeApp 是主窗口的全部界面状态。View 只在主线程读取；后台 IO 经 Window.Update 写回。
type nativeApp struct {
	files     *Files
	workspace *Workspace
	assets    *Assets
	updates   *Updates

	mu     sync.Mutex
	writes sync.WaitGroup // 后台写设置与草稿的协程，测试清理前等它们结束
	win    *mygo.Window

	tabs          []*nativeTab
	current       int
	visibleTabID  string // 仅在切换标签时滚动定位，允许用户自由横向浏览。
	tabScroll     ui.ScrollState
	sidebar       float32
	sidebarDrag   bool    // 正在拖动侧栏边缘，松手时才保存宽度
	sidebarFrom   float32 // 按下时指针在窗口中的横坐标
	sidebarStart  float32 // 按下时的侧栏宽度
	effectiveDark bool    // 当前原生界面的实际主题，包含跟随系统的结果。
	// 实例级主题缓存，避免 View 每帧重建 *ui.Theme。
	cachedTheme         *ui.Theme
	cachedThemeDark     bool
	cachedThemeFontSize float32

	// 空值与 outline 都显示原版默认的大纲页。
	sidebarMode     string
	navQuery        string
	navTreeGen      uint64
	navTreePtr      *workspace.Node
	navTreeLen      int
	navFilterKey    string
	navFilterMap    map[string]bool
	settingsSection string
	outlineMarkdown string
	outlineSource   bool
	statsMarkdown   string // 状态栏字数对应的原文
	statsWords      int
	outlineHeadings []nativeHeading

	settings    nativeSettings
	settingsOn  bool
	findOn      bool
	findQuery   string
	findNote    string
	replaceText string
	reading     bool

	promptOpen bool
	promptText string
	promptKind string
	// promptTitle 与 promptHint 供链接以外的输入框使用。
	promptTitle string
	promptHint  string
	promptOK    func(string)

	// 链接插入/编辑弹窗的独立字段，避免链接文字含空格时被误拆分。
	linkLabel    string
	linkURL      string
	linkEdit     bool
	linkFocusURL bool
	linkStart    int
	linkEnd      int

	notice string

	tree       []workspace.Node
	folderName string
	openDirs   map[string]bool

	// 每次开始一次保存都递增，返回时序号不符说明用户已继续输入，不能用旧正文覆盖。
	saveGen map[string]uint64
	saving  map[string]bool
	// 外部内容冲突后暂停该标签的自动保存，直到重新加载或另存为。
	conflicts map[string]bool
	// 编辑器未提供改动时间时，由桌面侧记下正文变化的时刻，供 2 秒自动保存使用。
	editedAt map[string]time.Time
	seenText map[string]string

	closed  atomic.Bool
	booted  atomic.Bool
	treeGen atomic.Uint64

	// verifyStep 由原生验证在真实帧末尾驱动界面，正式运行保持 nil。
	verifyStep            func(*ui.Context)
	sidebarHandle         ui.Handle
	settingsSidebarHandle ui.Handle
	closePrompt           bool
	unrestored            []nativeDraft
	recoveryBlocked       bool
	sessionBlocked        bool
	sessionReady          bool
	updateBusy            bool
	recoveryAt            time.Time
	recoveryPending       bool // 有尚未经 persistRecovery 核对的草稿变化
	recoveryCacheMu       sync.Mutex
	lastRecoveryValid     bool
	lastRecoveryDir       string
	lastRecoveryJSON      string
	lastRecoveryTicket    uint64
	// externalAt 与 externalBusy 控制对当前文档磁盘变化的轮询。
	externalAt   time.Time
	externalBusy bool
	exporting    bool

	// 设置页的临时状态。
	updateNote        string
	updateOpen        bool
	updateDownloading bool // 正在下载或安装，弹窗显示进度条
	updateCancel        context.CancelFunc
	updateProgressReset func()
	updateDownloaded    int64
	updateTotal       int64
	updateError       string
	updateNotesScroll ui.ScrollState
	confirmClear      string
	settingsStatus    string
	shortcutOpen      bool
	shortcutAction    string
	shortcutCandidate string
	shortcutStatus    string
	shortcutRecording bool

	// 公式、图表等原文块的源码编辑框。
	rawOpen bool
	rawText string
	rawOK   func(string)
}

func newNativeApp(files *Files, workspace *Workspace, assets *Assets, updates *Updates) *nativeApp {
	return &nativeApp{
		files: files, workspace: workspace, assets: assets, updates: updates,
		sidebar: 248, settings: defaultNativeSettings(),
		openDirs: map[string]bool{}, saveGen: map[string]uint64{}, saving: map[string]bool{}, conflicts: map[string]bool{},
		editedAt: map[string]time.Time{}, seenText: map[string]string{},
	}
}

func (a *nativeApp) attach(win *mygo.Window) {
	a.mu.Lock()
	a.win = win
	a.mu.Unlock()
}

func (a *nativeApp) window() *mygo.Window {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.win
}

// update 把后台结果送回主线程。窗口已关闭时丢弃，避免关闭后改界面。
func (a *nativeApp) update(fn func()) {
	if a.closed.Load() {
		return
	}
	win := a.window()
	if win == nil || win.IsDestroyed() {
		return
	}
	win.Update(func() {
		if a.closed.Load() {
			return
		}
		fn()
	})
}

func (a *nativeApp) active() *nativeTab {
	if a.current < 0 || a.current >= len(a.tabs) {
		return nil
	}
	return a.tabs[a.current]
}

func (a *nativeApp) tabByID(id string) *nativeTab {
	for _, tab := range a.tabs {
		if tab.id == id {
			return tab
		}
	}
	return nil
}

func (a *nativeApp) document(id string) (documents.Document, bool) {
	if a == nil || a.files == nil || a.files.store == nil || id == "" {
		return documents.Document{}, false
	}
	return a.files.store.Get(id)
}

func (a *nativeApp) syncEditor(tab *nativeTab) {
	if tab == nil || tab.editor == nil {
		return
	}
	_ = tab.editor.Changed()
	if err := a.files.store.Draft(tab.id, tab.editor.Markdown()); err != nil && !errors.Is(err, documents.ErrStale) {
		log.Printf("同步草稿失败：%v", err)
	}
}

func (a *nativeApp) syncAll() {
	for _, tab := range a.tabs {
		a.syncEditor(tab)
	}
}

func (a *nativeApp) adopt(doc documents.Document, markdown string) {
	if markdown == "" {
		markdown = doc.Content
	}
	// 同一标签再次打开时保留编辑器和撤销历史，只切过去。
	for i, old := range a.tabs {
		if old.id == doc.ID {
			a.syncEditor(a.active())
			changed := a.current != i
			a.current = i
			_, _ = a.files.store.Select(doc.ID)
			a.refreshTitle()
			if changed {
				a.persistSession()
			}
			return
		}
	}
	editor := newDocumentEditor(markdown)
	a.configureEditor(editor)
	a.connectEditor(editor)
	if a.assets != nil {
		id := doc.ID
		assets := a.assets
		editor.SetReadPicture(imageReader(assets, id))
	}
	a.syncEditor(a.active())
	a.seenText[doc.ID] = markdown
	a.tabs = append(a.tabs, &nativeTab{id: doc.ID, editor: editor})
	a.current = len(a.tabs) - 1
	_, _ = a.files.store.Select(doc.ID)
	a.refreshTitle()
	if doc.Path != "" {
		a.persistSession()
	}
}

// replaceEditor 只用于外部重新加载，刻意丢掉旧撤销历史。
func (a *nativeApp) replaceEditor(id, markdown string) {
	tab := a.tabByID(id)
	if tab == nil {
		return
	}
	fresh := newDocumentEditor(markdown)
	a.configureEditor(fresh)
	a.connectEditor(fresh)
	if a.assets != nil {
		fresh.SetReadPicture(imageReader(a.assets, id))
	}
	tab.editor = fresh
	delete(a.seenText, id)
	delete(a.editedAt, id)
	a.refreshTitle()
}

func (a *nativeApp) connectEditor(editor documentEditor) {
	if links, ok := editor.(interface{ SetOpenLink(func(string)) }); ok {
		links.SetOpenLink(func(raw string) { a.openLink(raw) })
	}
	if raw, ok := editor.(rawEditor); ok {
		raw.SetEditRaw(func(index int, source string) { a.editRaw(raw, index, source) })
	}
	if live, ok := editor.(interface{ SetInvalidate(func()) }); ok {
		live.SetInvalidate(func() {
			if win := a.window(); win != nil && !a.closed.Load() {
				win.Invalidate()
			}
		})
	}
}

func (a *nativeApp) refreshTitle() {
	win := a.window()
	if win == nil {
		return
	}
	title := "Leafmark · 叶笺"
	if tab := a.active(); tab != nil {
		if doc, ok := a.document(tab.id); ok {
			mark := ""
			// 不用 Changed：它会清掉尚未同步的改动标记。
			if doc.Dirty || a.pendingEdit(tab) {
				mark = " •"
			}
			title = doc.Name + mark + " — Leafmark"
		}
	}
	win.SetTitle(title)
}

// pendingEdit 用已见正文判断编辑器里还有没有未同步的修改。
func (a *nativeApp) pendingEdit(tab *nativeTab) bool {
	if tab == nil || tab.editor == nil {
		return false
	}
	seen, ok := a.seenText[tab.id]
	return ok && seen != tab.editor.Markdown()
}

func (a *nativeApp) boot() {
	if !a.booted.CompareAndSwap(false, true) {
		return
	}
	go func() {
		settings := loadNativeSettings()
		drafts, recoveryOK := readNativeRecoveryState()
		session, sessionOK := readNativeSessionState()
		sessionFiles := loadSessionFiles(session)
		a.update(func() {
			a.recoveryBlocked = !recoveryOK
			a.sessionBlocked = !sessionOK
			a.settings = settings
			a.applySettings()
			// 启动时已打开的文档全部做成标签，不只保留当前一份。
			for _, doc := range a.files.store.List() {
				if a.tabByID(doc.ID) == nil {
					a.adopt(doc, doc.Content)
				}
			}
			a.restoreSession(sessionFiles, session.Active)
			a.restoreDrafts(drafts)
			a.sessionReady = true
			if len(a.tabs) == 0 {
				a.adopt(a.files.Current(), "")
			}
			a.openQueued()
			a.persistSession()
			a.reloadNavigation()
		})
	}()
}

func (a *nativeApp) applySettings() {
	for _, tab := range a.tabs {
		if tab.editor != nil {
			a.configureEditor(tab.editor)
		}
	}
}

// configureEditor 把当前设置应用到一个编辑器。排版相关的方法只有真实编辑器实现。
func (a *nativeApp) configureEditor(editor documentEditor) {
	editor.FontSize(a.settings.FontSize)
	if e, ok := editor.(interface{ SetReadOnly(bool) }); ok {
		e.SetReadOnly(a.reading)
	}
	if e, ok := editor.(interface{ SetFontFamily(string) }); ok {
		e.SetFontFamily(editorFonts[a.settings.Font])
	}
	if e, ok := editor.(interface{ SetLineHeight(float32) }); ok {
		e.SetLineHeight(a.settings.LineHeight)
	}
	if e, ok := editor.(interface{ SetReadingWidth(float32) }); ok {
		e.SetReadingWidth(readingWidths[a.settings.ReadingWidth])
	}
	if e, ok := editor.(interface{ SetFocusMode(bool) }); ok {
		e.SetFocusMode(a.settings.FocusMode)
	}
	if e, ok := editor.(interface{ SetTypewriter(bool) }); ok {
		e.SetTypewriter(a.settings.Typewriter)
	}
}

// changeSettings 修改设置后立即生效并保存。
func (a *nativeApp) changeSettings(change func(s *nativeSettings)) {
	focus := a.settings.FocusMode
	change(&a.settings)
	a.settings = a.settings.normalized()
	if a.settings.FocusMode != focus {
		// 专注模式收起侧栏，关闭后恢复。
		a.sidebar = 248
		if a.settings.FocusMode {
			a.sidebar = 0
		}
	}
	a.applySettings()
	a.persistSettings()
}

func (a *nativeApp) dropTab(id string) {
	for i, tab := range a.tabs {
		if tab.id != id {
			continue
		}
		a.tabs = append(a.tabs[:i], a.tabs[i+1:]...)
		if a.current >= len(a.tabs) {
			a.current = len(a.tabs) - 1
		}
		if a.current < 0 {
			a.current = 0
		}
		return
	}
}

func (a *nativeApp) selectTab(index int) {
	if index < 0 || index >= len(a.tabs) || index == a.current {
		return
	}
	a.syncEditor(a.active())
	a.current = index
	if tab := a.active(); tab != nil {
		_, _ = a.files.store.Select(tab.id)
	}
	a.refreshTitle()
	a.persistSession()
}

func (a *nativeApp) enqueueOpen(paths []string) {
	n := a.files.requestOpen(paths)
	if n == 0 {
		return
	}
	if a.booted.Load() {
		a.update(a.openQueued)
	}
}

func (a *nativeApp) openQueued() {
	a.syncEditor(a.active())
	path := a.files.takePending()
	if path == "" {
		a.refreshTitle()
		a.reloadNavigation()
		return
	}
	go func() {
		raw, err := os.ReadFile(path)
		a.update(func() {
			if err != nil {
				a.notice = err.Error()
			} else if doc, loadErr := a.files.store.LoadSnapshot(path, raw); loadErr != nil {
				a.notice = loadErr.Error()
			} else {
				if ws := a.files.workspace; ws != nil && doc.Path != "" {
					docPath := doc.Path
					// 近期文件落盘涉及 fsync，移入后台协程避免阻塞主线程。
					a.writes.Go(func() {
						if rememberErr := ws.rememberAuthorized(docPath); rememberErr != nil {
							log.Printf("记录近期文件失败：%v", rememberErr)
						}
					})
				}
				a.adopt(doc, doc.Content)
			}
			a.openQueued()
		})
	}()
}

func (a *nativeApp) reloadNavigation() {
	gen := a.treeGen.Add(1)
	go func() {
		var nodes []workspace.Node
		folder := ""
		if a.workspace != nil {
			if state, err := a.workspace.Current(); err == nil && state.Workspace != nil {
				folder = state.Workspace.Name
			}
			if tree, err := a.workspace.Tree(); err == nil {
				nodes = tree
			}
		}
		a.update(func() {
			if gen != a.treeGen.Load() {
				return
			}
			a.tree = nodes
			a.folderName = folder
		})
	}()
}

// command 只在主线程执行界面动作。
func (a *nativeApp) command(name string) {
	// 阅读模式仍允许保存和导航，所有内容修改入口统一拦截。
	if a.reading && editingCommand(name) {
		a.notice = "阅读模式下不能修改内容"
		return
	}
	switch name {
	case "new":
		a.adopt(a.files.New(), "")
	case "open":
		a.openDialog()
	case "save":
		a.saveActive(false)
	case "save-as":
		a.saveActive(true)
	case "close-tab":
		a.closeActive()
	case "find":
		a.findOn = !a.findOn
	case "settings":
		a.settingsOn = !a.settingsOn
	case "sidebar":
		if a.sidebar < 80 {
			a.sidebar = 248
		} else {
			a.sidebar = 0
		}
	case "undo":
		if tab := a.active(); tab != nil && tab.editor != nil {
			tab.editor.Undo()
		}
	case "redo":
		if tab := a.active(); tab != nil && tab.editor != nil {
			tab.editor.Redo()
		}
	case "bold", "italic", "strike", "code", "heading", "heading1", "heading2", "heading3", "paragraph", "quote", "list", "bullet", "ordered", "task", "table", "codeblock", "hr":
		if tab := a.active(); tab != nil && tab.editor != nil {
			if _, source := tab.editor.(*sourceEditor); source {
				a.notice = "源码模式下请直接输入 Markdown"
			} else {
				tab.editor.Format(name)
			}
		}
	case "reading":
		a.reading = !a.reading
		a.applySettings()
	case "source":
		a.toggleSource()
	case "export-html":
		a.exportHTML()
	case "export-markdown":
		a.exportMarkdown()
	case "export-pdf":
		a.exportPDF()
	case "new-file":
		a.askWorkspacePath("file", "")
	case "new-folder":
		a.askWorkspacePath("folder", "")
	case "link":
		a.askLink()
	case "image":
		a.insertImage()
	case "folder":
		a.chooseFolder()
	case "reload":
		a.reloadActive(false)
	}
	a.syncEditor(a.active())
	a.refreshTitle()
}

func (a *nativeApp) openDialog() {
	win := a.window()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win, Title: "打开 Markdown 文档",
			Filters: []mygo.FileFilter{{Name: "Markdown 文档", Extensions: []string{"md", "markdown"}}},
		})
		if err != nil || len(paths) == 0 {
			if err != nil {
				a.update(func() { a.notice = err.Error() })
			}
			return
		}
		a.enqueueOpen(paths)
	}()
}

func (a *nativeApp) chooseFolder() {
	win := a.window()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win, Title: "选择工作区文件夹", Directory: true, CreateDirectories: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		backend, err := a.workspace.backend()
		if err != nil {
			a.update(func() { a.notice = err.Error() })
			return
		}
		if _, err := backend.SelectFolder(paths[0]); err != nil {
			a.update(func() { a.notice = err.Error() })
			return
		}
		a.update(a.reloadNavigation)
	}()
}

func (a *nativeApp) openWorkspace(relative string) {
	a.syncEditor(a.active())
	go func() {
		doc, err := a.workspace.OpenDocument(relative)
		a.update(func() {
			if err != nil {
				a.notice = err.Error()
				return
			}
			loaded, loadErr := a.files.store.LoadSnapshot(doc.Path, doc.Raw)
			if loadErr != nil {
				a.notice = loadErr.Error()
				return
			}
			a.adopt(loaded, loaded.Content)
		})
	}()
}

func (a *nativeApp) askLink() {
	if a.reading {
		return
	}
	tab := a.active()
	if tab == nil || tab.editor == nil {
		return
	}
	a.linkLabel, a.linkURL, a.linkEdit, a.linkFocusURL, a.linkStart, a.linkEnd = "", "", false, false, 0, 0
	if al, ok := tab.editor.(interface{ ActiveLink() (nativeeditor.LinkInfo, bool) }); ok {
		if info, hit := al.ActiveLink(); hit {
			a.editLink(info)
			return
		}
	}
	if st, ok := tab.editor.(interface{ SelectedText() string }); ok {
		a.linkLabel = strings.TrimSpace(st.SelectedText())
	}
	a.linkFocusURL = a.linkLabel != ""
	a.promptKind, a.promptTitle, a.promptHint = "link", "", ""
	a.promptText = ""
	a.promptOK = nil
	a.promptOpen = true
}

func (a *nativeApp) editLink(info nativeeditor.LinkInfo) {
	if a.reading {
		return
	}
	a.linkLabel = info.Label
	a.linkURL = info.URL
	a.linkEdit = true
	a.linkFocusURL = a.linkLabel != ""
	a.linkStart = info.Start
	a.linkEnd = info.End
	a.promptKind, a.promptTitle, a.promptHint = "link", "", ""
	a.promptText = ""
	a.promptOK = nil
	a.promptOpen = true
}

func validateLinkTarget(raw string) error {
	target := strings.TrimSpace(raw)
	if target == "" {
		return errors.New("请输入链接地址")
	}
	if strings.ContainsAny(target, "\n\r\t\\") {
		return errors.New("链接地址不能包含换行、制表符或反斜杠")
	}
	for _, r := range target {
		if r < 0x20 || r == 0x7f {
			return errors.New("链接地址不能包含控制字符")
		}
	}
	if strings.HasPrefix(target, "#") {
		if len(strings.TrimSpace(strings.TrimPrefix(target, "#"))) == 0 {
			return errors.New("请输入有效的标题锚点")
		}
		return nil
	}
	if strings.HasPrefix(target, "//") {
		return errors.New("仅允许 http、https、mailto、tel、#锚点 或本地 Markdown 链接")
	}
	if scheme, _, hasColon := strings.Cut(target, ":"); hasColon && !strings.ContainsAny(scheme, "/?#") {
		return validateExternalURL(target)
	}
	return nil
}

func (a *nativeApp) submitLinkPrompt() bool {
	if a.reading {
		return true
	}
	tab := a.active()
	if tab == nil || tab.editor == nil {
		return true
	}
	target := strings.TrimSpace(a.linkURL)
	label := strings.TrimSpace(a.linkLabel)
	if err := validateLinkTarget(target); err != nil {
		a.notice = err.Error()
		return false
	}
	if label == "" {
		label = target
	}
	if a.linkEdit {
		if upd, ok := tab.editor.(interface{ UpdateLink(start, end int, label, url string) }); ok {
			upd.UpdateLink(a.linkStart, a.linkEnd, label, target)
		} else {
			tab.editor.InsertLink(label, target)
		}
	} else {
		tab.editor.InsertLink(label, target)
	}
	if f, ok := tab.editor.(interface{ Focus() }); ok {
		f.Focus()
	}
	return true
}

func (a *nativeApp) removeLink(start, end int) {
	if a.reading {
		return
	}
	tab := a.active()
	if tab == nil || tab.editor == nil {
		return
	}
	if rm, ok := tab.editor.(interface{ RemoveLink(start, end int) }); ok {
		rm.RemoveLink(start, end)
		a.syncEditor(tab)
		a.refreshTitle()
		if f, ok := tab.editor.(interface{ Focus() }); ok {
			f.Focus()
		}
	}
}

func (a *nativeApp) openLink(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		a.notice = "链接无效"
		return
	}
	if strings.HasPrefix(raw, "#") {
		a.jumpActiveHeading(strings.TrimPrefix(raw, "#"))
		return
	}
	if strings.HasPrefix(raw, "//") {
		a.notice = "仅允许 http、https、mailto、tel 或本地 Markdown 链接"
		return
	}
	if scheme, _, hasColon := strings.Cut(raw, ":"); hasColon && !strings.ContainsAny(scheme, "/?#") {
		if err := validateExternalURL(raw); err != nil {
			a.notice = err.Error()
			return
		}
		go func() {
			if err := mygo.Shell.OpenExternal(raw); err != nil {
				a.update(func() { a.notice = err.Error() })
			}
		}()
		return
	}
	a.openRelativeMarkdownLink(raw)
}

func (a *nativeApp) jumpActiveHeading(fragment string) {
	tab := a.active()
	if tab == nil || tab.editor == nil {
		return
	}
	if jumper, ok := tab.editor.(interface{ JumpToHeading(string) bool }); ok {
		if jumper.JumpToHeading(fragment) {
			if f, ok := tab.editor.(interface{ Focus() }); ok {
				f.Focus()
			}
			return
		}
	}
	a.notice = "未找到对应标题：" + fragment
}

func pathWithinDir(root, target string) (string, bool) {
	if root == "" || target == "" {
		return "", false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

func resolveCanonicalPath(path string) string {
	if path == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

func readBoundedLocalMarkdown(path string) ([]byte, error) {
	const maxLocalMarkdownBytes = 16 << 20
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxLocalMarkdownBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxLocalMarkdownBytes {
		return nil, errors.New("验证版本支持最大 16 MB 的文档")
	}
	return raw, nil
}

func (a *nativeApp) openRelativeMarkdownLink(raw string) {
	pathPart, fragment, _ := strings.Cut(raw, "#")
	if unescaped, err := url.PathUnescape(pathPart); err == nil {
		pathPart = unescaped
	}
	pathPart = strings.TrimSpace(pathPart)
	if pathPart == "" || strings.ContainsAny(pathPart, "\x00\n\r\t\\") || filepath.IsAbs(pathPart) {
		a.notice = "不支持的本地链接：" + raw
		return
	}
	var baseDir string
	if tab := a.active(); tab != nil {
		if doc, ok := a.document(tab.id); ok && doc.Path != "" {
			baseDir = filepath.Dir(doc.Path)
		}
	}
	var wsRoot string
	if a.workspace != nil {
		if state, err := a.workspace.Current(); err == nil && state.Workspace != nil {
			wsRoot = resolveCanonicalPath(state.Workspace.Path)
		}
	}
	if baseDir == "" {
		baseDir = wsRoot
	} else {
		baseDir = resolveCanonicalPath(baseDir)
	}
	if baseDir == "" {
		a.notice = "请先保存文档或打开工作区后再跳转相对链接"
		return
	}
	// 无扩展名时优先尝试补全 .md。
	cands := []string{filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(pathPart)))}
	if ext := strings.ToLower(filepath.Ext(pathPart)); ext == "" {
		cands = append([]string{cands[0] + ".md"}, cands...)
	}
	var target string
	for _, cand := range cands {
		info, err := os.Stat(cand)
		if err == nil && !info.IsDir() {
			target = resolveCanonicalPath(cand)
			break
		}
	}
	if target == "" {
		a.notice = "找不到链接指向的文档：" + pathPart
		return
	}
	ext := strings.ToLower(filepath.Ext(target))
	if ext != ".md" && ext != ".markdown" {
		a.notice = "仅支持打开 Markdown 文档链接：" + pathPart
		return
	}
	// 当前文档位于工作区内时，禁止通过相对路径或符号链接逃逸出工作区授权边界。
	if wsRoot != "" {
		if rel, ok := pathWithinDir(wsRoot, target); ok {
			a.openWorkspaceWithAnchor(filepath.ToSlash(rel), fragment)
			return
		}
		if _, inWorkspace := pathWithinDir(wsRoot, baseDir); inWorkspace {
			a.notice = "仅允许打开当前工作区内的相对 Markdown 链接"
			return
		}
	}
	a.openLocalFileWithAnchor(target, fragment)
}

func (a *nativeApp) openWorkspaceWithAnchor(relative, fragment string) {
	a.syncEditor(a.active())
	go func() {
		doc, err := a.workspace.OpenDocument(relative)
		a.update(func() {
			if err != nil {
				a.notice = err.Error()
				return
			}
			loaded, loadErr := a.files.store.LoadSnapshot(doc.Path, doc.Raw)
			if loadErr != nil {
				a.notice = loadErr.Error()
				return
			}
			a.adopt(loaded, loaded.Content)
			if fragment != "" {
				a.jumpActiveHeading(fragment)
			}
		})
	}()
}

func (a *nativeApp) openLocalFileWithAnchor(path, fragment string) {
	a.syncEditor(a.active())
	resolved := resolveCanonicalPath(path)
	go func() {
		raw, err := readBoundedLocalMarkdown(resolved)
		a.update(func() {
			if err != nil {
				a.notice = err.Error()
				return
			}
			loaded, loadErr := a.files.store.LoadSnapshot(resolved, raw)
			if loadErr != nil {
				a.notice = loadErr.Error()
				return
			}
			a.adopt(loaded, loaded.Content)
			if fragment != "" {
				a.jumpActiveHeading(fragment)
			}
		})
	}()
}

func splitLink(raw string) (label, url string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", false
	}
	parts := strings.SplitN(raw, " ", 2)
	if len(parts) == 1 {
		return parts[0], parts[0], true
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), parts[1] != ""
}

func (a *nativeApp) insertImage() {
	if a.reading {
		return
	}
	tab := a.active()
	if tab == nil || tab.editor == nil || a.assets == nil {
		return
	}
	doc, ok := a.document(tab.id)
	if !ok {
		return
	}
	id := doc.ID
	editor := tab.editor
	win := a.window()
	go func() {
		imported, err := a.assets.ImportImageIn(win, id)
		a.update(func() {
			if err != nil || imported == nil {
				if err != nil {
					a.notice = err.Error()
				}
				return
			}
			// 对话框返回时模式可能已经改变，不能把图片插进只读正文。
			if a.reading {
				return
			}
			alt := strings.TrimSuffix(filepath.Base(imported.Path), filepath.Ext(imported.Path))
			if alt == "" {
				alt = "图片"
			}
			editor.InsertImage(alt, imported.Path)
		})
	}()
}

func (a *nativeApp) runFind() {
	tab := a.active()
	if tab == nil || tab.editor == nil {
		return
	}
	if strings.TrimSpace(a.findQuery) == "" {
		a.findNote = ""
		return
	}
	if tab.editor.Find(a.findQuery) {
		a.findNote = "已定位"
		return
	}
	a.findNote = "未找到"
}

func (a *nativeApp) setTheme(theme string) {
	a.changeSettings(func(s *nativeSettings) { s.Theme = theme })
}

func (a *nativeApp) setFont(size float32) {
	a.changeSettings(func(s *nativeSettings) { s.FontSize = max(12, min(28, size)) })
}

// imageReader 把 Markdown 图片路径限制在当前文档已授权的资源内。
// 本地相对路径经 Assets.ReadImageRaw 直接读取原始字节并解码，免去 Base64 往返；
// 已经是 data URI 的只解码，不读磁盘。
func imageReader(store *Assets, id string) func(string) *nativeeditor.Picture {
	return func(markdownPath string) *nativeeditor.Picture {
		if store == nil || markdownPath == "" {
			return nil
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(markdownPath)), "data:") {
			return decodeImageData(markdownPath)
		}
		raw, format, err := store.ReadImageRaw(id, markdownPath)
		if err != nil || len(raw) == 0 {
			return nil
		}
		return decodeImageRaw(raw, format == "svg")
	}
}

func decodeImageData(dataURI string) *nativeeditor.Picture {
	const marker = "base64,"
	i := strings.Index(strings.ToLower(dataURI), marker)
	if i < 0 {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(dataURI[i+len(marker):]))
	if err != nil {
		return nil
	}
	return decodeImageRaw(raw, strings.HasPrefix(strings.ToLower(strings.TrimSpace(dataURI)), "data:image/svg+xml"))
}

func decodeImageRaw(raw []byte, svg bool) *nativeeditor.Picture {
	if len(raw) == 0 || len(raw) > 8<<20 {
		return nil
	}
	if svg {
		return nativeeditor.DecodeSVG(raw)
	}
	bm, err := ui.DecodeBitmap(raw)
	if err != nil {
		return nil
	}
	return nativeeditor.BitmapPicture(bm)
}
