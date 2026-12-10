# gone-desktop

A small, modern Wayland desktop built entirely in pure Go — no cgo, no
third-party modules, GPU-friendly with a CPU fallback.

![Desktop](docs/desktop-0.1.3.0.png)

The top panel carries the app grid, workspace indicator, active window title,
network/battery/volume tray, clock and power button. The launcher, notification
centre and settings overdraw the client area:

| Launcher | Settings |
| --- | --- |
| ![Launcher](docs/launcher-0.1.3.0.png) | ![Settings](docs/settings-0.1.3.0.png) |

The application marketplace is opened with **Super+A** or the bag icon in the panel:

![App Store](docs/store-0.1.3.0.png)

It is the top layer of a two-module design:

| Module | Role |
| --- | --- |
| `lumen` | The compositor library: Wayland protocol, renderer backends (DRM/KMS, fbdev, in-memory), input devices and the scene graph. It has no desktop policy. |
| `gone-desktop` | The desktop: session lifecycle, XDG environment, VT hand-over, shell layer, autostart and configuration. It imports `lumen` and contains no protocol code. |

The split keeps the two concerns independently testable: `lumen` can be used
as a bare compositor in another project, while `gone-desktop` could in
principle drive a different compositor implementing the same small public
API. `lumen` is included as a **git submodule**, so clone with:

```sh
git clone --recurse-submodules git@github.com:laoliu-zenith/gone-desktop.git
# if you already cloned without submodules:
git submodule update --init --recursive
```

The `go.work` in this repository lists both `.` and `./lumen`, so the modules
reference each other without `require`/`replace` edits in either `go.mod`.

## Minimal by default

The shell follows a quiet, rounded design. The top bar is a floating bar with
circular corners, and every overlay (launcher, settings, notifications) uses
the same radius. The default radius is 12 px and is adjustable from
**Appearance → Corner radius**; **Appearance → Rounded corners** turns it off
for square surfaces.

Optional chrome is disabled out of the box and can be enabled individually in
**Appearance settings**:

| Setting | Default |
| --- | --- |
| Window title in panel | off |
| Notification banners | off |
| Network / battery / volume tray icons | off |
| Animations | off |

The app grid, workspace indicator, clock, notification bell, settings and
power buttons stay visible as the essential controls. Shell settings live in
`$XDG_CONFIG_HOME/gone-desktop/settings.json`.

## App store

Press **Super+A** (or click the bag icon in the panel) to open the App Store.
It lists applications from a JSON catalog and installs the selected package
through the `toge` package tool; progress and results appear as notifications.
Search matches name, package, category and description; **Enter** installs the
highlighted entry and **Esc** closes the store.

The catalog is loaded from, in order:

1. `$GONE_APPS_CATALOG` — a local JSON file or an `http(s)` URL
2. `$XDG_DATA_HOME/gone-desktop/apps.json` (or `~/.local/share/...`)
3. `/usr/local/share/gone-desktop/apps.json`, `/usr/share/gone-desktop/apps.json`
4. A built-in catalog of common Debian packages

Each entry has `name`, `package`, `description` and `category` fields. The
shipped catalog is installed to `share/gone-desktop/apps.json`; a built-in list
is used when no file is present.

## Look and feel

- **Typography** — the shell uses an embedded, subset DejaVu Sans with
  anti-aliased vector outlines and proportional spacing instead of a blocky
  bitmap font. It is rendered by `lumen/render` with no cgo or system font
  dependency, and falls back to a built-in bitmap glyph for missing runes.
- **Wallpaper** — the compositor generates an abstract artwork in code: a
  deep gradient, soft glows, concentric ripple rings, a diagonal light sweep
  and a faint dot grid. It is painted at 2× resolution and downsampled for
  smooth high-DPI output, then cached. No image assets are required.
- **App icons** — launcher icons are generated per application from a hash of
  its name and icon key: a colored tile with a small geometric monogram. No
  question-mark placeholders and no icon-theme dependency.
- **Window corners** — the compositor clips every client surface with a 12 px
  circular corner radius, so application windows match the shell surfaces.
- **Motion** — overlays (launcher, settings, notification centre, overview,
  switcher) slide in over ~200 ms. Motion is on by default and can be turned
  off with **Appearance → Animations**.

## Building

Go 1.27.1 or newer is required. Build from this directory:

```sh
make build          # linux/arm64 by default
make cross          # explicitly named gone-desktop-linux-arm64
make test
make vet
```

The default `GOARCH` is `arm64`; override it for a native build, e.g.
`make build GOARCH=$(go env GOARCH)`. There is no cgo and no third-party
dependency, so cross-compilation needs no C toolchain.

## Installing

```sh
make install PREFIX=/usr DESTDIR=/tmp/stage
```

`install/install.sh` can also be called directly:

```sh
sh install/install.sh [options] ./gone-desktop
```

| Option | Meaning |
| --- | --- |
| `--prefix=DIR` | Installation prefix (default `/usr/local`) |
| `--destdir=DIR` | Stage root prepended to every path |
| `--bindir=DIR` | Binary directory (default `PREFIX/bin`) |

It installs the binary, the XSession entry
(`share/xsessions/gone-desktop.desktop`), a systemd user unit
(`lib/systemd/user/gone-desktop.service`), udev rules
(`/etc/udev/rules.d/99-gone-desktop.rules`), the sparkd unit
(`/etc/sparkd/gone-desktop.service`) and the configuration directories.
`@@BINDIR@@` placeholders in the templates are replaced with the chosen
binary directory.

## Running

```sh
gone-desktop                 # load ~/.config/gone-desktop/config.json
gone-desktop --init          # write a default configuration
gone-desktop --config-path   # print the configuration path
gone-desktop --dump-config   # print the effective configuration
gone-desktop --version
```

The compositor listens on `$XDG_RUNTIME_DIR/wayland-0` by default and exports
`WAYLAND_DISPLAY` to every child process. Stop it with `SIGINT` or `SIGTERM`;
autostarted applications and the VT are cleaned up before exit.

## Configuration

Configuration is JSON at `$XDG_CONFIG_HOME/gone-desktop/config.json`
(normally `~/.config/gone-desktop/config.json`). Missing keys keep their
defaults, so a minimal file is valid:

```json
{
  "prefer_gpu": true,
  "vt": "auto",
  "workspaces": 4,
  "panel_height": 32,
  "background": "#181a20",
  "accent": "#58a6ff",
  "autostart": true,
  "keybindings": { "terminal": "Super+Return" },
  "environment": { "MOZ_ENABLE_WAYLAND": "1" }
}
```

| Key | Default | Purpose |
| --- | --- | --- |
| `terminal` | `xterm` | Program started by the terminal shortcut |
| `launcher` | `dmenu_run` | Program started by the launcher shortcut (empty disables) |
| `prefer_gpu` | `true` | Try DRM/KMS first |
| `socket` | `wayland-0` | Wayland socket name |
| `headless` | `false` | Skip input grabbing and VT hand-over |
| `vt` | `auto` | `auto`, `ttyN`, `N`, or `off` |
| `workspaces` | `4` | Number of workspaces (1–32) |
| `panel_height` | `32` | Shell panel height (16–256) |
| `background`, `accent` | `#181a20`, `#58a6ff` | Panel colours |
| `autostart` | `true` | Scan XDG autostart directories |
| `keybindings` | see below | `Action` → `Modifier+Key` |
| `environment` | `{}` | Extra environment for the session and children |
| `log_level` | `info` | `debug`, `info`, `warn`, `error` |

Bindings use `Super`, `Ctrl`, `Alt`, `Shift` and `Caps` plus a key name
(`Return`, `F4`, `Left`, digits, letters). The defaults are:

| Shortcut | Action |
| --- | --- |
| `Super+Q` | Quit the session |
| `Alt+F4` | Close the active window |
| `Super+Return` | Launch a terminal |
| `Super+D` | Launch the application launcher |
| `Super+Left` / `Super+Right` | Previous / next workspace |
| `Super+1` … `Super+4` | Switch to workspace 1–4 |

`session.Session.HandleEvent` is the entry point for these bindings. The
compositor fans input events out to independent subscribers (`lumen.Compositor.Events`),
so the shell, the session shortcuts and Wayland clients all see the same
events without competing for a single channel.

## Autostart

On startup the session scans `/etc/xdg/autostart` (or `$XDG_CONFIG_DIRS`) and
`$XDG_CONFIG_HOME/autostart`, in that order, so user entries override system
ones. `Hidden`, `X-GNOME-Autostart-enabled`, `TryExec`, `OnlyShowIn` and
`NotShowIn` are honoured. Exec field codes that need file arguments are
dropped, as required for autostart. Applications receive the session
environment and are terminated on logout.

## Rendering backends

`lumen` selects a backend in this order:

1. **DRM/KMS (`drm`)** — used when `prefer_gpu` is true and a render node is
   available. Needs the udev rules installed.
2. **fbdev (`fbdev`)** — a linear `/dev/fb0` framebuffer, used as a fallback.
3. **In-memory** — used in headless mode; the compositor still serves
   Wayland clients, which makes `make test` possible without a display.

The active backend and output size are logged at startup. Set
`"prefer_gpu": false` to force the CPU path on machines with a broken DRM
driver.

## Linux compatibility

- Linux kernel with DRM/KMS or fbdev and `evdev` input support.
- Wayland clients using `wl_compositor`, `wl_shm`, `xdg_wm_base` and `wl_seat`.
- systemd is optional: the shipped user unit is provided for convenience;
  a display manager can use the XSession entry instead, and `sparkd` can
  start the session through its unit file.
- A logind seat is recommended for unprivileged DRM/input access; the udev
  rules add the `render`, `input` and `tty` groups as a fallback.
- Running as root is not required for the in-memory backend. VT hand-over,
  DRM modesetting and raw input devices need the usual privileges and are
  skipped with a warning when unavailable (for example in a container or an
  existing X11 session).
