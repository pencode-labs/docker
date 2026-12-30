package main

import (
	"strconv"
	"strings"

	"github.com/onix-engine/onix/html/markup"
	"github.com/pencode-labs/pencode/peb"
)

// Keep distinct protocols and host bindings. Docker prints a wildcard mapping
// twice when it listens on both IPv4 and IPv6.
func portSummary(ports string) (host, target string, extra int) {
	if ports == "" {
		return "", "", 0
	}
	seen := make(map[string]struct{})
	for entry := range strings.SplitSeq(ports, ",") {
		entry = strings.TrimSpace(entry)
		entry = strings.TrimPrefix(strings.TrimPrefix(entry, "0.0.0.0:"), "[::]:")
		left, right, ok := strings.Cut(entry, "->")
		if !ok || left == "" || right == "" {
			continue
		}
		seen[entry] = struct{}{}
		if host == "" {
			host = left[strings.LastIndexByte(left, ':')+1:]
			target = strings.TrimSuffix(right, "/tcp")
		}
	}
	return host, target, max(0, len(seen)-1)
}

func uptime(status string) (string, string) {
	up, ok := strings.CutPrefix(status, "Up ")
	if !ok {
		return "", ""
	}
	up, _, _ = strings.Cut(up, " (")
	switch up {
	case "Less than a second":
		return "", "刚刚启动"
	case "About a minute":
		return "", "约 1 分钟"
	case "About an hour":
		return "", "约 1 小时"
	}
	value, unit, _ := strings.Cut(up, " ")
	switch strings.TrimSuffix(unit, "s") {
	case "second":
		return value, "秒"
	case "minute":
		return value, "分钟"
	case "hour":
		return value, "小时"
	case "day":
		return value, "天"
	case "week":
		return value, "周"
	case "month":
		return value, "个月"
	case "year":
		return value, "年"
	}
	return "", up
}

func (c *container) statusLabel() (label, tone string) {
	switch c.State {
	case "running":
		switch {
		case strings.Contains(c.Status, "(unhealthy)"):
			return "不健康", "error"
		case strings.Contains(c.Status, "(health: starting)"):
			return "检查中", "warn"
		case strings.Contains(c.Status, "(healthy)"):
			return "健康", "running"
		}
		return "运行中", "running"
	case "paused":
		return "已暂停", "warn"
	case "restarting":
		return "重启中", "warn"
	case "created":
		return "已创建", "idle"
	case "exited":
		if strings.HasPrefix(c.Status, "Exited (") && !strings.HasPrefix(c.Status, "Exited (0)") {
			return "异常退出", "error"
		}
		return "已停止", "idle"
	case "removing":
		return "移除中", "warn"
	case "dead":
		return "已失效", "error"
	}
	return "未知", "warn"
}

func stateDot(b *markup.Builder) {
	b.Element("span", "class", "docker-state-dot", "aria-hidden", "true")
}

func (m *manager) writeGroup(b *markup.Builder, events []peb.EditorBinding, prefix string, g containerGroup) ([]peb.EditorBinding, int) {
	target := "group:" + prefix
	label := prefix[:len(prefix)-1]
	expanded, menu := m.expanded[prefix], m.menu == prefix
	toggle, actions := "toggle:"+target, "menu:"+target
	arrow, folder := "chevron-right", "folder"
	if expanded {
		arrow, folder = "chevron-down", "folder-opened"
	}
	b.Open("div", "class", "docker-row docker-group", "role", "row")
	b.Open("div", "role", "cell", "class", "docker-group-cell", "aria-colspan", "2")
	b.Open("button", "class", "docker-group-toggle", "data-ref", toggle, "aria-expanded", strconv.FormatBool(expanded), "type", "button", "title", label)
	b.Element("img", "data-ref", toggle+"-icon", "data-pencode-icon", arrow, "alt", "")
	b.Element("img", "data-ref", toggle+"-folder", "data-pencode-icon", folder, "alt", "")
	b.TextElement("span", label)
	b.End()
	b.End()
	tone := "idle"
	if g.warnings != 0 {
		tone = "warn"
	} else if g.running != 0 {
		tone = "running"
	}
	b.Open("div", "role", "cell", "class", "docker-status docker-state-"+tone)
	stateDot(b)
	b.TextElement("span", strconv.Itoa(g.running)+" / "+strconv.Itoa(len(g.members))+" 运行中")
	if g.warnings != 0 {
		b.TextElement("span", strconv.Itoa(g.warnings)+" 需关注")
	}
	b.End()
	b.Open("div", "role", "cell", "class", "docker-actions")
	button := b.Open("button", "type", "button", "class", "docker-menu", "data-ref", actions, "aria-label", "整组操作 · "+label, "aria-expanded", strconv.FormatBool(menu))
	if m.busyAction != "" {
		button.SetAttr("disabled", "")
	}
	b.Text("整组操作")
	b.Element("img", "data-ref", actions+"-icon", "data-pencode-icon", "chevron-down", "alt", "")
	b.End()
	b.End()
	b.End()
	events = append(events, peb.EditorBinding{Ref: toggle, Kind: "click"}, peb.EditorBinding{Ref: actions, Kind: "click"})
	if !menu {
		return events, 40
	}
	b.Open("div", "class", "docker-group-menu", "role", "group", "aria-label", label+" 整组操作")
	if len(m.confirm) > 0 {
		action := actionLabels[m.confirm[0]]
		b.Text("确认" + action + " " + label + " 中的 " + strconv.Itoa(len(m.confirm)-2) + " 个容器？")
		if m.confirm[0] == "restart" && g.exited > 0 {
			b.Text("其中 " + strconv.Itoa(g.exited) + " 个已停止。")
		}
		ref := "confirm:" + target
		b.TextElement("button", "确认"+action, "type", "button", "class", "docker-confirm", "data-ref", ref)
		events = append(events, peb.EditorBinding{Ref: ref, Kind: "click"})
	} else {
		for i, a := range containerActions {
			if g.eligible[i] == 0 {
				continue
			}
			ref := a.id + ":" + target
			b.TextElement("button", actionLabels[a.id]+" "+strconv.Itoa(g.eligible[i])+" 个", "type", "button", "data-ref", ref)
			events = append(events, peb.EditorBinding{Ref: ref, Kind: "click"})
		}
		if g.eligible == [len(containerActions)]int{} {
			b.Text("暂无可用操作")
		}
	}
	ref := "cancel:" + target
	b.TextElement("button", "取消", "type", "button", "data-ref", ref)
	b.End()
	return append(events, peb.EditorBinding{Ref: ref, Kind: "click"}), 82
}

func (m *manager) writeContainer(b *markup.Builder, events []peb.EditorBinding, prefix string, c *container) ([]peb.EditorBinding, int) {
	name := strings.TrimPrefix(c.Names, prefix)
	if name == "" {
		name = c.Names
	}
	title := "查看日志 · " + c.Names
	logs := "logs:" + c.ID
	b.Open("div", "class", "docker-row docker-container", "role", "row", "data-grouped", strconv.FormatBool(prefix != ""))
	b.Open("div", "role", "cell")
	b.TextElement("button", name, "class", "docker-name", "data-ref", logs, "type", "button", "title", title, "aria-label", title)
	b.End()
	events = append(events, peb.EditorBinding{Ref: logs, Kind: "click"})
	b.Open("div", "class", "docker-ports", "role", "cell")
	host, target, extra := portSummary(c.Ports)
	details := host != "" && m.portsID == c.ID
	if host == "" {
		b.Text("—")
	} else {
		ref := "ports:" + c.ID
		b.Open("button", "class", "docker-mapping", "type", "button", "data-ref", ref, "aria-expanded", strconv.FormatBool(details), "title", c.Ports)
		b.Text(host + " → " + target)
		if extra != 0 {
			b.Text(" +" + strconv.Itoa(extra))
		}
		b.End()
		events = append(events, peb.EditorBinding{Ref: ref, Kind: "click"})
	}
	b.End()
	label, tone := c.statusLabel()
	b.Open("div", "class", "docker-status docker-state-"+tone, "role", "cell", "title", c.Status)
	stateDot(b)
	b.TextElement("span", label)
	if value, unit := uptime(c.Status); unit != "" {
		if value != "" {
			unit = value + " " + unit
		}
		b.TextElement("span", unit, "class", "docker-muted")
	}
	b.End()
	b.Open("div", "class", "docker-actions", "role", "cell")
	logIcon := "log-icon:" + c.ID
	iconButton(b, logIcon, "file-text", title, false)
	events = append(events, peb.EditorBinding{Ref: logIcon, Kind: "click"})
	for _, action := range containerActions {
		if !c.allows(action.id) {
			continue
		}
		ref := action.id + ":" + c.ID
		iconButton(b, ref, action.icon, actionLabels[action.id]+" · "+c.Names, m.busyAction != "")
		events = append(events, peb.EditorBinding{Ref: ref, Kind: "click"})
	}
	b.End()
	b.End()
	if !details {
		return events, 42
	}
	height := 42 + 16
	b.Open("div", "class", "docker-bindings", "data-ref", "bindings:"+c.ID, "data-pencode-selectable", "")
	for entry := range strings.SplitSeq(c.Ports, ",") {
		if strings.Contains(entry, "->") {
			height += 20
			b.TextElement("div", strings.TrimSpace(entry))
		}
	}
	b.End()
	return events, height
}
