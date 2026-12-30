package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestPortSummary(t *testing.T) {
	for _, tc := range []struct {
		ports, host, target string
		extra               int
	}{
		{"3306/tcp, 6379/tcp", "", "", 0},
		{"8080->80/tcp", "8080", "80", 0},
		{"0.0.0.0:8800->80/tcp, [::]:8800->80/tcp", "8800", "80", 0},
		{"[::]:53->53/udp, 0.0.0.0:53->53/tcp, 0.0.0.0:53->53/udp", "53", "53/udp", 1},
		{"443/tcp, 127.0.0.1:8080->80/tcp, [::1]:8080->80/tcp", "8080", "80", 1},
		{"[::1]:8000-8002->80-82/tcp", "8000-8002", "80-82", 0},
	} {
		if host, target, extra := portSummary(tc.ports); host != tc.host || target != tc.target || extra != tc.extra {
			t.Errorf("%q: %q → %q +%d", tc.ports, host, target, extra)
		}
	}
}

func TestGroupedListDetails(t *testing.T) {
	p := &recordingPublisher{}
	app := manager{publisher: p, listOpen: true, containers: []container{
		{ID: testID, Names: "dev-php-1", State: "running", Status: "Up 40 hours", Ports: "0.0.0.0:8800->80/tcp, [::]:8800->80/tcp, 9000/tcp"},
		{ID: "111111111111", Names: "dev-redis-1", State: "running", Status: "Up 8 days (healthy)"},
		{ID: "222222222222", Names: "dev-web-1", State: "running", Status: "Up 2 minutes (unhealthy)"},
		{ID: "333333333333", Names: "worker", State: "exited", Status: "Exited (1) 1 hour ago"},
	}}
	press := func(ref string) string {
		t.Helper()
		if err := app.event(click("containers", ref)); err != nil {
			t.Fatal(err)
		}
		return p.latest("containers").View.HTML
	}
	html := press("toggle:group:dev-")
	height := p.latest("containers").Placement.Height
	for _, text := range []string{"3 / 3 运行中", "1 需关注", "3 运行中", "1 已停止", ">php-1</button>", "查看日志 · dev-php-1", "8800 → 80", ">健康<", ">不健康<", ">异常退出<", "40 小时", "8 天", `data-ref="log-icon:` + testID + `"`} {
		if !strings.Contains(html, text) {
			t.Errorf("missing %q", text)
		}
	}
	if strings.Contains(html, "docker-bindings") || height >= 540 {
		t.Fatalf("unexpected initial height or expanded ports: %v", height)
	}
	html = press("ports:" + testID)
	if !strings.Contains(html, ">0.0.0.0:8800-&gt;80/tcp</div>") || !strings.Contains(html, ">[::]:8800-&gt;80/tcp</div>") || strings.Contains(html, ">9000/tcp</div>") || p.latest("containers").Placement.Height <= height {
		t.Fatal("expected both complete published bindings in a taller popup")
	}
	if strings.Contains(press("ports:"+testID), "docker-bindings") || p.latest("containers").Placement.Height != height {
		t.Fatal("port details did not collapse")
	}
	if h := press("toggle:group:dev-"); !strings.Contains(h, "3 / 3 运行中") || p.latest("containers").Placement.Height >= height {
		t.Fatal("collapsing should shrink the popup and retain counts")
	}
	for i := range 20 {
		app.containers = append(app.containers, container{ID: strconv.FormatInt(4000000000000 + int64(i), 10), Names: "worker" + strconv.Itoa(i), State: "running"})
	}
	if err := app.showList(); err != nil {
		t.Fatal(err)
	}
	if p.latest("containers").Placement.Height != 540 {
		t.Fatal("the container list must scroll at the popup height limit")
	}
}

func TestGroupConfirmationRejectsReplacedContainer(t *testing.T) {
	p := &recordingPublisher{}
	app := manager{publisher: p, listOpen: true, containers: []container{
		{ID: testID, Names: "dev-api", State: "running"},
		{ID: "111111111111", Names: "dev-worker", State: "running"},
	}}
	for _, ref := range []string{"menu:group:dev-", "stop:group:dev-", "confirm:group:dev-"} {
		if ref == "confirm:group:dev-" {
			app.containers[0].ID = "222222222222"
		}
		if err := app.event(click("containers", ref)); err != nil {
			t.Fatal(err)
		}
	}
	if app.busyAction != "" || !strings.Contains(p.latest("containers").View.HTML, "分组状态已变化") {
		t.Fatal("stale group confirmation was accepted")
	}
}
