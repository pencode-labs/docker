package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pencode-labs/pencode/peb"
)

func TestStoppedService(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	const pipe = "npipe:////./pipe/dockerDesktopLinuxEngine"
	const socket = "unix:///var/run/docker.sock"
	const stopped = `{"Status":"stopped"}`
	const inactive = "ActiveState=inactive\nLoadState=loaded\n"
	for _, tc := range []struct {
		host, unit, status string
		want               dockerService
	}{
		{"ssh://example.com", inactive, stopped, noService},
		{"tcp://example.com:2375", inactive, stopped, noService},
		{"unix:///tmp/other.sock", inactive, stopped, noService},
		{"unix://" + home + "/.docker/run/docker.sock", "", stopped, desktop},
		{"unix://" + home + "/.docker/desktop/docker.sock", "", stopped, desktop},
		{pipe, "", stopped, desktop},
		{pipe, "", `{"Status":"running"}`, noService},
		{pipe, "", `{"Status":"starting"}`, noService},
		{pipe, "", "", noService},
		{socket, "LoadState=not-found\nActiveState=inactive", "", noService},
		{socket, "", stopped, desktop},
	} {
		app := manager{run: func(_ context.Context, name string, args ...string) (string, error) {
			switch name + " " + args[0] {
			case "docker context":
				return tc.host + "\n", nil
			case "systemctl show":
				return tc.unit, nil
			case "docker desktop":
				if tc.status == "" {
					return "", errors.New("desktop plugin unavailable")
				}
				return tc.status, nil
			}
			t.Fatalf("unexpected probe %s %q", name, args)
			return "", nil
		}}
		if got := app.stoppedService(t.Context()); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}

func TestStartDocker(t *testing.T) {
	for _, tc := range []struct{ host, start string }{
		{"npipe:////./pipe/docker_engine", "docker desktop start"},
		{"unix:///var/run/docker.sock", "systemctl start docker.service"},
		{"unix:///run/user/" + strconv.Itoa(os.Getuid()) + "/docker.sock", "systemctl --user start docker.service"},
	} {
		t.Run(tc.start, func(t *testing.T) {
			if runtime.GOOS != "linux" && strings.HasPrefix(tc.start, "systemctl") {
				t.Skip("systemd is Linux-only")
			}
			publisher := &recordingPublisher{}
			release := make(chan struct{})
			attempts := 0
			app := manager{ctx: t.Context(), publisher: publisher, containers: []container{{ID: testID}}, run: func(ctx context.Context, name string, args ...string) (string, error) {
				command := name + " " + strings.Join(args, " ")
				switch command {
				case "docker ps --all --no-trunc --format {{json .}}":
					if attempts == 2 {
						return testList, nil
					}
					return "", &exec.ExitError{}
				case "docker context show":
					return "default", nil
				case "docker context inspect --format {{.Endpoints.docker.Host}}":
					return tc.host, nil
				case "docker desktop status --format json":
					return `{"Status":"stopped"}`, nil
				case "systemctl show docker.service --property=LoadState,ActiveState", "systemctl --user show docker.service --property=LoadState,ActiveState":
					return "LoadState=loaded\nActiveState=inactive\n", nil
				case tc.start:
					attempts++
					if attempts == 1 {
						select {
						case <-release:
							return "", errors.New("permission denied <start>")
						case <-ctx.Done():
							return "", ctx.Err()
						}
					}
					return "", nil
				}
				t.Errorf("unexpected command %q", command)
				return "", errors.New("unexpected command")
			}}
			press := func() {
				t.Helper()
				if err := app.event(click("containers", startDocker)); err != nil {
					t.Fatal(err)
				}
			}
			view := func() *peb.EditorView { return publisher.latest("containers").View }
			hasButton := func() bool {
				v := view()
				return strings.Contains(v.HTML, ">启动 Docker</button>") && slices.Contains(v.Events, peb.EditorBinding{Ref: startDocker, Kind: "click"})
			}
			if err := app.open(peb.ActionContext{ID: "containers"}); err != nil {
				t.Fatal(err)
			}
			waitFor(t, hasButton)
			if strings.Contains(view().HTML, "logs:"+testID) {
				t.Fatal("stale container remained actionable")
			}
			press()
			press()
			if hasButton() || !strings.Contains(view().HTML, "正在启动 Docker") {
				t.Fatal("missing busy state")
			}
			close(release)
			waitFor(t, func() bool { return hasButton() && strings.Contains(view().HTML, "permission denied &lt;start&gt;") })
			press()
			waitFor(t, func() bool { return strings.Contains(view().HTML, "logs:"+testID) })
			press()
			app.mu.Lock()
			defer app.mu.Unlock()
			if hasButton() || app.busyAction != "" || attempts != 2 || strings.Contains(view().HTML, "permission denied") {
				t.Fatal("start action or error persisted after Docker recovered")
			}
		})
	}
}

func TestDockerUnavailable(t *testing.T) {
	for _, tc := range []struct{ name, message string }{
		{"missing", "未找到 docker"},
		{"denied", "permission denied"},
		{"empty", "当前没有容器"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			publisher := &recordingPublisher{}
			app := manager{ctx: t.Context(), publisher: publisher, run: func(ctx context.Context, name string, args ...string) (string, error) {
				switch name + " " + args[0] {
				case "docker ps":
					switch tc.name {
					case "missing":
						return runCommand(ctx, name, args...)
					case "empty":
						return "", nil
					default:
						return "", fmt.Errorf("permission denied: %w", &exec.ExitError{})
					}
				case "docker context":
					return "unix:///var/run/docker.sock", nil
				case "systemctl show":
					return "LoadState=loaded\nActiveState=active\n", nil
				case "docker desktop":
					if runtime.GOOS != "linux" {
						return `{"Status":"running"}`, nil
					}
				}
				t.Errorf("unexpected command %s %q", name, args)
				return "", errors.New("unexpected command")
			}}
			if err := app.open(peb.ActionContext{ID: "containers"}); err != nil {
				t.Fatal(err)
			}
			waitFor(t, func() bool { return strings.Contains(publisher.latest("containers").View.HTML, tc.message) })
			if err := app.event(click("containers", startDocker)); err != nil {
				t.Fatal(err)
			}
			app.mu.Lock()
			defer app.mu.Unlock()
			v := publisher.latest("containers").View
			if strings.Contains(v.HTML, startDocker) || slices.Contains(v.Events, peb.EditorBinding{Ref: startDocker, Kind: "click"}) || app.busyAction != "" {
				t.Fatal("unexpected Docker start action")
			}
		})
	}
}
