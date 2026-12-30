package main

import (
	_ "embed"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/html/markup"
	"github.com/onix-engine/onix/scene/node"
	"github.com/pencode-labs/pencode/peb"
)

//go:embed resources/docker.css
var themeCSS string

var actionLabels = map[string]string{"start": "启动", "stop": "停止", "restart": "重启"}

func iconButton(b *markup.Builder, ref, icon, label string, disabled bool) *node.Node {
	button := b.Open("button", "class", "docker-icon-button", "data-ref", ref, "type", "button", "title", label, "aria-label", label)
	if disabled {
		button.SetAttr("disabled", "")
	}
	b.Element("img", "data-ref", ref+"-icon", "data-pencode-icon", icon, "alt", "")
	b.End()
	return button
}

func errorView(message string) *peb.EditorView {
	b := markup.Acquire()
	defer b.Release()
	b.TextElement("p", message, "class", "docker-error", "role", "alert")
	return &peb.EditorView{HTML: b.String(), CSS: themeCSS}
}

func (m *manager) showList() error {
	m.listLoadingShown = m.listLoading
	b := markup.Acquire()
	defer b.Release()
	b.Open("section", "class", "docker-manager")
	starting := m.busyAction == startDocker
	height := 142 // Host title, padding, column headings and footer.
	b.Open("div", "class", "docker-notice", "data-ref", "notice", "data-pencode-region", "")
	for _, message := range []string{m.operationError, m.listError} {
		if message != "" {
			b.TextElement("p", message, "class", "docker-error", "role", "alert")
			height += 68
		}
	}
	if m.busyAction != "" && !starting {
		height += 34
		b.TextElement("p", "正在"+actionLabels[m.busyAction]+"容器…", "class", "docker-muted", "role", "status")
	}
	b.End()
	b.Open("div", "class", "docker-table", "role", "table", "aria-label", "Docker 容器")
	b.Open("div", "class", "docker-row docker-table-head", "role", "row")
	b.TextElement("span", "容器名称", "role", "columnheader")
	b.TextElement("span", "端口映射", "role", "columnheader")
	b.TextElement("span", "状态 / 时长", "role", "columnheader")
	b.TextElement("span", "操作", "role", "columnheader")
	b.End()
	b.Open("div", "class", "docker-containers", "role", "rowgroup", "data-ref", "container-list", "data-pencode-scroll", "preserve", "data-pencode-region", "")
	events := make([]peb.EditorBinding, 1, 6+len(m.containers)*6)
	events[0] = peb.EditorBinding{Ref: "refresh", Kind: "click"}
	if len(m.containers) == 0 {
		height += 168
	}
	if m.stopped != noService && !m.listLoading {
		b.Open("div", "class", "docker-empty")
		if starting {
			b.TextElement("p", "正在启动 Docker…", "role", "status")
		} else {
			label := "Docker Engine 未启动。"
			if m.stopped == desktop {
				label = "Docker Desktop 未启动。"
			}
			b.TextElement("p", label)
			button := b.TextElement("button", "启动 Docker", "class", "docker-start", "data-ref", startDocker, "type", "button")
			if m.busyAction != "" {
				button.SetAttr("disabled", "")
			}
			events = append(events, peb.EditorBinding{Ref: startDocker, Kind: "click"})
		}
		b.End()
	} else if len(m.containers) == 0 {
		message := "当前没有容器。"
		if m.listLoading {
			message = "正在读取容器列表…"
		} else if m.listError != "" {
			message = "无法连接 Docker。请检查 Docker 服务、当前 context 和访问权限，然后重试。"
		}
		b.TextElement("p", message, "class", "docker-empty")
	}
	var running, stopped, rowHeight int
	for prefix, g := range containerGroups(m.containers) {
		running += g.running
		stopped += g.stopped
		if prefix != "" {
			events, rowHeight = m.writeGroup(b, events, prefix, g)
			height += rowHeight
			if !m.expanded[prefix] {
				continue
			}
		}
		for i := range g.members {
			events, rowHeight = m.writeContainer(b, events, prefix, &g.members[i])
			height += rowHeight
		}
	}
	b.End()
	b.End()
	b.Open("footer", "class", "docker-muted", "data-ref", "summary", "data-pencode-region", "")
	b.Open("span", "class", "docker-state-running")
	stateDot(b)
	b.Text(strconv.Itoa(running) + " 运行中")
	b.End()
	b.Open("span")
	stateDot(b)
	b.Text(strconv.Itoa(stopped) + " 已停止")
	b.End()
	if other := len(m.containers) - running - stopped; other > 0 {
		b.TextElement("span", strconv.Itoa(other)+" 其他", "class", "docker-state-warn")
	}
	b.TextElement("span", "每 3 秒刷新", "class", "docker-poll")
	iconButton(b, "refresh", "refresh-cw", "刷新容器列表", m.listLoading || starting)
	b.End()
	b.End()
	title := "Docker 容器"
	if m.contextName != "" {
		title += " · " + m.contextName
	}
	return m.publisher.Show(peb.UI{ID: "containers", Title: title, Kind: peb.Popup, Anchor: "containers", Context: m.listContext,
		CloseOnOutsideClick: true, Placement: peb.UIPlacement{Mode: peb.PositionAnchor, X: -760, Y: 8, Width: 800, Height: float32(min(540, height))},
		View: &peb.EditorView{HTML: b.String(), CSS: themeCSS, Events: events}})
}

// Log snapshots reuse the same options until the container list or selection changes.
func (m *manager) updateLogOptions() bool {
	b := markup.Acquire()
	defer b.Release()
	found := false
	for _, c := range m.containers {
		option := b.TextElement("option", c.Names, "value", c.ID)
		if c.ID == m.selected.ID {
			option.SetAttr("selected", "")
			m.selected = c
			found = true
		}
	}
	if !found {
		b.TextElement("option", m.selected.Names+"（已移除）", "selected", "", "disabled", "")
	}
	options := b.String()
	if options == m.logOptions {
		return false
	}
	m.logOptions = options
	return true
}

func (m *manager) showLogs() error {
	v := &m.logs
	m.logLoadingShown = m.logLoading && v.text == ""
	b := markup.Acquire()
	defer b.Release()
	b.Open("section", "class", "docker-logs", "data-pencode-layout", "fill")
	b.Open("header", "class", "docker-log-header", "data-structured", strconv.FormatBool(!v.raw))
	b.Element("img", "class", "docker-log-logo", "src", "resources/container.svg", "alt", "")
	b.TextElement("strong", "Docker 日志", "class", "docker-log-title")
	b.Open("select", "class", "docker-log-container", "data-ref", "log-container", "aria-label", "选择日志容器")
	b.Embed(m.logOptions)
	b.End()
	events := make([]peb.EditorBinding, 0, 11+len(v.rows))
	events = append(events, peb.EditorBinding{Ref: "log-container", Kind: "change"})
	click := func(ref string) {
		events = append(events, peb.EditorBinding{Ref: ref, Kind: "click"})
	}
	b.Open("div", "class", "docker-actions", "data-ref", "log-actions", "data-pencode-region", "", "role", "group", "aria-label", "日志操作")
	toggle := func(ref, icon, label string, active bool) {
		iconButton(b, ref, icon, label, false).SetAttr("aria-pressed", strconv.FormatBool(active))
		click(ref)
	}
	if !v.raw {
		toggle("log-search", "search", "搜索原文和摘要", v.search)
		toggle("log-wrap", "word-wrap", "自动换行", v.wrap)
	}
	toggle("log-raw", "file-text", "终端原文", v.raw)
	iconButton(b, "refresh-logs", "refresh-cw", "刷新日志", false)
	iconButton(b, "clear-logs", "clear-all", "清屏", v.text == "" && m.logError == "")
	click("refresh-logs")
	click("clear-logs")
	label, icon, status := "暂停自动刷新", "debug-pause", "跟随中"
	if m.paused {
		label, icon, status = "恢复自动刷新", "debug-start", "已暂停"
	}
	b.Open("button", "class", "docker-log-live", "type", "button", "data-ref", "pause", "title", label, "aria-label", label, "aria-pressed", strconv.FormatBool(m.paused))
	b.Element("span", "class", "docker-state-dot")
	b.TextElement("span", status, "class", "docker-log-status")
	b.Element("img", "data-ref", "pause-icon", "data-pencode-icon", icon, "alt", "")
	b.End()
	click("pause")
	b.End()
	b.End()
	if !v.raw && v.search {
		b.Open("div", "class", "docker-log-search")
		b.Element("input", "type", "text", "data-ref", "log-query", "id", "pencode-extension-docker-query", "data-pencode-caret", "0:search", "aria-label", "搜索日志", "placeholder", "搜索原文和摘要", "maxlength", "1024", "value", v.query)
		events = append(events, peb.EditorBinding{Ref: "log-query", Kind: "input"})
		iconButton(b, "log-search-close", "close", "关闭搜索", false)
		click("log-search-close")
		b.End()
	}
	b.Open("div", "data-ref", "log-notice", "data-pencode-region", "")
	if m.logError != "" {
		b.TextElement("p", m.logError, "class", "docker-error", "role", "alert")
	}
	if v.text == "" {
		message := "暂无日志。"
		if m.logLoadingShown {
			message = "正在读取日志…"
		}
		b.TextElement("p", message, "class", "docker-muted docker-log-empty", "role", "status")
	}
	b.End()
	if v.raw {
		b.Open("div", "class", "docker-log-body", "data-ref", "log-output", "data-pencode-region", "")
		b.TextElement("textarea", v.text, "class", "docker-log-terminal", "readonly", "", "wrap", "off", "data-ref", "terminal", "aria-label", "容器日志", "data-pencode-terminal-output", m.selected.ID)
		b.End()
	} else {
		b.Open("div", "class", "docker-log-list", "data-ref", "log-output", "data-pencode-scroll", "end", "data-pencode-scroll-key", m.selected.ID, "data-pencode-region", "", "data-wrap", strconv.FormatBool(v.wrap))
		events = v.writeRows(b, events)
		b.End()
		b.Open("footer", "class", "docker-log-footer")
		b.Open("span", "data-ref", "log-total", "data-pencode-region", "", "role", "status")
		if v.filter != nil {
			b.Text("匹配 " + strconv.Itoa(v.count) + " 条")
		} else {
			b.Text(strconv.Itoa(v.count) + " 条日志")
		}
		b.End()
		b.TextElement("span", "·  最近 "+logTail+" 行", "class", "docker-log-hint")
		b.Open("label", "class", "docker-log-fold")
		box := b.Element("input", "type", "checkbox", "data-ref", "log-fold", "aria-label", "合并重复")
		if !v.unfold {
			box.SetAttr("checked", "")
		}
		b.Text("合并重复")
		b.End()
		b.Open("select", "class", "docker-log-zone", "data-ref", "log-zone", "aria-label", "显示时区")
		for _, zone := range [...]string{"UTC", "UTC+8"} {
			opt := b.TextElement("option", zone, "value", zone)
			if (zone == "UTC+8") == v.utc8 {
				opt.SetAttr("selected", "")
			}
		}
		b.End()
		b.End()
		events = append(events, peb.EditorBinding{Ref: "log-fold", Kind: "change"}, peb.EditorBinding{Ref: "log-zone", Kind: "change"})
	}
	b.End()
	return m.publisher.Show(peb.UI{ID: "logs", Title: "Docker 日志 · " + m.selected.Names, Kind: peb.Panel, Context: m.logContext,
		View: &peb.EditorView{HTML: b.String(), CSS: themeCSS, Events: events}})
}

func (v *logView) click(ref string) bool {
	switch ref {
	case "log-raw":
		v.raw = !v.raw
	case "log-wrap":
		v.wrap = !v.wrap
	case "log-search", "log-search-close":
		v.search = ref == "log-search" && !v.search
		if !v.search {
			v.searchFor("")
		}
	default:
		index, ok := strings.CutPrefix(ref, "log-row:")
		if !ok || v.raw {
			return false
		}
		n, err := strconv.Atoi(index)
		if err != nil || n <= 0 || n > len(v.rows) {
			return false
		}
		if v.expanded == n {
			n = 0
		}
		v.expanded = n
	}
	return true
}

// Reuse the same refs and bindings as the tail slides past a full window.
var logRefs = func() (refs [logLimit + 1]string) {
	for i := range refs {
		refs[i] = "log-row:" + strconv.Itoa(i+1) + "-icon"
	}
	return
}()

func (v *logView) writeRows(b *markup.Builder, events []peb.EditorBinding) []peb.EditorBinding {
	if len(v.rows) == 0 && v.text != "" {
		b.TextElement("p", "没有匹配的日志", "class", "docker-muted docker-log-empty", "role", "status")
	}
	day := ""
	for i, r := range v.rows {
		if r.day != "" && day != r.day {
			day = r.day
			b.Open("div", "class", "docker-log-date")
			b.TextElement("span", day)
			b.Element("span", "class", "docker-log-rule")
			b.End()
		}
		ref := strings.TrimSuffix(logRefs[i], "-icon")
		open := v.expanded == i+1
		arrow := "chevron-right"
		if open {
			arrow = "chevron-down"
		}
		b.Open("button", "class", "docker-log-row", "type", "button", "data-ref", ref, "aria-expanded", strconv.FormatBool(open), "data-tone", r.tone)
		b.Element("img", "data-ref", logRefs[i], "data-pencode-icon", arrow, "alt", "")
		b.TextElement("span", r.clock, "class", "docker-log-time")
		b.TextElement("span", r.level, "class", "docker-log-level")
		if r.code != "" {
			b.TextElement("span", r.code, "class", "docker-log-code")
		}
		r.preview()
		b.Open("span", "class", "docker-log-message")
		if r.matchEnd != 0 {
			b.Text(r.message[:r.matchStart])
			b.TextElement("mark", r.message[r.matchStart:r.matchEnd], "class", "docker-log-match")
		}
		b.Text(r.message[r.matchEnd:])
		b.End()
		if r.size != "" {
			b.Open("span", "class", "docker-log-size")
			for len(r.size) > 3 {
				n := (len(r.size)-1)%3 + 1
				b.Text(r.size[:n])
				b.Text(",")
				r.size = r.size[n:]
			}
			b.Text(r.size)
			b.Text(" B")
			b.End()
		}
		if r.count > 1 {
			b.TextElement("span", "×"+strconv.Itoa(r.count), "class", "docker-log-repeat")
		}
		b.End()
		events = append(events, peb.EditorBinding{Ref: ref, Kind: "click"})
		if open {
			b.TextElement("textarea", r.raw, "class", "docker-log-detail", "readonly", "", "data-ref", "log-detail", "aria-label", "原始日志")
		}
	}
	return events
}
