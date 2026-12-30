package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pencode-labs/pencode/peb"
)

type uiPublisher interface {
	Show(peb.UI) error
	CloseUI(string) error
}

type manager struct {
	publisher        uiPublisher
	ctx              context.Context
	run              func(context.Context, string, ...string) (string, error)
	listCancel       context.CancelFunc
	logCancel        context.CancelFunc
	selected         container
	logOptions       string
	listError        string
	logError         string
	operationError   string
	expanded         map[string]bool
	contextName      string
	portsID          string
	menu             string
	confirm          []string
	busyAction       string
	containers       []container
	listContext      peb.ActionContext
	logContext       peb.ActionContext
	logs             logView
	listGeneration   uint64
	logGeneration    uint64
	mu               sync.Mutex
	stopped          dockerService
	listOpen         bool
	listLoading      bool
	listLoadingShown bool
	logsOpen         bool
	logsVisible      bool
	logLoading       bool
	logLoadingShown  bool
	paused           bool
}

func main() {
	app := manager{run: runCommand}
	err := peb.ServeExtension(os.Stdin, os.Stdout, peb.Contributions{
		Actions: []peb.Action{{ID: "containers", Tooltip: "Docker 容器", Icon: "resources/container.svg", Location: peb.TitleBarRight}},
	}, peb.Handlers{
		ActivateActions: func(ctx context.Context, p *peb.ActionPublisher) {
			app.ctx, app.publisher = ctx, p
			go app.poll()
		},
		Action:  app.open,
		UIEvent: app.event,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "[ERROR]", err)
		os.Exit(1)
	}
}

func (m *manager) poll() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			m.mu.Lock()
			m.loadList(false)
			m.loadLogs(false)
			m.mu.Unlock()
		}
	}
}

func (m *manager) open(c peb.ActionContext) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listOpen, m.listContext = true, c
	m.menu, m.portsID, m.confirm = "", "", nil
	m.loadList(true)
	return m.showList()
}

// All state and publication below is protected by mu. Docker I/O always runs
// outside the lock, so handlers acknowledge within the host's five-second limit.
func (m *manager) loadList(manual bool) {
	if (!m.listOpen && !m.logsVisible) || m.busyAction == startDocker || m.listLoading && !manual {
		return
	}
	if m.listLoading {
		m.stopList()
	}
	m.listLoading = true
	ctx, cancel := context.WithCancel(m.ctx)
	m.listCancel = cancel
	generation := m.listGeneration
	checkService := m.listOpen
	go func() {
		defer cancel()
		output, err := m.run(ctx, "docker", "ps", "--all", "--no-trunc", "--format", "{{json .}}")
		var containers []container
		var stopped dockerService
		var contextName string
		// Resolve the CLI context on open and manual refresh, off the polling path.
		if manual && err == nil && ctx.Err() == nil {
			if name, e := m.run(ctx, "docker", "context", "show"); e == nil {
				contextName = strings.TrimSpace(name)
			}
		}
		if err == nil {
			containers, err = decodeContainers(output)
		} else if _, exited := errors.AsType[*exec.ExitError](err); exited && checkService {
			stopped = m.stoppedService(ctx)
			if stopped != noService {
				err = nil
			}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if generation != m.listGeneration {
			return
		}
		m.listLoading = false
		if manual {
			m.contextName = contextName
		}
		message := errorText(err)
		changed := err == nil && !slices.Equal(containers, m.containers)
		refreshList := m.listOpen && (m.listLoadingShown || message != m.listError || stopped != m.stopped || changed)
		if m.stopped != noService && stopped == noService && err == nil {
			m.operationError = ""
		}
		m.listError, m.stopped = message, stopped
		if changed {
			m.containers = containers
			if m.logsOpen && m.updateLogOptions() && m.logsVisible {
				m.publish(m.showLogs())
			}
		}
		if refreshList {
			m.publish(m.showList())
		}
	}()
}

func (m *manager) loadLogs(manual bool) {
	if !m.logsOpen || !m.logsVisible || m.logLoading || !manual && m.paused {
		return
	}
	m.logLoading = true
	ctx, cancel := context.WithCancel(m.ctx)
	m.logCancel = cancel
	generation, id := m.logGeneration, m.selected.ID
	go func() {
		defer cancel()
		output, err := m.run(ctx, "docker", "logs", "--tail", logTail, "--timestamps", "--", id)
		m.mu.Lock()
		defer m.mu.Unlock()
		if generation != m.logGeneration || !m.logsOpen || !m.logsVisible {
			return
		}
		m.logLoading = false
		message := errorText(err)
		changed := manual || m.logLoadingShown || message != m.logError
		m.logError = message
		if err == nil && output != m.logs.text {
			m.logs.update(output)
			changed = true
		}
		if changed {
			m.publish(m.showLogs())
		}
	}()
}

func (m *manager) stopList() {
	if m.listCancel != nil {
		m.listCancel()
	}
	m.listGeneration++
	m.listLoading = false
}

func (m *manager) stopUnusedList() {
	if !m.listOpen && !m.logsVisible {
		m.stopList()
	}
}

func (m *manager) stopLogs() {
	if m.logCancel != nil {
		m.logCancel()
	}
	m.logGeneration++
	m.logLoading = false
}

func (m *manager) selectLogs(c container) error {
	m.stopLogs()
	m.selected = c
	m.logs.update("")
	m.logs.query, m.logs.filter = "", nil
	m.logError = ""
	m.updateLogOptions()
	m.loadLogs(true)
	return m.showLogs()
}

func (m *manager) event(e peb.UIEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch e.ID {
	case "containers":
		if e.Event.Kind == "close" {
			m.listOpen = false
			m.stopUnusedList()
			return nil
		}
		if !m.listOpen || e.Event.Kind != "click" {
			return nil
		}
		switch e.Event.Ref {
		case "refresh":
			m.loadList(true)
			return m.showList()
		case startDocker:
			if m.stopped == noService || m.busyAction != "" || m.listLoadingShown {
				return nil
			}
			m.stopList()
			switch m.stopped {
			case desktop:
				m.operate(startDocker, "docker", "desktop", "start")
			case engine:
				m.operate(startDocker, "systemctl", "start", "docker.service")
			case rootlessEngine:
				m.operate(startDocker, "systemctl", "--user", "start", "docker.service")
			}
			return m.showList()
		}
		action, id, ok := strings.Cut(e.Event.Ref, ":")
		if !ok {
			return nil
		}
		if group, ok := strings.CutPrefix(id, "group:"); ok {
			return m.groupEvent(action, group)
		}
		for _, c := range m.containers {
			if c.ID != id {
				continue
			}
			if action == "ports" && strings.Contains(c.Ports, "->") {
				m.menu, m.confirm = "", nil
				if m.portsID == id {
					m.portsID = ""
				} else {
					m.portsID = id
				}
				return m.showList()
			}
			if action == "logs" || action == "log-icon" {
				m.logContext = e.Context
				m.logsOpen, m.logsVisible, m.paused = true, true, false
				if err := m.selectLogs(c); err != nil {
					return err
				}
				m.listOpen = false
				return m.publisher.CloseUI("containers")
			}
			if m.busyAction == "" && c.allows(action) {
				m.operate(action, "docker", action, "--", id)
				return m.showList()
			}
			break
		}
	case "logs":
		if !m.logsOpen {
			return nil
		}
		switch e.Event.Kind {
		case "close":
			m.logsOpen, m.logsVisible = false, false
			m.logs = logView{}
			m.stopLogs()
			m.stopUnusedList()
		case "visibilitychange":
			m.logsVisible = e.Event.Value == "visible"
			if !m.logsVisible {
				m.stopLogs()
				m.stopUnusedList()
			} else {
				m.loadList(false)
				if !m.paused {
					m.loadLogs(true)
				}
				return m.showLogs()
			}
		case "input":
			if e.Event.Ref == "log-query" && m.logs.search && !m.logs.raw && e.Event.Value != m.logs.query {
				m.logs.searchFor(e.Event.Value)
				return m.showLogs()
			}
		case "change":
			switch e.Event.Ref {
			case "log-fold":
				m.logs.unfold = !e.Event.Checked
			case "log-zone":
				if e.Event.Value != "UTC" && e.Event.Value != "UTC+8" {
					return nil
				}
				m.logs.utc8 = e.Event.Value == "UTC+8"
			case "log-container":
				if m.logsVisible && e.Event.Value != m.selected.ID {
					for _, c := range m.containers {
						if c.ID == e.Event.Value {
							return m.selectLogs(c)
						}
					}
				}
				return nil
			default:
				return nil
			}
			m.logs.update(m.logs.text)
			return m.showLogs()
		case "click":
			switch e.Event.Ref {
			case "clear-logs":
				m.stopLogs()
				m.logs.update("")
				m.logError = ""
			case "refresh-logs":
				m.loadLogs(true)
			case "pause":
				m.paused = !m.paused
				if m.paused {
					m.stopLogs()
				} else {
					m.loadLogs(true)
				}
			default:
				if !m.logs.click(e.Event.Ref) {
					return nil
				}
			}
			return m.showLogs()
		}
	}
	return nil
}

func (m *manager) groupEvent(action, group string) error {
	for prefix, g := range containerGroups(m.containers) {
		if prefix == "" || prefix != group {
			continue
		}
		switch action {
		case "toggle":
			m.menu, m.confirm, m.portsID = "", nil, ""
			if m.expanded[prefix] {
				delete(m.expanded, prefix)
			} else {
				if m.expanded == nil {
					m.expanded = make(map[string]bool)
				}
				m.expanded[prefix] = true
			}
		case "cancel":
			m.menu, m.confirm = "", nil
		case "menu":
			m.confirm = nil
			if m.menu == prefix {
				m.menu = ""
			} else {
				m.menu = prefix
			}
		default:
			if m.busyAction != "" || m.menu != prefix {
				return nil
			}
			if len(m.confirm) > 0 {
				if action != "confirm" {
					return nil
				}
				// A refresh may have replaced containers under the same prefix.
				if args := g.arguments(m.confirm[0]); slices.Equal(args, m.confirm) {
					m.operate(args[0], "docker", args...)
				} else {
					m.confirm = nil
					m.operationError = "分组状态已变化，请重新选择操作。"
				}
			} else if _, valid := actionLabels[action]; valid {
				args := g.arguments(action)
				if len(args) == 2 {
					return nil
				}
				if action == "start" {
					m.operate(action, "docker", args...)
				} else {
					m.confirm = args
				}
			} else {
				return nil
			}
		}
		return m.showList()
	}
	return nil
}

func (m *manager) operate(action, name string, args ...string) {
	m.menu, m.confirm = "", nil
	m.busyAction, m.operationError = action, ""
	go func() {
		_, err := m.run(m.ctx, name, args...)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.busyAction = ""
		m.operationError = errorText(err)
		// Discard a pre-operation snapshot before fetching the resulting state.
		m.stopList()
		m.loadList(action == startDocker && m.listOpen)
		if m.listOpen {
			m.publish(m.showList())
		} else if err != nil {
			m.publish(m.publisher.Show(peb.UI{ID: "operation-error", Title: "Docker 操作失败", Kind: peb.Notification,
				Context: m.listContext, Severity: peb.NotificationError,
				View: errorView(m.operationError)}))
		}
		if !m.paused {
			m.loadLogs(true)
		}
	}()
}

func errorText(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

func (m *manager) publish(err error) {
	if err != nil && m.ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "[ERROR]", err)
	}
}
