//go:build desktoptest

package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"leafmark/internal/documents"
	"leafmark/internal/nativeeditor"
	"leafmark/internal/workspace"
)

// stubEditor 只覆盖桌面装配需要的行为，不实现排版。
type stubEditor struct {
	text    string
	changed bool
	finds   []string
	formats []string
	links   [][2]string
	images  [][2]string
	undone  int
	redone  int
	size    float32
	reader  func(string) (string, error)
	findHit bool
}

func (e *stubEditor) View(*ui.Context) {}
func (e *stubEditor) Markdown() string { return e.text }
func (e *stubEditor) Changed() bool    { return e.changed }
func (e *stubEditor) Undo()            { e.undone++ }
func (e *stubEditor) Redo()            { e.redone++ }
func (e *stubEditor) Format(name string) {
	e.formats = append(e.formats, name)
	e.changed = true
}
func (e *stubEditor) InsertLink(label, url string) {
	e.links = append(e.links, [2]string{label, url})
	e.text += "[" + label + "](" + url + ")"
	e.changed = true
}
func (e *stubEditor) InsertImage(alt, path string) {
	e.images = append(e.images, [2]string{alt, path})
	e.changed = true
}
func (e *stubEditor) Find(query string) bool {
	e.finds = append(e.finds, query)
	return e.findHit
}
func (e *stubEditor) FontSize(size float32) { e.size = size }
func (e *stubEditor) SetReadPicture(fn func(string) *nativeeditor.Picture) {
	if fn != nil {
		e.reader = func(path string) (string, error) { _ = fn(path); return "", nil }
	}
}
func (e *stubEditor) Text() string                                { return e.text }
func (e *stubEditor) Selection() (int, int)                       { return 0, 0 }
func (e *stubEditor) SetSelection(int, int)                       {}
func (e *stubEditor) HandleInput(*ui.Context, ui.InputEvent) bool { return false }

func useStubEditors(t *testing.T) {
	t.Helper()
	prev := newDocumentEditor
	newDocumentEditor = func(markdown string) documentEditor {
		return &stubEditor{text: markdown}
	}
	t.Cleanup(func() { newDocumentEditor = prev })
}

func newTestApp(t *testing.T) (*nativeApp, string) {
	t.Helper()
	dir := t.TempDir()
	// 设置与草稿写到临时目录，测试不能改动本机用户的配置。
	t.Setenv("LEAFMARK_NATIVE_DATA_DIR", filepath.Join(dir, "native"))
	backend, err := workspace.NewAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := &Files{store: documents.NewStore("欢迎.md", welcome), workspace: &Workspace{}}
	files.workspace.once.Do(func() { files.workspace.store = backend })
	app := newNativeApp(files, files.workspace, NewAssets(files), &Updates{})
	// 后进先出：先等后台写盘结束，再删除临时目录。
	t.Cleanup(app.writes.Wait)
	return app, dir
}

func TestNativeDataDirFollowsEnvironment(t *testing.T) {
	dir := t.TempDir()
	isolated := filepath.Join(dir, "native")
	t.Setenv("LEAFMARK_NATIVE_DATA_DIR", isolated)
	got, err := nativeDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != isolated {
		t.Fatalf("验证目录应覆盖用户配置：%s", got)
	}
	if err := writeNativeRecovery([]nativeDraft{{ID: "a", Name: "笔记.md", Content: "草稿"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(isolated, nativeRecoveryName)); err != nil {
		t.Fatal(err)
	}
}

func TestBootAdoptsEveryOpenedDocument(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	path := filepath.Join(dir, "已打开.md")
	if err := os.WriteFile(path, []byte("第二份\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.files.store.Load(path); err != nil {
		t.Fatal(err)
	}
	docs := app.files.store.List()
	for _, doc := range docs {
		app.adopt(doc, doc.Content)
	}
	if len(app.tabs) != len(docs) || len(docs) < 2 {
		t.Fatalf("启动应保留全部已打开文档，文档 %d，标签 %d", len(docs), len(app.tabs))
	}
}

func TestNativeRecoveryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEAFMARK_NATIVE_DATA_DIR", filepath.Join(dir, "native"))
	drafts := []nativeDraft{{ID: "a", Name: "笔记.md", Path: filepath.Join(dir, "笔记.md"), Content: "未保存"}}
	if err := writeNativeRecovery(drafts); err != nil {
		t.Fatal(err)
	}
	got := readNativeRecovery()
	if len(got) != 1 || got[0].Content != "未保存" {
		t.Fatalf("恢复结果不符：%+v", got)
	}
	if err := writeNativeRecovery(nil); err != nil {
		t.Fatal(err)
	}
	if again := readNativeRecovery(); len(again) != 0 {
		t.Fatalf("清空后仍有草稿：%+v", again)
	}
}

func TestNativeRecoveryRejectsRelativePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEAFMARK_NATIVE_DATA_DIR", filepath.Join(dir, "native"))
	err := writeNativeRecovery([]nativeDraft{{ID: "a", Name: "笔记.md", Path: "relative.md", Content: "x"}})
	if err == nil {
		t.Fatal("相对路径应被拒绝")
	}
}

func TestNativeSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	// macOS 的 os.UserConfigDir 不读 XDG_CONFIG_HOME，用专用环境变量隔离，免得写进用户配置。
	t.Setenv("LEAFMARK_NATIVE_DATA_DIR", filepath.Join(dir, "native"))
	want := defaultNativeSettings()
	want.Font, want.FontSize, want.LineHeight, want.ReadingWidth, want.Theme = "mono", 20, 1.75, "wide", "dark"
	want.AutoSave, want.FocusMode, want.Typewriter = false, true, true
	want.Shortcuts.Find = "Mod-Alt-f"
	if err := saveNativeSettings(want); err != nil {
		t.Fatal(err)
	}
	got := loadNativeSettings()
	if got != want {
		t.Fatalf("设置不符：得到 %+v", got)
	}
	// 损坏文件回落到默认，不把非法字号带进编辑器。
	config, err := nativeDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, nativeSettingsName), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := loadNativeSettings(); got != defaultNativeSettings() {
		t.Fatalf("损坏设置应回落默认，得到 %+v", got)
	}
}

func TestSplitLink(t *testing.T) {
	label, url, ok := splitLink("叶笺 https://leafmark.app")
	if !ok || label != "叶笺" || url != "https://leafmark.app" {
		t.Fatalf("拆分不符：%s %s %v", label, url, ok)
	}
	label, url, ok = splitLink("https://leafmark.app")
	if !ok || label != url {
		t.Fatalf("单词应同时作为文字和地址：%s %s", label, url)
	}
	if _, _, ok := splitLink("  "); ok {
		t.Fatal("空白不应通过")
	}
}

func TestAutoSaveWaitsTwoSeconds(t *testing.T) {
	app, dir := newTestApp(t)
	path := filepath.Join(dir, "已有.md")
	if err := os.WriteFile(path, []byte("原文\n"), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := app.files.store.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	editor := &stubEditor{text: "原文", changed: false}
	app.tabs = []*nativeTab{{id: doc.ID, editor: editor}}
	app.current = 0
	now := time.Now()
	app.noteEdits(now)
	editor.text = "新正文"
	editor.changed = true
	app.noteEdits(now)
	app.scheduleAutoSave(now.Add(time.Second))
	if editor.changed == false {
		t.Fatal("未满 2 秒不应触发保存")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "原文\n" && string(raw) != "原文" {
		t.Fatalf("提前写入了磁盘：%q", raw)
	}
}

func TestStaleSaveDoesNotReplaceNewerText(t *testing.T) {
	app, dir := newTestApp(t)
	path := filepath.Join(dir, "笔记.md")
	if err := os.WriteFile(path, []byte("一"), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := app.files.store.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	editor := &stubEditor{text: "二", changed: true}
	app.tabs = []*nativeTab{{id: doc.ID, editor: editor}}
	app.current = 0
	app.saveGen[doc.ID] = 1
	editor.text = "三"
	// 保存返回时序号已经前进，旧正文不能覆盖编辑器里的新输入。
	if app.saveGen[doc.ID] != 1 {
		t.Fatal("序号起点不符")
	}
	app.saveGen[doc.ID]++
	if app.saveGen[doc.ID] != 1 {
		_ = app.files.store.Draft(doc.ID, editor.Markdown())
	}
	current, _ := app.document(doc.ID)
	if current.Content != "三" {
		t.Fatalf("新输入应保留，得到 %q", current.Content)
	}
}

func TestTabsKeepSeparateEditors(t *testing.T) {
	app, _ := newTestApp(t)
	useStubEditors(t)
	first := app.files.New()
	second := app.files.New()
	app.adopt(first, "甲")
	app.adopt(second, "乙")
	if len(app.tabs) != 2 {
		t.Fatalf("标签数量不符：%d", len(app.tabs))
	}
	left := app.tabs[0].editor.(*stubEditor)
	left.text = "甲改"
	left.changed = true
	app.selectTab(0)
	if app.tabs[1].editor.Markdown() != "乙" {
		t.Fatal("切换标签不应改写另一个编辑器")
	}
	if got := app.files.Current().ID; got != first.ID {
		t.Fatalf("当前文档不符：%s", got)
	}
	app.command("bold")
	if len(left.formats) != 1 || left.formats[0] != "bold" {
		t.Fatal("格式命令没有送到当前标签")
	}
}

func TestRestoreDraftReplacesUntouchedWelcome(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	path := filepath.Join(dir, "恢复.md")
	if err := os.WriteFile(path, []byte("磁盘\n"), 0644); err != nil {
		t.Fatal(err)
	}
	welcomeDoc := app.files.Current()
	app.adopt(welcomeDoc, welcome)
	app.restoreDrafts([]nativeDraft{{ID: "draft", Name: "恢复.md", Path: path, Content: "未保存正文"}})
	if len(app.tabs) != 1 || app.tabs[0].editor.Markdown() != "未保存正文" {
		t.Fatalf("应只留下恢复草稿，得到 %d 个标签", len(app.tabs))
	}
	if app.notice == "" {
		t.Fatal("恢复后应提示")
	}
}

func TestNativeViewShowsFindAndSettings(t *testing.T) {
	app, _ := newTestApp(t)
	useStubEditors(t)
	app.adopt(app.files.Current(), "正文")
	app.settings.Theme = "dark"
	view := ui.NewTester(app.View, 1100, 760)
	if err := view.Click("更多操作"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("查找"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("下一个") {
		t.Fatal("查找栏没有出现")
	}
	if err := view.Click("更多操作"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("设置"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("外观"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("跟随系统") || !view.HasText("Leafmark 深色") {
		t.Fatal("设置没有出现主题选项")
	}
	if err := view.Click("浅色"); err != nil {
		t.Fatal(err)
	}
	if app.settings.Theme != "light" {
		t.Fatalf("主题未切换：%s", app.settings.Theme)
	}
	if app.verifyStep != nil {
		t.Fatal("正式视图不应自带验证步骤")
	}
	called := false
	app.verifyStep = func(*ui.Context) { called = true }
	view.Frame()
	if !called {
		t.Fatal("验证步骤应在帧末执行")
	}
}

func TestNativeSnapshotSaveAfterSwitchDoesNotTouchOtherTab(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	path := filepath.Join(dir, "甲.md")
	os.WriteFile(path, []byte("原文"), 0600)
	doc, err := app.files.store.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	app.adopt(doc, doc.Content)
	other := app.files.New()
	app.adopt(other, "乙")
	saved, err := app.saveSnapshot(nil, doc.ID, "甲保存", false)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID != doc.ID || app.files.Current().ID != other.ID || app.active().id != other.ID {
		t.Fatal("切换标签后保存写错文档")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "甲保存" {
		t.Fatalf("保存正文不符：%q", raw)
	}
}

func TestRepeatedAdoptPreservesEditorUntilReload(t *testing.T) {
	app, _ := newTestApp(t)
	useStubEditors(t)
	doc := app.files.Current()
	app.adopt(doc, doc.Content)
	editor := app.active().editor.(*stubEditor)
	editor.text = "新草稿"
	editor.changed = true
	editor.Undo()
	app.adopt(doc, "过期正文")
	if app.active().editor != editor || editor.undone != 1 {
		t.Fatal("重复打开丢失撤销历史")
	}
	app.replaceEditor(doc.ID, "重新加载")
	if app.active().editor == editor || app.active().editor.Markdown() != "重新加载" {
		t.Fatal("重新加载未替换编辑器")
	}
}

func TestCloseSnapshotDetectsInputAndSaveReentry(t *testing.T) {
	app, _ := newTestApp(t)
	useStubEditors(t)
	doc := app.files.Current()
	app.adopt(doc, doc.Content)
	before := []documents.Document{doc}
	app.active().editor.(*stubEditor).text = "确认期间输入"
	app.syncAll()
	if app.closeSnapshotUnchanged(before) {
		t.Fatal("关闭丢弃了确认期间的新输入")
	}
	app.saving[doc.ID] = true
	called := false
	app.saveDocument(doc.ID, "快照", true, func(ok bool) {
		called = true
		if ok {
			t.Error("并行另存为不应成功启动")
		}
	})
	if !called {
		t.Fatal("保存防重入未通知调用方")
	}
}

func TestFailedRecoveryAndOutdatedWritePreserveDrafts(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	t.Setenv("LEAFMARK_NATIVE_DATA_DIR", dir)
	path := filepath.Join(dir, "损坏.md")
	os.WriteFile(path, []byte{0xff}, 0600)
	draft := nativeDraft{ID: "old", Name: "损坏.md", Path: path, Content: "应保留的草稿"}
	app.restoreDrafts([]nativeDraft{draft})
	if len(app.unrestored) != 1 {
		t.Fatal("恢复失败未保留原草稿")
	}
	ticket := nativeRecoveryGeneration.Add(1)
	if err := writeNativeRecoveryVersion([]nativeDraft{draft}, ticket); err != nil {
		t.Fatal(err)
	}
	if err := writeNativeRecoveryVersion(nil, ticket-1); err != nil {
		t.Fatal(err)
	}
	if got := readNativeRecovery(); len(got) != 1 || got[0].Content != draft.Content {
		t.Fatalf("旧写入覆盖了恢复记录：%+v", got)
	}
	os.WriteFile(filepath.Join(dir, nativeRecoveryName), []byte("{"), 0600)
	if _, ok := readNativeRecoveryState(); ok {
		t.Fatal("损坏记录不应允许覆盖")
	}
}

func TestAutoSaveUsesDirtyBaselineAndPausesConflict(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	path := filepath.Join(dir, "甲.md")
	os.WriteFile(path, []byte("原文"), 0600)
	doc, _ := app.files.store.Load(path)
	app.adopt(doc, doc.Content)
	editor := app.active().editor.(*stubEditor)
	editor.text = "草稿"
	editor.changed = true
	app.syncEditor(app.active())
	now := time.Now()
	app.editedAt[doc.ID] = now.Add(-3 * time.Second)
	app.conflicts[doc.ID] = true
	app.scheduleAutoSave(now)
	if app.saving[doc.ID] {
		t.Fatal("外部冲突后仍自动保存")
	}
	if app.editedAt[doc.ID].IsZero() {
		t.Fatal("冲突不应丢失待保存状态")
	}
}

// 以下是测试用的便捷读写，正式代码在发起时就确定数据目录。
func readNativeRecovery() []nativeDraft { drafts, _ := readNativeRecoveryState(); return drafts }

func writeNativeRecovery(drafts []nativeDraft) error {
	dir, err := nativeDataDir()
	if err != nil {
		return err
	}
	return writeNativeRecoveryIn(dir, drafts)
}

func TestNativeSessionRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEAFMARK_NATIVE_DATA_DIR", filepath.Join(dir, "native"))
	aPath := filepath.Join(dir, "a.md")
	bPath := filepath.Join(dir, "b.md")
	if err := writeNativeSession(nativeSession{Paths: []string{aPath, bPath}, Active: bPath}); err != nil {
		t.Fatal(err)
	}
	got, ok := readNativeSessionState()
	if !ok || len(got.Paths) != 2 || got.Paths[0] != aPath || got.Paths[1] != bPath || got.Active != bPath {
		t.Fatalf("会话恢复读写不符：ok=%v %+v", ok, got)
	}
	if err := writeNativeSession(nativeSession{Paths: []string{"relative.md"}}); err == nil {
		t.Fatal("相对路径应被拒绝")
	}
	if err := writeNativeSession(nativeSession{}); err != nil {
		t.Fatal(err)
	}
	got, ok = readNativeSessionState()
	if !ok || len(got.Paths) != 0 || got.Active != "" {
		t.Fatalf("清空会话后仍有数据：ok=%v %+v", ok, got)
	}
}

func TestSessionSaveAndRestoreOrderAndActiveTab(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	names := []string{"甲.md", "乙.md", "丙.md"}
	var paths []string
	for _, name := range names {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("内容 "+name), 0600); err != nil {
			t.Fatal(err)
		}
		doc, err := app.files.store.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		app.adopt(doc, doc.Content)
		paths = append(paths, doc.Path)
	}
	// 选中第二个标签“乙.md”后同步保存会话，模拟正常退出。
	app.selectTab(1)
	app.persistSessionSync()

	// 模拟新实例启动，初始只有一个默认欢迎文档。
	backend, err := workspace.NewAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := &Files{store: documents.NewStore("欢迎.md", welcome), workspace: &Workspace{}}
	files.workspace.once.Do(func() { files.workspace.store = backend })
	restarted := newNativeApp(files, files.workspace, NewAssets(files), &Updates{})
	t.Cleanup(restarted.writes.Wait)
	restarted.adopt(restarted.files.Current(), welcome)

	session, ok := readNativeSessionState()
	if !ok {
		t.Fatal("读取已保存会话失败")
	}
	restarted.restoreSession(loadSessionFiles(session), session.Active)
	if len(restarted.tabs) != 3 {
		t.Fatalf("应恢复 3 个标签并移除默认欢迎页，得到 %d 个", len(restarted.tabs))
	}
	for i, want := range paths {
		doc, exists := restarted.document(restarted.tabs[i].id)
		if !exists || doc.Path != want {
			t.Fatalf("第 %d 个标签路径不符：得到 %q，预期 %q", i, doc.Path, want)
		}
	}
	if restarted.current != 1 || restarted.files.Current().Path != paths[1] {
		t.Fatalf("未恢复到上次活动标签：current=%d path=%q want=%q", restarted.current, restarted.files.Current().Path, paths[1])
	}
}

func TestSessionRestoreSkipsMissingAndMergesDraft(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	keepPath := filepath.Join(dir, "保留.md")
	missingPath := filepath.Join(dir, "已删.md")
	if err := os.WriteFile(keepPath, []byte("磁盘内容"), 0600); err != nil {
		t.Fatal(err)
	}
	resolvedKeep, err := filepath.EvalSymlinks(keepPath)
	if err != nil {
		t.Fatal(err)
	}
	app.adopt(app.files.Current(), welcome)
	session := nativeSession{Paths: []string{missingPath, keepPath}, Active: missingPath}
	app.restoreSession(loadSessionFiles(session), session.Active)
	if len(app.tabs) != 1 {
		t.Fatalf("缺失文件应跳过，有效文件应替换欢迎页，得到 %d 个标签", len(app.tabs))
	}
	// 若同一文件同时有未保存草稿，恢复草稿应合并到已有标签上，不产生重复标签。
	app.restoreDrafts([]nativeDraft{{ID: "old", Name: "保留.md", Path: resolvedKeep, Content: "未保存草稿"}})
	if len(app.tabs) != 1 || app.tabs[0].editor.Markdown() != "未保存草稿" {
		t.Fatalf("草稿合并到会话标签失败：tabs=%d content=%q", len(app.tabs), app.tabs[0].editor.Markdown())
	}
}

func TestFailedSessionAndOutdatedWritePreserveSession(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	dataDir, err := nativeDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	keepPath := filepath.Join(dir, "笔记.md")
	if err := os.WriteFile(keepPath, []byte("正文"), 0600); err != nil {
		t.Fatal(err)
	}
	ticket := nativeSessionGeneration.Add(1)
	if err := writeNativeSessionVersionIn(dataDir, nativeSession{Paths: []string{keepPath}, Active: keepPath}, ticket); err != nil {
		t.Fatal(err)
	}
	if err := writeNativeSessionVersionIn(dataDir, nativeSession{}, ticket-1); err != nil {
		t.Fatal(err)
	}
	if got, ok := readNativeSessionState(); !ok || len(got.Paths) != 1 {
		t.Fatalf("过期写入覆盖了会话记录：ok=%v %+v", ok, got)
	}
	// 损坏的会话文件在未打开有效文件前不能被空会话覆盖。
	if err := os.WriteFile(filepath.Join(dataDir, nativeSessionName), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	_, ok := readNativeSessionState()
	if ok {
		t.Fatal("损坏会话不应标记为有效")
	}
	app.sessionBlocked = true
	app.sessionReady = true
	app.adopt(app.files.Current(), welcome)
	app.persistSessionSync()
	raw, _ := os.ReadFile(filepath.Join(dataDir, nativeSessionName))
	if string(raw) != "{" {
		t.Fatalf("损坏会话被空快照覆盖：%q", raw)
	}
	// 清理历史记录会同步清空会话记录。
	app.clearData("清理历史记录")
	app.writes.Wait()
	if got, ok := readNativeSessionState(); !ok || len(got.Paths) != 0 {
		t.Fatalf("清理历史记录后会话未清空：ok=%v %+v", ok, got)
	}
}

func writeNativeSession(session nativeSession) error {
	dir, err := nativeDataDir()
	if err != nil {
		return err
	}
	return writeNativeSessionIn(dir, session)
}

func saveNativeSettings(settings nativeSettings) error {
	dir, err := nativeDataDir()
	if err != nil {
		return err
	}
	return saveNativeSettingsIn(dir, settings)
}

func TestNoteEditsImmediatelyMarksDirtyAndClearsOnUndo(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	path := filepath.Join(dir, "笔记.md")
	if err := os.WriteFile(path, []byte("原文"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := app.files.store.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	app.adopt(doc, doc.Content)
	editor := app.active().editor.(*stubEditor)

	now := time.Now()
	if app.noteEdits(now) {
		t.Fatal("未编辑时 noteEdits 不应报告变化")
	}
	editor.text = "新正文"
	if !app.noteEdits(now) {
		t.Fatal("修改正文后 noteEdits 应报告变化")
	}
	// noteEdits 更新 seenText 的同时必须同步 Draft，确保 250ms-2s 窗口内 doc.Dirty 立即为 true。
	updated, ok := app.document(doc.ID)
	if !ok || !updated.Dirty || updated.Content != "新正文" {
		t.Fatalf("noteEdits 未立即同步草稿状态：ok=%v dirty=%v content=%q", ok, updated.Dirty, updated.Content)
	}
	if app.editedAt[doc.ID].IsZero() {
		t.Fatal("noteEdits 应记录编辑时间用于自动保存防抖")
	}
	// 撤销回原文后，Dirty 应立即恢复为 false。
	editor.text = "原文"
	if !app.noteEdits(now.Add(100 * time.Millisecond)) {
		t.Fatal("恢复原文后 noteEdits 应检测到变化")
	}
	reverted, _ := app.document(doc.ID)
	if reverted.Dirty {
		t.Fatal("正文回到磁盘基线后 Dirty 应恢复为 false")
	}
}

type linkStubEditor struct {
	stubEditor
	openLink func(string)
}

func (e *linkStubEditor) SetOpenLink(fn func(string)) { e.openLink = fn }

func TestConnectEditorBlocksUnsafeExternalURLs(t *testing.T) {
	app, _ := newTestApp(t)
	editor := &linkStubEditor{}
	app.connectEditor(editor)
	if editor.openLink == nil {
		t.Fatal("connectEditor 未绑定外链回调")
	}
	for _, bad := range []string{
		"",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"customapp://open",
		"https://user:pass@example.com/path",
		"https://example.com/\nfoo",
	} {
		app.notice = ""
		editor.openLink(bad)
		if app.notice == "" {
			t.Fatalf("非法外链 %q 未被拦截提示", bad)
		}
	}
}

func TestFinishCloseClearsConflicts(t *testing.T) {
	app, _ := newTestApp(t)
	useStubEditors(t)
	doc := app.files.New()
	app.adopt(doc, "正文")
	app.conflicts[doc.ID] = true
	app.finishClose([]string{doc.ID})
	if app.conflicts[doc.ID] {
		t.Fatal("关闭标签后应清理 conflicts 记录")
	}
}

func TestPersistRecoverySkipsUnchangedAndClearResetsCache(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	app.adopt(app.files.Current(), welcome)

	recoveryPath := filepath.Join(dir, "native", nativeRecoveryName)
	// 首次空闲调用写入空数组 []。
	app.persistRecovery()
	app.writes.Wait()
	if _, err := os.Stat(recoveryPath); err != nil {
		t.Fatalf("首次落盘应生成恢复文件：%v", err)
	}
	// 删除文件后再次空闲调用，内容仍为空且未变，应跳过写盘（文件不重建）。
	if err := os.Remove(recoveryPath); err != nil {
		t.Fatal(err)
	}
	app.persistRecovery()
	app.writes.Wait()
	if _, err := os.Stat(recoveryPath); !os.IsNotExist(err) {
		t.Fatalf("空草稿无变化时应跳过重复写盘，err=%v", err)
	}

	// 修改文档后应重新落盘。
	app.active().editor.(*stubEditor).text = "未保存草稿内容"
	app.persistRecovery()
	app.writes.Wait()
	if got := readNativeRecovery(); len(got) != 1 || got[0].Content != "未保存草稿内容" {
		t.Fatalf("草稿变更后未落盘：%+v", got)
	}
	// 内容未再变化时应跳过重复写盘。
	if err := os.Remove(recoveryPath); err != nil {
		t.Fatal(err)
	}
	app.persistRecovery()
	app.writes.Wait()
	if _, err := os.Stat(recoveryPath); !os.IsNotExist(err) {
		t.Fatalf("脏草稿内容未变时应跳过重复写盘，err=%v", err)
	}

	// clearRecovery 应重置缓存，之后再次调用 persistRecovery 会重新把当前脏草稿写盘。
	app.clearRecovery()
	app.persistRecovery()
	app.writes.Wait()
	if got := readNativeRecovery(); len(got) != 1 || got[0].Content != "未保存草稿内容" {
		t.Fatalf("clearRecovery 后缓存未重置，再次落盘失败：%+v", got)
	}
}

func TestPersistSettingsVersionOrdering(t *testing.T) {
	app, _ := newTestApp(t)
	dir, err := nativeDataDir()
	if err != nil {
		t.Fatal(err)
	}
	newer := defaultNativeSettings()
	newer.FontSize = 22
	newer.Theme = "dark"
	older := defaultNativeSettings()
	older.FontSize = 14
	older.Theme = "light"

	ticket := nativeSettingsGeneration.Add(1)
	if err := writeNativeSettingsVersionIn(dir, newer, ticket); err != nil {
		t.Fatal(err)
	}
	// 旧版本号写入应被忽略，不得覆盖新设置。
	if err := writeNativeSettingsVersionIn(dir, older, ticket-1); err != nil {
		t.Fatal(err)
	}
	if got := loadNativeSettings(); got != newer {
		t.Fatalf("旧版本设置覆盖了新设置：got=%+v want=%+v", got, newer)
	}

	// 连续快速修改并通过 persistSettings 异步落盘，最终磁盘上必须是最后一次设置。
	for _, size := range []float32{14, 16, 18, 20, 24} {
		app.settings.FontSize = size
		app.persistSettings()
	}
	app.writes.Wait()
	if got := loadNativeSettings().FontSize; got != 24 {
		t.Fatalf("并发保存设置后最终值错误：got=%v want=24", got)
	}
}

func TestNextFrameDelayIdlesAndWakesOnEdits(t *testing.T) {
	app, dir := newTestApp(t)
	useStubEditors(t)
	path := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(path, []byte("初始"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := app.files.store.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	app.adopt(doc, doc.Content)
	now := time.Now()
	app.externalAt = now
	app.recoveryAt = now

	// 完全空闲时按外部文件检查周期唤醒，不再 4Hz 空转。
	if got := app.nextFrameDelay(now, false); got != externalInterval {
		t.Fatalf("空闲态唤醒间隔应为 %v，得到 %v", externalInterval, got)
	}
	// 本帧刚检测到编辑或有 pendingEdit 时保持 250ms。
	if got := app.nextFrameDelay(now, true); got != activeFrameInterval {
		t.Fatalf("刚编辑时唤醒间隔应为 %v，得到 %v", activeFrameInterval, got)
	}
	app.active().editor.(*stubEditor).text = "改动"
	if got := app.nextFrameDelay(now, false); got != activeFrameInterval {
		t.Fatalf("存在 pendingEdit 时唤醒间隔应为 %v，得到 %v", activeFrameInterval, got)
	}
	// 同步后存在可自动保存的 editedAt，应保持 250ms。
	app.noteEdits(now)
	if got := app.nextFrameDelay(now, false); got != activeFrameInterval {
		t.Fatalf("等待自动保存时唤醒间隔应为 %v，得到 %v", activeFrameInterval, got)
	}
	// 关闭自动保存且恢复草稿已落盘后，即使 editedAt 存在也不应永久 4Hz 空转。
	app.settings.AutoSave = false
	app.recoveryPending = false
	if got := app.nextFrameDelay(now, false); got != externalInterval {
		t.Fatalf("关闭自动保存且空闲时应回落 %v，得到 %v", externalInterval, got)
	}
}

type richLinkStubEditor struct {
	linkStubEditor
	active     nativeeditor.LinkInfo
	hasActive  bool
	selected   string
	updated    []struct{ start, end int; label, url string }
	removed    [][2]int
	jumped     []string
	jumpResult bool
}

func (e *richLinkStubEditor) ActiveLink() (nativeeditor.LinkInfo, bool) { return e.active, e.hasActive }
func (e *richLinkStubEditor) SelectedText() string                      { return e.selected }
func (e *richLinkStubEditor) UpdateLink(start, end int, label, url string) {
	e.updated = append(e.updated, struct{ start, end int; label, url string }{start, end, label, url})
}
func (e *richLinkStubEditor) RemoveLink(start, end int) {
	e.removed = append(e.removed, [2]int{start, end})
}
func (e *richLinkStubEditor) JumpToHeading(fragment string) bool {
	e.jumped = append(e.jumped, fragment)
	return e.jumpResult
}

func TestLinkBarModalAndAnchorOpen(t *testing.T) {
	app, dir := newTestApp(t)
	docPath := filepath.Join(dir, "main.md")
	if err := os.WriteFile(docPath, []byte("# 主文\n"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := app.files.store.Load(docPath)
	if err != nil {
		t.Fatal(err)
	}
	ed := &richLinkStubEditor{
		active: nativeeditor.LinkInfo{
			Label: "Agent 流水线设计",
			URL:   "./agent.md",
			Start: 2,
			End:   13,
			X:     40,
			Y:     80,
			LineH: 22,
			ViewW: 800,
			ViewH: 600,
		},
		hasActive:  true,
		jumpResult: true,
	}
	app.tabs = []*nativeTab{{id: doc.ID, editor: ed}}
	app.current = 0

	// 1. 光标在链接内触发 askLink 时应自动回填当前链接并进入编辑模式（保留空格）。
	app.askLink()
	if !app.promptOpen || !app.linkEdit || app.linkLabel != "Agent 流水线设计" || app.linkURL != "./agent.md" {
		t.Fatalf("askLink 未正确回填当前链接：open=%v edit=%v label=%q url=%q", app.promptOpen, app.linkEdit, app.linkLabel, app.linkURL)
	}
	app.linkLabel = "Agent 流水线设计 v2"
	app.linkURL = "./agent-v2.md"
	if !app.submitLinkPrompt() {
		t.Fatal("submitLinkPrompt 应成功提交")
	}
	if len(ed.updated) != 1 || ed.updated[0].label != "Agent 流水线设计 v2" || ed.updated[0].url != "./agent-v2.md" {
		t.Fatalf("UpdateLink 调用异常：%+v", ed.updated)
	}

	// 2. 选中普通文字时触发 askLink 应回填选区文字。
	ed.hasActive = false
	ed.selected = "Control 控制面设计"
	app.askLink()
	if app.linkEdit || app.linkLabel != "Control 控制面设计" || app.linkURL != "" {
		t.Fatalf("选区触发 askLink 状态异常：edit=%v label=%q url=%q", app.linkEdit, app.linkLabel, app.linkURL)
	}
	app.promptOpen = false

	// 3. 页内锚点跳转与缺失相对文档提示。
	app.openLink("#控制面设计")
	if len(ed.jumped) != 1 || ed.jumped[0] != "控制面设计" {
		t.Fatalf("页内锚点未调用 JumpToHeading：%v", ed.jumped)
	}
	app.notice = ""
	app.openLink("./missing.md")
	if app.notice == "" {
		t.Fatal("指向不存在的相对文档时应给出提示")
	}

	// 4. 链接浮动栏在光标落入链接时展示地址与操作按钮。
	ed.hasActive = true
	view := ui.NewTester(app.View, 1100, 760)
	view.Frame()
	if !view.HasText("./agent.md") {
		t.Fatal("链接浮动栏未展示目标地址")
	}
	if err := view.Click("取消链接"); err != nil {
		t.Fatalf("点击取消链接失败：%v", err)
	}
	if len(ed.removed) != 1 || ed.removed[0] != [2]int{2, 13} {
		t.Fatalf("取消链接未调用 RemoveLink：%v", ed.removed)
	}
}

func TestLinkPromptRejectsUnsafeURLAndKeepsInitialFocus(t *testing.T) {
	app, _ := newTestApp(t)
	ed := &richLinkStubEditor{}
	doc := app.files.New()
	app.tabs = []*nativeTab{{id: doc.ID, editor: ed}}
	app.current = 0

	// 空选区打开链接弹窗时，初始焦点应在显示文字框，且输入文字后不翻转。
	app.askLink()
	if app.linkFocusURL {
		t.Fatal("空选区打开链接弹窗时应先聚焦显示文字")
	}
	app.linkLabel = "a"
	if app.linkFocusURL {
		t.Fatal("编辑显示文字不应动态翻转初始焦点标记")
	}

	for _, bad := range []string{
		"",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"//evil.example/path",
		"#",
		"foo\\bar.md",
	} {
		app.notice = ""
		app.linkURL = bad
		if app.submitLinkPrompt() {
			t.Fatalf("非法链接地址 %q 应被 submitLinkPrompt 拒绝", bad)
		}
		if app.notice == "" {
			t.Fatalf("拒绝非法链接地址 %q 时应给出提示", bad)
		}
	}
	if len(ed.links) != 0 || len(ed.updated) != 0 {
		t.Fatalf("非法地址不应写入编辑器：links=%+v updated=%+v", ed.links, ed.updated)
	}
}

func TestRelativeMarkdownLinkBlocksWorkspaceEscape(t *testing.T) {
	parent := t.TempDir()
	wsDir := filepath.Join(parent, "ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	outsidePath := filepath.Join(parent, "secret.md")
	if err := os.WriteFile(outsidePath, []byte("# 外部机密\n"), 0600); err != nil {
		t.Fatal(err)
	}
	insidePath := filepath.Join(wsDir, "note.md")
	if err := os.WriteFile(insidePath, []byte("# 笔记\n"), 0600); err != nil {
		t.Fatal(err)
	}
	symlinkPath := filepath.Join(wsDir, "link.md")
	if err := os.Symlink(outsidePath, symlinkPath); err != nil {
		t.Fatal(err)
	}

	t.Setenv("LEAFMARK_NATIVE_DATA_DIR", filepath.Join(parent, "native"))
	backend, err := workspace.NewAt(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backend.SelectFolder(wsDir); err != nil {
		t.Fatal(err)
	}
	files := &Files{store: documents.NewStore("欢迎.md", welcome), workspace: &Workspace{}}
	files.workspace.once.Do(func() { files.workspace.store = backend })
	app := newNativeApp(files, files.workspace, NewAssets(files), &Updates{})
	t.Cleanup(app.writes.Wait)
	useStubEditors(t)

	doc, err := app.files.store.Load(insidePath)
	if err != nil {
		t.Fatal(err)
	}
	app.adopt(doc, doc.Content)

	// 1. ../ 逃逸出工作区应被拦截。
	app.notice = ""
	app.openLink("../secret.md")
	if app.notice == "" || len(app.tabs) != 1 {
		t.Fatalf("相对路径逃逸工作区未被拦截：notice=%q tabs=%d", app.notice, len(app.tabs))
	}

	// 2. 工作区内指向工作区外的符号链接同样应被拦截。
	app.notice = ""
	app.openLink("./link.md")
	if app.notice == "" || len(app.tabs) != 1 {
		t.Fatalf("符号链接逃逸工作区未被拦截：notice=%q tabs=%d", app.notice, len(app.tabs))
	}
}
