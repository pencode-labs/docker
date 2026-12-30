# Docker for Pencode

A Docker container manager using Pencode's native extension UI and current theme.

- Click the container icon in the top-right title bar to list all containers in the current Docker context, including stopped containers.
- If the current endpoint is local and Docker is stopped, click **启动 Docker** to start Docker Desktop (requires `docker desktop`) or a Linux systemd-managed Docker Engine, including rootless installations. The action runs as the workspace server user and refreshes the list when it finishes.
- Names sharing a prefix such as `xiuxing-dev-` appear in a collapsible group with a running count. Hover over a shortened name to see the full container name. The popup title shows the Docker context detected on open or manual refresh.
- Click a port mapping such as `8800 → 80` to inspect all published addresses and protocols. The summary combines matching IPv4 and IPv6 wildcard bindings.
- Start, stop or restart an individual container, or choose **整组操作** for a group. Group stop and restart require confirmation. Restart includes eligible stopped containers. Actions run in the background and refresh the list when complete.
- Click a container name or the log icon to open its logs in the bottom panel. Use the container selector to switch logs, including while automatic refresh is paused.
- The default overview groups stdout and stderr by date, shows millisecond timestamps, and summarizes Apache messages and HTTP access logs. Use the footer to switch between UTC and UTC+8 or disable **合并重复**. Only consecutive identical messages on the same displayed date are grouped.
- Click a row to inspect and copy the original lines with full timestamps. The search button filters both summaries and original text, including hidden request metadata. Toggle line wrapping for long summaries, or choose **终端原文** to see the entire snapshot with native ANSI colors, cursor controls and terminal find.
- Lists and visible logs refresh every three seconds. Logs show the latest 300 lines, bounded to 256 KiB. Auto-scroll follows new output until you scroll up; pause automatic refresh to inspect or copy logs.
- Clear the currently displayed logs from the panel without affecting the container.
- Hidden or closed surfaces stop polling; closing a surface cancels its pending read. An already requested start/stop/restart continues until it completes or the extension shuts down.

## Build and install

Requires Go 1.27 or newer, Pencode with the matching PEB SDK, and Docker CLI on the **workspace server**. The extension uses that server's Docker context, credentials and environment (`DOCKER_HOST`, `DOCKER_CONTEXT`, etc.). The Pencode server user needs permission to access the Docker daemon and to start it when using the start button.

```sh
git clone https://github.com/pencode-labs/docker.git
cd docker
go build -o bin/docker .
```

In Pencode's extension manager, choose **Install from local directory** and select this checkout. Build for the workspace server's OS and architecture when using a remote workspace.

For Windows, build `bin/docker.exe` and update `entry` in `resources/extension.json` to `bin/docker.exe`. Release packages set the correct entry automatically.

## Development

```sh
go test -race ./...
go vet ./...
fieldalignment ./...
```

Tests use a fake CLI to cover process execution, stderr logs, cancellation, output limits and UI lifecycle without touching real containers.

Push a `v*` tag to build Linux, macOS and Windows release archives for amd64 and arm64, with checksums, using the same release workflow as other Pencode extensions.

## License

MIT. The container icon is from Lucide under its ISC license; see `resources/LUCIDE-LICENSE.txt`.

## Releases

Push a version tag such as `v0.1.0` to test, cross-compile and publish a GitHub
Release automatically. Linux, macOS (`darwin`) and Windows each support `amd64`
and `arm64`. Prerelease tags such as `v0.2.0-rc.1` create prereleases.

Assets use `<extension-id>-<tag>-<os>-<arch>.zip`, accompanied by `SHA256SUMS`.
Each ZIP has one top-level `<extension-id>/` directory containing `bin/`,
`resources/extension.json`, the README, license and all resource notices. The
packaged manifest uses the tag version and Windows entries include `.exe`.

Download the archive matching the **workspace server's** OS and architecture.
Extract it directly into `~/.pencode/extensions/` (Windows:
`%USERPROFILE%/.pencode/extensions/`), preserving executable permissions. For
example, `unzip docker-v0.1.0-linux-amd64.zip -d ~/.pencode/extensions/` installs
`~/.pencode/extensions/docker/resources/extension.json`. Restart Pencode to discover the extension.
For remote workspaces, extract on the remote server. You can also select the
extracted `<extension-id>/` directory in the extension manager's local-directory
installation flow. No Go toolchain is needed to use a release package; extension
specific tools described above still need to be available on the workspace server.
