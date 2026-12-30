package main

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pencode-labs/pencode/peb"
)

const (
	warning    = "AH00558: apache2: Could not reliably determine the server's fully qualified domain name, using 172.18.0.4. Set the 'ServerName' directive globally to suppress this message"
	first      = "2026-11-23T09:33:30.821388631Z " + warning
	second     = "2026-11-23T09:33:30.829186048Z " + warning
	notice     = "2026-11-23T09:33:30.852810965Z [Mon Nov 23 17:33:30.852696 2026] [mpm_prefork:notice] [pid 1:tid 1] AH00163: Apache/2.4.71 (Debian) PHP/8.3.7 configured -- resuming normal operations"
	request    = "2026-11-24T13:43:43.691370846Z 172.18.0.5 - - [24/Nov/2026:21:43:43 +0800] \"GET /js/messages.php?l=zh_CN&v=5 HTTP/1.0\" 200 6331 \"-\" \"Chrome/155\""
	sampleLogs = first + "\n" + second + "\n" + notice + "\n" + request + "\n"
)

func TestLogOverview(t *testing.T) {
	var v logView
	v.update(sampleLogs)
	if len(v.rows) != 3 || v.count != 4 {
		t.Fatal(v.rows)
	}
	a, n, h := v.rows[0], v.rows[1], v.rows[2]
	if a.raw != first+"\n"+second || a.count != 2 || a.day != "2026-11-23" || a.clock != "09:33:30.821" || a.level != "WARN" || a.code != "AH00558" || a.message != "无法确定服务器域名，使用 172.18.0.4" {
		t.Fatal(a)
	}
	if n.level != "NOTICE" || n.code != "AH00163" || n.message != "Apache/2.4.71 (Debian) PHP/8.3.7 已就绪" || n.raw != notice {
		t.Fatal(n)
	}
	if h.day != "2026-11-24" || h.level != "200" || h.tone != "success" || h.code != "GET" || h.message != "/js/messages.php?l=zh_CN&v=5" || h.size != "6331" || h.raw != request {
		t.Fatal(h)
	}
	v.update("2026-11-23T23:59:59Z same\r\n2026-11-24T00:00:01.001Z same")
	if len(v.rows) != 2 || v.rows[0].clock != "23:59:59.000" {
		t.Fatal(v.rows)
	}
	v.utc8 = true
	v.update(v.text)
	if len(v.rows) != 1 || v.rows[0].day != "2026-11-24" || v.rows[0].clock != "07:59:59.000" || v.rows[0].raw != v.text {
		t.Fatal(v.rows)
	}
}

func TestLogClassificationAndFallback(t *testing.T) {
	for _, tc := range []struct{ line, level, message string }{
		{"[core:notice] [pid 1:tid 1] AH00094: Command line: 'apache2 -D FOREGROUND'", "NOTICE", "apache2 -D FOREGROUND"},
		{"\x1b[31m[error] 连接失败\x1b[0m", "ERROR", "连接失败"},
		{"warn: old", "WARN", "old"},
		{"[debug] detail", "DEBUG", "detail"},
		{"2026-11-24T18:03:00+08:00 [Info] done", "INFO", "done"},
		{"[time] \"GET /fail HTTP/1.1\" 503 -", "503", "/fail"},
		{"[time] \"POST /item HTTP/2.0\" 404 12", "404", "/item"},
		{"[time] \"GET / HTTP/1.1\" xyz 123", "LOG", "[time] \"GET / HTTP/1.1\" xyz 123"},
		{"not a timestamp <img>", "LOG", "not a timestamp <img>"},
		{"  at main.go:42", "LOG", "  at main.go:42"},
		{"[日志过长，仅显示最近 256 KiB]", "LOG", "[日志过长，仅显示最近 256 KiB]"},
	} {
		var v logView
		v.update(tc.line)
		if r := v.rows[0]; r.raw != tc.line || r.level != tc.level || r.message != tc.message {
			t.Errorf("%q: %+v", tc.line, r)
		}
	}
}

func TestLogSelectionAndSearchAcrossRefresh(t *testing.T) {
	var v logView
	v.update(sampleLogs)
	for _, ref := range []string{"log-row:0", "log-row:-1", "log-row:4", "log-row:abc"} {
		if v.click(ref) {
			t.Fatal(ref)
		}
	}
	v.click("log-row:2")
	v.update(notice + "\n" + request)
	if v.expanded != 1 || v.rows[0].raw != notice {
		t.Fatal("selection did not follow the same record")
	}
	v.update(request)
	if v.expanded != 0 {
		t.Fatal("stale detail remained open")
	}
	v.update(first + "\n" + notice + "\n" + second)
	v.searchFor("域名")
	if len(v.rows) != 2 {
		t.Fatal("filter merged non-adjacent lines")
	}
	v.searchFor("CHROME")
	v.update(sampleLogs)
	if v.count != 1 || v.rows[0].raw != request || !strings.Contains(v.rows[0].message, "Chrome") {
		t.Fatal(v.rows)
	}
	v.searchFor(".829186048Z")
	if v.count != 1 || v.rows[0].raw != second {
		t.Fatal(v.rows)
	}
}

func TestLogPanelControls(t *testing.T) {
	p := &recordingPublisher{}
	m := manager{publisher: p, selected: container{ID: testID, Names: "web"}, logsOpen: true, logsVisible: true}
	m.containers = []container{m.selected}
	m.updateLogOptions()
	m.logs.update(sampleLogs)
	if err := m.showLogs(); err != nil {
		t.Fatal(err)
	}
	send := func(e peb.EditorEvent) string {
		t.Helper()
		if !slices.Contains(p.latest("logs").View.Events, peb.EditorBinding{Ref: e.Ref, Kind: e.Kind}) {
			t.Fatalf("missing binding: %v", e)
		}
		if err := m.event(peb.UIEvent{ID: "logs", Event: e}); err != nil {
			t.Fatal(err)
		}
		return p.latest("logs").View.HTML
	}
	press := func(ref string) string { t.Helper(); return send(peb.EditorEvent{Ref: ref, Kind: "click"}) }
	h := p.latest("logs").View.HTML
	for _, part := range []string{"4 条日志", "×2", "09:33:30.821", "6,331 B", "/js/messages.php?l=zh_CN&amp;v=5", `data-pencode-scroll-key="` + testID + `"`} {
		if !strings.Contains(h, part) {
			t.Errorf("missing %q", part)
		}
	}
	if strings.Count(h, "docker-log-date") != 2 || strings.Contains(h, "Chrome/155") || strings.Contains(h, "data-pencode-terminal-output") {
		t.Fatal("unexpected default layout")
	}
	if !strings.Contains(press("log-row:1"), first+"\n"+second) {
		t.Fatal("cannot inspect grouped originals")
	}
	if strings.Contains(press("log-row:1"), "log-detail") {
		t.Fatal("cannot close detail")
	}
	if strings.Contains(send(peb.EditorEvent{Kind: "change", Ref: "log-fold"}), "×2") {
		t.Fatal("could not unfold")
	}
	if !strings.Contains(send(peb.EditorEvent{Kind: "change", Ref: "log-fold", Checked: true}), "×2") {
		t.Fatal("could not fold")
	}
	if !strings.Contains(send(peb.EditorEvent{Kind: "change", Ref: "log-zone", Value: "UTC+8"}), "17:33:30.821") {
		t.Fatal("wrong timezone")
	}
	if !strings.Contains(press("log-wrap"), "data-wrap=\"true\"") {
		t.Fatal("wrap not applied")
	}
	press("log-search")
	if h = send(peb.EditorEvent{Kind: "input", Ref: "log-query", Value: "chrome"}); !strings.Contains(h, "匹配 1 条") || !strings.Contains(h, ">Chrome</mark>") || strings.Contains(h, "AH00558") {
		t.Fatal("filter failed")
	}
	if !strings.Contains(press("log-raw"), first) || !strings.Contains(press("log-raw"), "匹配 1 条") {
		t.Fatal("terminal switch lost original lines or query")
	}
	if h = send(peb.EditorEvent{Kind: "input", Ref: "log-query", Value: "\"><script>"}); !strings.Contains(h, "没有匹配的日志") || strings.Contains(h, "<script>") {
		t.Fatal("unsafe filter input")
	}
	if !strings.Contains(press("log-search-close"), "4 条日志") {
		t.Fatal("search reset failed")
	}
}

func TestLogPanelSize(t *testing.T) {
	var b strings.Builder
	for i := range logLimit - 1 {
		b.WriteString("2026-11-23T09:33:30.821388631Z line " + strconv.Itoa(i) + "\n")
	}
	b.WriteString(strings.Repeat("&", maxOutput-b.Len()))
	p := &recordingPublisher{}
	m := manager{publisher: p, selected: container{ID: testID}}
	m.logs.update(b.String())
	m.logs.click("log-row:300")
	if err := m.showLogs(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.latest("logs").View.HTML, "log-detail") {
		t.Fatal("no detail")
	}
}

func TestLogMultilineTail(t *testing.T) {
	v := logView{unfold: true}
	lines := strings.Repeat("line\n", logLimit-1) + "end\n"
	for _, prefix := range []string{"old\n", "old\nolder\n", logTruncated} {
		v.update(prefix + lines)
		if v.text != prefix+lines || v.rows[len(v.rows)-1].raw != "end" {
			t.Fatal("lost output")
		}
		if prefix == logTruncated {
			if v.count != logLimit+1 || v.rows[0].raw+"\n" != logTruncated {
				t.Fatal("missing truncation notice")
			}
		} else if v.count != logLimit || v.rows[0].raw != "line" {
			t.Fatal("incorrect tail")
		}
	}
	v.update("a\n\nb\n")
	if v.count != 3 || v.rows[1].raw != "" {
		t.Fatal("lost a blank line")
	}
}

func BenchmarkLogSnapshot(b *testing.B) {
	text := strings.Repeat(request+"\n", logLimit)
	v := logView{unfold: true}
	v.update(text)
	b.ReportAllocs()
	for b.Loop() {
		v.update(text)
	}
}
