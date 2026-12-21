package main

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type dockerService uint8

const (
	noService dockerService = iota
	desktop
	engine
	rootlessEngine
)

const startDocker = "start-docker"

// A failed ps alone doesn't imply Docker is stopped. Match the current CLI
// endpoint to a local service and require an explicit stopped state.
func (m *manager) stoppedService(ctx context.Context) dockerService {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	host, err := m.run(ctx, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if err != nil {
		return noService
	}
	service := localService(strings.TrimSpace(host))
	switch service {
	case noService:
		return noService
	case engine, rootlessEngine:
		args := []string{"--user", "show", "docker.service", "--property=LoadState,ActiveState"}
		if service == engine {
			args = args[1:]
		}
		state, err := m.run(ctx, "systemctl", args...)
		if err == nil && strings.Contains(state, "LoadState=loaded") {
			if strings.Contains(state, "ActiveState=inactive") || strings.Contains(state, "ActiveState=failed") {
				return service
			}
			return noService
		}
		// Docker Desktop can switch back to the default socket when it exits.
		if service == rootlessEngine {
			return noService
		}
	}
	out, err := m.run(ctx, "docker", "desktop", "status", "--format", "json")
	var status struct{ Status string }
	if err == nil && json.Unmarshal([]byte(out), &status) == nil && status.Status == "stopped" {
		return desktop
	}
	return noService
}

func localService(host string) dockerService {
	switch host {
	case "unix:///var/run/docker.sock", "unix:///run/docker.sock":
		if runtime.GOOS == "linux" {
			return engine
		}
		return desktop
	case "npipe:////./pipe/docker_engine", "npipe:////./pipe/dockerDesktopLinuxEngine", "npipe:////./pipe/dockerDesktopWindowsEngine":
		return desktop
	}
	if runtime.GOOS == "linux" && host == "unix:///run/user/"+strconv.Itoa(os.Getuid())+"/docker.sock" {
		return rootlessEngine
	}
	if home, err := os.UserHomeDir(); err == nil {
		switch host {
		case "unix://" + home + "/.docker/desktop/docker.sock", "unix://" + home + "/.docker/run/docker.sock":
			return desktop
		}
	}
	return noService
}
