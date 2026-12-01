//go:build desktoptest

package desktop

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"leafmark/internal/nativeeditor"
)

// styledEditor 在桩编辑器之上记录排版设置，用来核对设置确实传到了编辑器。
type styledEditor struct {
	stubEditor
	family     string
	lineHeight float32
	width      float32
	focus      bool
	typewriter bool
}

func (e *styledEditor) SetFontFamily(family string) { e.family = family }
func (e *styledEditor) SetLineHeight(v float32)     { e.lineHeight = v }
func (e *styledEditor) SetReadingWidth(v float32)   { e.width = v }
func (e *styledEditor) SetFocusMode(on bool)        { e.focus = on }
func (e *styledEditor) SetTypewriter(on bool)       { e.typewriter = on }

func useStyledEditors(t *testing.T) {
	t.Helper()
	prev := newDocumentEditor
	newDocumentEditor = func(markdown string) documentEditor {
		return &styledEditor{stubEditor: stubEditor{text: markdown}}
	}
	t.Cleanup(func() { newDocumentEditor = prev })
}

func TestSettingsValidationFallsBackPerField(t *testing.T) {
	bad := nativeSettings{Font: "comic", FontSize: 99, LineHeight: 9, ReadingWidth: "huge", Theme: "neon", FocusMode: true}
	bad.Shortcuts = defaultNativeShortcuts()
	bad.Shortcuts.Save = "s" // 没有修饰键
	got := bad.normalized()
	want := defaultNativeSettings()
	want.AutoSave, want.FocusMode = false, true
	if got != want {
		t.Fatalf("非法字段应逐项回落默认：%+v", got)
	}
	if err := saveNativeSettings(bad); err == nil {
		t.Fatal("不应保存无效设置")
	}
	// 旧版设置文件只有三个字段，其余保持默认。
	t.Setenv("LEAFMARK_NATIVE_DATA_DIR", t.TempDir())
	dir, _ := nativeDataDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, nativeSettingsName), []byte(`{"fontSize":18,"theme":"dark","autoSave":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	old := loadNativeSettings()
	if old.FontSize != 18 || old.Theme != "dark" || old.AutoSave || old.Font != "newsreader" || old.LineHeight != 1.4 || old.Shortcuts != defaultNativeShortcuts() {
		t.Fatalf("旧设置迁移错误：%+v", old)
	}
}

func TestSettingsApplyToEveryEditor(t *testing.T) {
	app, _ := newTestApp(t)
	useStyledEditors(t)
	app.adopt(app.files.Current(), "正文")
	app.changeSettings(func(s *nativeSettings) {
		s.Font, s.FontSize, s.LineHeight, s.ReadingWidth, s.FocusMode, s.Typewriter = "mono", 18, 1.6, "narrow", true, true
	})
	check := func(where string) {
		t.Helper()
		e := app.active().editor.(*styledEditor)
		if e.size != 18 || e.family != editorFonts["mono"] || e.lineHeight != 1.6 || e.width != 600 || !e.focus || !e.typewriter {
			t.Fatalf("%s：设置未应用到编辑器：%+v", where, e)
		}
	}
	check("已打开的标签")
	if app.sidebar != 0 {
		t.Fatal("专注模式应收起侧栏")
	}
	app.adopt(app.files.New(), "")
	check("新标签")
	app.command("source")
	app.command("source")
	check("切回原位编辑")
	app.changeSettings(func(s *nativeSettings) { s.FocusMode = false })
	if app.sidebar != 248 {
		t.Fatal("关闭专注模式应恢复侧栏")
	}
}

func TestShortcutValidationConflictAndParsing(t *testing.T) {
	for raw, want := range map[string]string{"mod-S": "Mod-s", "Shift-Alt-F3": "Alt-Shift-F3", "cmd-,": "Meta-,", "Ctrl-Alt-k": "Ctrl-Alt-k"} {
		if got, problem := validateShortcut(raw); got != want || problem != "" {
			t.Fatalf("%q 规范化为 %q（%s），预期 %q", raw, got, problem, want)
		}
	}
	for _, raw := range []string{"s", "Shift-s", "Mod-Ctrl-s", "Mod-Mod-s", "Mod-enter", "Mod-c", "Mod-z", "Mod-Shift-n", "Mod-p", "Alt-F4", "Mod-F5", "Hyper-s"} {
		if got, problem := validateShortcut(raw); problem == "" {
			t.Fatalf("%q 应被拒绝，得到 %q", raw, got)
		}
	}
	bindings := defaultNativeShortcuts()
	if other := shortcutConflict(bindings, "find", "Mod-s"); other != "save" {
		t.Fatalf("应与保存冲突：%q", other)
	}
	// Mod 在两个平台分别等于 Meta 与 Ctrl，显式写法同样算冲突。
	if shortcutConflict(bindings, "find", "Ctrl-s") != "save" || shortcutConflict(bindings, "find", "Meta-s") != "save" {
		t.Fatal("跨平台重合未被发现")
	}
	if shortcutConflict(bindings, "find", "Mod-f") != "" || shortcutConflict(bindings, "find", "Mod-Alt-f") != "" {
		t.Fatal("自身或未占用的组合不应冲突")
	}
	bindings.Bold = "Mod-s"
	if checkedShortcuts(bindings) != defaultNativeShortcuts() {
		t.Fatal("互相冲突的绑定应整体回落默认")
	}
	defaults := defaultNativeShortcuts()
	for _, item := range shortcutActions {
		binding := *defaults.binding(item.id)
		mods, key, ok := parseShortcut(binding)
		if !ok || recordedShortcut(mods, key) != binding {
			t.Fatalf("%s 解析与录制不互逆：%q → %q", item.label, binding, recordedShortcut(mods, key))
		}
	}
	if recordedShortcut(ui.Cmd, ui.KeyEnter) != "" {
		t.Fatal("不支持的主键不应生成绑定")
	}
}

func TestCloseShortcutOnlyClosesSelectedTab(t *testing.T) {
	app, _ := newTestApp(t)
	useStubEditors(t)
	app.adopt(app.files.Current(), "未保存的欢迎文档")
	app.syncAll()
	welcomeID := app.active().id
	path := filepath.Join(t.TempDir(), "当前文档.md")
	if err := os.WriteFile(path, []byte("已保存正文"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := app.files.store.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	app.adopt(doc, doc.Content)
	view := ui.NewTester(app.View, 1100, 760)
	view.Key(ui.Cmd, ui.KeyW)
	view.Frame()
	if app.tabByID(doc.ID) != nil || app.tabByID(welcomeID) == nil || app.closePrompt {
		t.Fatal("关闭当前已保存标签不应询问其他标签或关闭它们")
	}
	// 应用只在 macOS 安装此菜单；Windows 的默认窗口菜单仍可关闭窗口。
	if runtime.GOOS != "darwin" {
		return
	}
	menu := nativeApplicationMenu(app)
	var inspect func([]*mygo.MenuItem)
	inspect = func(items []*mygo.MenuItem) {
		for _, item := range items {
			if item.Role == mygo.RoleClose || item.Role == mygo.RoleFileMenu {
				t.Fatal("系统菜单不能抢占关闭标签的快捷键")
			}
			inspect(item.Submenu)
		}
	}
	inspect(menu.Items())
	if item := menu.ItemByID("close-tab"); item == nil || item.Click == nil || item.Accelerator != "" {
		t.Fatal("菜单关闭应调用标签命令，快捷键由可自定义绑定统一处理")
	}
	if item := menu.ItemByID("close-other-tabs"); item == nil || item.Click == nil || item.Accelerator != "" {
		t.Fatal("菜单关闭其他标签应调用标签命令，且不绑定系统快捷键")
	}
}

func TestCustomShortcutDrivesCommands(t *testing.T) {
	app, _ := newTestApp(t)
	useStubEditors(t)
	app.adopt(app.files.Current(), "正文")
	view := ui.NewTester(app.View, 1100, 760)
	view.Frame()
	view.Key(ui.Cmd, ui.KeyF)
	view.Frame()
	if !app.findOn {
		t.Fatal("默认的查找快捷键未生效")
	}
	app.findOn = false
	app.shortcutAction = "find"
	app.recordShortcut("Mod-s")
	if app.shortcutCandidate != "" || app.shortcutStatus != "与“保存”冲突，请录制其他组合键。" {
		t.Fatalf("冲突的组合不应成为候选：%q %q", app.shortcutCandidate, app.shortcutStatus)
	}
	app.recordShortcut("Mod-Alt-f")
	if app.shortcutCandidate != "Mod-Alt-f" {
		t.Fatalf("可用组合未成为候选：%q", app.shortcutStatus)
	}
	app.changeSettings(func(s *nativeSettings) { s.Shortcuts.Find = "Mod-Alt-f" })
	view.Key(ui.Cmd, ui.KeyF)
	view.Frame()
	if app.findOn {
		t.Fatal("旧绑定不应继续生效")
	}
	view.Key(ui.Cmd|ui.Alt, ui.KeyF)
	view.Frame()
	if !app.findOn {
		t.Fatal("新绑定未生效")
	}
}

func TestSettingsPageSectionsAndControls(t *testing.T) {
	app, _ := newTestApp(t)
	useStyledEditors(t)
	app.adopt(app.files.Current(), "正文")
	app.settingsOn = true
	for _, theme := range []string{"light", "dark"} {
		app.settings.Theme = theme
		for _, size := range [][2]int{{1100, 760}, {660, 620}, {500, 620}} {
			view := ui.NewTester(app.View, size[0], size[1])
			for _, tab := range settingsTabs {
				app.settingsSection = tab.id
				view.Frame()
				if !view.HasText(tab.intro) {
					t.Fatalf("%s %v：“%s”页没有渲染", theme, size, tab.label)
				}
			}
		}
	}
	app.settings.Theme = "light"
	view := ui.NewTester(app.View, 1100, 760)
	app.settingsSection = "editor"
	view.Frame()
	var tops []float32
	for _, tab := range settingsTabs {
		r, found := view.Find(tab.label)
		if !found || r.H != 42 || r.W != sidebarDefaultWidth-44 {
			t.Fatalf("分类标签“%s”尺寸不符：%+v", tab.label, r)
		}
		tops = append(tops, r.Y)
	}
	for i := 1; i < len(tops); i++ {
		if tops[i]-tops[i-1] != 48 {
			t.Fatalf("分类标签应逐个排开，间隔 6：%v", tops)
		}
	}
	side, ok := view.Find("设置导航")
	if !ok || side.X != 8 || side.Y != 8 || side.W != sidebarDefaultWidth-16 || side.H != 744 {
		t.Fatalf("设置侧栏尺寸不符：%+v", side)
	}
	for _, text := range []string{"Leafmark", "排版与布局", "书写与保存", "个性化", "留一点空间，给书写。", "调整即时生效", "恢复默认设置"} {
		if !view.HasText(text) {
			t.Fatalf("编辑器页缺少 %q", text)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	click("增大字号")
	click("宽")
	click("切换自动保存")
	if app.settings.FontSize != 17 || app.settings.ReadingWidth != "wide" || app.settings.AutoSave {
		t.Fatalf("控件未改变设置：%+v", app.settings)
	}
	if e := app.active().editor.(*styledEditor); e.size != 17 || e.width != 1040 {
		t.Fatalf("设置未即时作用到编辑器：%+v", e)
	}
	if err := view.Click("选择正文字体"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("等宽"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("选择行高"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("1.8"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if app.settings.Font != "mono" || app.settings.LineHeight != 1.8 {
		t.Fatalf("下拉未改变设置：%+v", app.settings)
	}
	click("前往外观")
	if app.settingsSection != "appearance" || !view.HasText("Leafmark 深色") {
		t.Fatal("个性化入口应跳到外观页")
	}
	click("深色")
	if app.settings.Theme != "dark" {
		t.Fatalf("外观模式未切换：%s", app.settings.Theme)
	}
	view.SetSize(1100, 1000) // 快捷键列表较长，放大窗口让底部按钮进入可视区
	click("快捷键")
	click("自定义快捷键…")
	if !app.shortcutOpen || !view.HasText("快捷键设置") || !view.HasText("当前绑定：Mod-s") {
		t.Fatalf("快捷键设置对话框未打开：%v %v", app.shortcutOpen, view.Texts())
	}
	click("返回")
	click("通用")
	if app.shortcutOpen || app.settingsSection != "general" {
		t.Fatalf("未进入通用页：%v %s %v", app.shortcutOpen, app.settingsSection, view.Texts())
	}
	click("切换专注模式")
	click("切换打字机模式")
	if !app.settings.FocusMode || !app.settings.Typewriter {
		t.Fatalf("书写习惯开关未生效：%+v", app.settings)
	}
	if !view.HasText("当前版本：开发版") || !view.HasText("检查更新") {
		t.Fatal("通用页缺少软件更新")
	}
	if err := view.Click("开始清理恢复草稿"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("清理后无法恢复，是否继续？") {
		t.Fatal("清理前应先确认")
	}
	click("确认清理")
	if app.confirmClear != "" || app.settingsStatus != "清理恢复草稿完成" {
		t.Fatalf("清理状态错误：%q", app.settingsStatus)
	}
	click("恢复默认设置")
	want := defaultNativeSettings()
	if app.settings != want {
		t.Fatalf("未恢复默认设置：%+v", app.settings)
	}
	// 设置页里不响应文档快捷键，Escape 返回书写。
	tabs := len(app.tabs)
	view.Key(ui.Cmd, ui.KeyN)
	view.Frame()
	if len(app.tabs) != tabs {
		t.Fatal("设置页里不应新建文档")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if app.settingsOn {
		t.Fatal("Escape 应返回书写")
	}
}

// 预览外圈是当前生效主题的状态标识；检查实际绘制，覆盖系统外观切换。
func TestSettingsThemePreviewSelection(t *testing.T) {
	app, _ := newTestApp(t)
	useStubEditors(t)
	app.adopt(app.files.Current(), "正文")
	app.settingsOn, app.settingsSection = true, "appearance"
	for _, theme := range []string{"light", "dark", "system"} {
		for _, systemDark := range []bool{false, true} {
			app.settings.Theme = theme
			view := ui.NewTester(app.View, 1100, 760)
			view.SetDark(systemDark)
			view.Frame()
			effectiveDark := theme == "dark" || theme == "system" && systemDark
			image := view.Image()
			for i, name := range []string{"Leafmark 浅色预览", "Leafmark 深色预览"} {
				r, found := view.Find(name)
				if !found || r.W <= 0 || r.H < 340 {
					t.Fatalf("%s 系统深色=%v：预览尺寸不符：%s %+v", theme, systemDark, name, r)
				}
				// 取顶边中点，避开圆角和正文；未选中卡片应直接显示填充。
				want := settingsColors(i == 1).fill
				if (i == 1) == effectiveDark {
					want = settingsColors(effectiveDark).accent
				}
				got := image.RGBAAt(int(r.X+r.W/2), int(r.Y+1))
				if got.R != want.R || got.G != want.G || got.B != want.B || got.A != want.A {
					t.Fatalf("%s 系统深色=%v：%s 顶边颜色=%v，预期=%v", theme, systemDark, name, got, want)
				}
			}
		}
	}
}

// 同时检查文字对比度与交互状态，防止只覆盖主色而漏掉控件库的蓝色默认值。
func TestNativeThemeSharedColorsAndContrast(t *testing.T) {
	luminance := func(c ui.Color) float64 {
		value := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= .04045 {
				return x / 12.92
			}
			return math.Pow((x+.055)/1.055, 2.4)
		}
		return .2126*value(c.R) + .7152*value(c.G) + .0722*value(c.B)
	}
	contrast := func(a, b ui.Color) float64 {
		x, y := luminance(a), luminance(b)
		return (max(x, y) + .05) / (min(x, y) + .05)
	}
	for _, dark := range []bool{false, true} {
		theme, settings, source := nativeTheme(dark), settingsColors(dark), sourcePalette(dark)
		if settings.paper != theme.Background || settings.fill != theme.Surface || settings.ink != theme.Text || settings.muted != theme.TextMuted || settings.accent != theme.Accent {
			t.Fatalf("深色=%v：设置页与书写界面的语义色不一致", dark)
		}
		if source.link != theme.Accent || source.mark != theme.TextMuted || source.math != theme.Text {
			t.Fatalf("深色=%v：源码色未复用界面语义色", dark)
		}
		for _, color := range []ui.Color{theme.SurfaceHover, theme.SurfacePressed, theme.AccentHover, theme.AccentPressed, theme.Selection, theme.Focus} {
			if color.R < color.G || color.G < color.B {
				t.Fatalf("深色=%v：交互状态残留冷色 %v", dark, color)
			}
		}
		for _, background := range []ui.Color{theme.Accent, theme.AccentHover, theme.AccentPressed} {
			if ratio := contrast(theme.AccentText, background); ratio < 4.5 {
				t.Fatalf("深色=%v：主要按钮文字对比度不足：%.2f", dark, ratio)
			}
		}
		for _, background := range []ui.Color{theme.Background, settings.fill, settings.fillStrong, settings.selected} {
			if ratio := contrast(theme.Text, background); ratio < 4.5 {
				t.Fatalf("深色=%v：设置主文字对比度不足：%.2f", dark, ratio)
			}
		}
		if ratio := contrast(theme.TextMuted, theme.Background); ratio < 4.5 {
			t.Fatalf("深色=%v：纸面次文字对比度不足：%.2f", dark, ratio)
		}
		if dark && contrast(theme.TextMuted, settings.fill) < 4.5 {
			t.Fatal("深色设置分组的说明文字对比度不足")
		}
	}
}

func TestSettingsSharesResizedSidebar(t *testing.T) {
	app, _ := newTestApp(t)
	useStubEditors(t)
	app.settings.SidebarWidth = 320
	view := ui.NewTester(app.View, 1100, 760)
	view.Frame()
	main, ok := view.Find("文档导航")
	if !ok {
		t.Fatal("未找到主侧栏")
	}
	app.settingsOn = true
	view.Frame()
	settings, ok := view.Find("设置导航")
	if !ok || settings.X != main.X || settings.W != main.W {
		t.Fatalf("切换设置后侧栏不一致：主界面 %+v，设置 %+v", main, settings)
	}
	menu := nativeApplicationMenu(app)
	for _, id := range []string{"settings", "check-updates"} {
		item := menu.ItemByID(id)
		if item == nil || item.Click == nil {
			t.Fatalf("缺少菜单命令：%s", id)
		}
	}
	app.settingsOn = false
	menu.ItemByID("settings").Click(nil, nil)
	if !app.settingsOn {
		t.Fatal("菜单没有打开设置")
	}
	menu.ItemByID("settings").Click(nil, nil)
	if !app.settingsOn {
		t.Fatal("重复选择设置不应关闭设置")
	}
}

func TestCheckedShortcutsFallsBackPerItemAndKeepsValidCustom(t *testing.T) {
	defaults := defaultNativeShortcuts()

	// 1. 仅单条语法无效时，只回退该条，保留其余合法自定义绑定。
	oneInvalid := defaults
	oneInvalid.Save = "s" // 缺少修饰键
	oneInvalid.Find = "Mod-Alt-f"
	oneInvalid.Bold = "Shift-Alt-F3" // 同时检查规范化
	got := checkedShortcuts(oneInvalid)
	if got.Save != defaults.Save || got.Find != "Mod-Alt-f" || got.Bold != "Alt-Shift-F3" {
		t.Fatalf("单条无效不应重置其余自定义绑定：%+v", got)
	}

	// 2. 某条自定义与默认值冲突时，仅回退冲突项，保留其他无辜自定义项。
	conflictWithDefault := defaults
	conflictWithDefault.Save = "Mod-b" // 与默认 Bold 冲突
	conflictWithDefault.Find = "Mod-Alt-f"
	got = checkedShortcuts(conflictWithDefault)
	if got.Save != defaults.Save || got.Bold != defaults.Bold || got.Find != "Mod-Alt-f" {
		t.Fatalf("与默认冲突应只回退冲突项并保留其他自定义：%+v", got)
	}

	// 3. 两条自定义互撞时，保留先出现的项，回退后一项，保留其余自定义项。
	twoCustomConflict := defaults
	twoCustomConflict.Save = "Mod-Alt-k"
	twoCustomConflict.Open = "Mod-Alt-k"
	twoCustomConflict.Find = "Mod-Alt-f"
	got = checkedShortcuts(twoCustomConflict)
	if got.Save != "Mod-Alt-k" || got.Open != defaults.Open || got.Find != "Mod-Alt-f" {
		t.Fatalf("两条自定义冲突应只回退后者：%+v", got)
	}

	// 4. 合法互换两个绑定时完整保留。
	swapped := defaults
	swapped.Save = defaults.Bold
	swapped.Bold = defaults.Save
	got = checkedShortcuts(swapped)
	if got != swapped {
		t.Fatalf("合法互换的绑定不应被回退：%+v", got)
	}

	// 5. 连锁冲突：Save 无效回退为 Mod-s，恰好与自定义 Find="Mod-s" 冲突，应消解冲突且保留无辜的 Bold。
	chained := defaults
	chained.Save = "invalid"
	chained.Find = "Mod-s"
	chained.Bold = "Mod-Alt-b"
	got = checkedShortcuts(chained)
	if got.Save != defaults.Save || got.Find != defaults.Find || got.Bold != "Mod-Alt-b" {
		t.Fatalf("连锁冲突消解失败：%+v", got)
	}
	for _, item := range shortcutActions {
		if other := shortcutConflict(got, item.id, *got.binding(item.id)); other != "" {
			t.Fatalf("校验结果仍残留冲突：%s 与 %s", item.id, other)
		}
	}
}

func TestParsedShortcutsCacheAndFunctionKeys(t *testing.T) {
	defaults := defaultNativeShortcuts()
	parsed := parsedShortcuts(defaults)
	for i, item := range shortcutActions {
		mods, key, ok := parseShortcut(*defaults.binding(item.id))
		if !ok || parsed[i] != (parsedShortcut{mods: mods, key: key, ok: ok}) {
			t.Fatalf("预解析结果与 parseShortcut 不一致：%s %+v", item.id, parsed[i])
		}
	}
	// 再次调用应命中缓存并返回一致结果。
	if again := parsedShortcuts(defaults); again != parsed {
		t.Fatalf("缓存返回不一致：%+v != %+v", again, parsed)
	}
	// 修改其中一项绑定应刷新缓存。
	custom := defaults
	custom.Find = "Alt-Shift-F12"
	customParsed := parsedShortcuts(custom)
	for i, item := range shortcutActions {
		if item.id == "find" {
			want := parsedShortcut{mods: ui.Alt | ui.Shift, key: ui.KeyF12, ok: true}
			if customParsed[i] != want {
				t.Fatalf("更新绑定后缓存未刷新：got %+v, want %+v", customParsed[i], want)
			}
		}
	}
	// 核对功能键与非法输入边界。
	if mods, key, ok := parseShortcut("Ctrl-f1"); !ok || mods != ui.Ctrl || key != ui.KeyF1 {
		t.Fatalf("F1 解析异常：%v %v %v", mods, key, ok)
	}
	for _, bad := range []string{"", "Mod-", "Mod-F0", "Mod-F13", "Mod-F01", "Hyper-a"} {
		if _, _, ok := parseShortcut(bad); ok {
			t.Fatalf("非法快捷键 %q 不应解析成功", bad)
		}
	}
}

func TestSettingsPrebuiltOptionsAndCachedPalette(t *testing.T) {
	if len(settingsLineHeightValues) != 19 || len(settingsLineHeightLabels) != 19 {
		t.Fatalf("行高预构造选项数量异常：%d/%d", len(settingsLineHeightValues), len(settingsLineHeightLabels))
	}
	if settingsLineHeightLabels[0] != "1.3" || settingsLineHeightLabels[18] != "2.2" {
		t.Fatalf("行高边界选项不符：%q .. %q", settingsLineHeightLabels[0], settingsLineHeightLabels[18])
	}
	if len(shortcutActionLabels) != len(shortcutActions) {
		t.Fatalf("快捷键动作标签数量异常：%d", len(shortcutActionLabels))
	}
	for _, dark := range []bool{false, true} {
		p1, p2 := settingsColors(dark), settingsColors(dark)
		if p1 != p2 || p1.quoteRule != nativeeditor.QuoteRule(nativeTheme(dark)) {
			t.Fatalf("深色=%v：缓存调色板不一致", dark)
		}
	}
}
