# pwncamera

> **English** | [简体中文](README.md)

<p align="center">
  <img src="assets/logo.png" alt="pwncamera" width="160">
</p>

<p align="center">
  <code>ONVIF</code> · <code>RTSP</code> · <code>WS-Discovery</code> · <code>MCP</code> · Go 1.22+ · single binary
</p>

<p align="center">
  <a href="https://github.com/ctkqiang/PwnCamera/actions/workflows/ci.yml"><img src="https://github.com/ctkqiang/PwnCamera/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/ctkqiang/PwnCamera/releases"><img src="https://img.shields.io/github/v/release/ctkqiang/PwnCamera?color=red" alt="release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPLv3-blue" alt="license"></a>
</p>

`pwncamera` is an authorized security assessment tool for **IP cameras (ONVIF / RTSP / HTTP(S) / WebRTC)**:
discover devices, validate credentials, enumerate configuration, extract stream URLs and record/snapshot —
all from one command line.

- **A single binary**: runs directly on Windows / macOS / Linux / FreeBSD / Termux — no Python, no root.
- **Zero runtime dependencies**: ONVIF SOAP, WS-Discovery and RTSP Digest are implemented on the Go standard
  library alone; a 466-entry vendor knowledge base is compiled into the binary.
- **More than ONVIF / RTSP**: `pwncamera hunt` expands candidates using the interface's real netmask, confirms
  which hosts are alive first, then layers WS-Discovery / mDNS / SSDP / Xiaomi miIO and TCP fingerprints.
  That covers ONVIF, RTSP, HTTP(S) panels, MJPEG streams, WebRTC gateways (MediaMTX / go2rtc), phone camera
  apps (IP Webcam / DroidCam) and cloud-only Mi Home cameras. Every hit carries its evidence, `--inventory`
  lists all live devices, and phone cameras can be grabbed with `--grab` or previewed with `--play`.
- **Mobile app**: [`mobile/`](mobile/) is a Fyne Android / iOS app with Bundle ID `xin.ctkqiang.pwncamera`.
  It scans the current Wi-Fi with a single tap, reuses the same discovery protocols, ships theme / English /
  Simplified Chinese preferences with developer credits, and can save the first frame of a phone camera.
- **Callable by LLMs**: `pwncamera mcp` starts an MCP (Model Context Protocol) stdio server exposing 19 tools
  (with ToolAnnotations and structuredContent), read-only Resources and preset Prompts — plug it straight into
  Claude Desktop / Cursor / a custom agent. See the MCP section below.
- **Understandable process**: every step is numbered, timed and reported; `-v` explains *why* each decision
  was made.
- **Fits any terminal**: readable from a 40-column portrait pane to a 200-column split — narrow screens switch
  to a single column, wide screens expand to two.
- **Script-friendly**: exit codes distinguish success / failure / user abort; `NO_COLOR` and non-TTY output
  automatically switch to plain text.

> ⚠️ Use only against targets you have **written authorization** to test. Authentication attempts are logged
> by the device and by firewalls; `onvif reset` / `onvif reboot` / `onvif deface` have real operational impact.

---

## Installation

### go install (recommended)

```bash
go install github.com/ctkqiang/pwncamera@latest
pwncamera help
```

Install a specific version, or from a source checkout:

```bash
go install github.com/ctkqiang/pwncamera@v0.1.2
go install ./cmd/pwncamera        # from the repository root
```

`go install` places the binary in `$(go env GOPATH)/bin`; make sure that directory is on your `PATH`.

### Prebuilt binaries

Download the archive for your platform from [Releases](https://github.com/ctkqiang/PwnCamera/releases),
unpack it and put `pwncamera` on your `PATH`:

| Platform | Example asset name |
| --- | --- |
| macOS (Apple Silicon) | `pwncamera_0.1.2_darwin_arm64.tar.gz` |
| macOS (Intel) | `pwncamera_0.1.2_darwin_amd64.tar.gz` |
| Linux x86_64 | `pwncamera_0.1.2_linux_amd64.tar.gz` |
| Linux ARM64 | `pwncamera_0.1.2_linux_arm64.tar.gz` |
| Windows | `pwncamera_0.1.2_windows_amd64.zip` |
| Termux / Android | `pwncamera_0.1.2_android_arm64.tar.gz` |

Each release ships `pwncamera_<version>_checksums.txt`; `pwncamera update` uses it to verify downloads.

### Termux (Android)

```bash
pkg update && pkg install golang
go install github.com/ctkqiang/pwncamera@latest

# Install ffmpeg only if you need recording / snapshots / preview
pkg install ffmpeg

pwncamera version
pwncamera discover wlan0
```

Termux notes:

- When the system has no `ping` (not in the default image — it lives in `iputils`), the reachability check is
  skipped automatically and probing still works. Run `pkg install iputils` to restore ICMP checks.
- Recordings / snapshots go to `~/.pwncamera/{recordings,snapshots}` by default. For shared storage use
  `export PWNCAMERA_HOME=~/storage/shared/pwncamera` (after `termux-setup-storage`).
- You can also download the `android_arm64` asset directly, `chmod +x` it and drop it into `$PREFIX/bin`.

### Building from source

```bash
git clone https://github.com/ctkqiang/PwnCamera
cd PwnCamera
make build            # build/pwncamera
make install          # install into GOPATH/bin
make termux           # cross-compile the Termux artifact
```

Optional external dependencies (only needed for stream-related actions):

| Tool | Purpose | Install |
| --- | --- | --- |
| `ffmpeg` | Recording, snapshots | `brew install ffmpeg` / `apt install ffmpeg` / `pkg install ffmpeg` |
| `ffplay` | Live preview (`--legacy`) | Ships with the ffmpeg suite |
| `ffprobe` | RTSP compatibility fallback probing | Ships with the ffmpeg suite |

When a dependency is missing the command fails loudly with installation instructions — it never degrades
silently.

### Mobile app (Fyne / Android / iOS)

[`mobile/`](mobile/) is a Fyne mobile app in its own Go module, Bundle ID `xin.ctkqiang.pwncamera`.
It reuses the repository's ONVIF / RTSP / HTTP / mDNS / SSDP / miIO discovery logic and scans the current
Wi-Fi `/24` from the phone:

- One-tap scan → device cards → details (protocol, vendor, media URLs, evidence);
- **Signal locate page**: a warmer/colder Wi-Fi meter for walking around (reusing the desktop `locate` reading
  and scoring logic) with live signal bars, `▲ warmer / ▼ colder` trends and a closing peak table. Mobile
  operating systems do not expose Wi-Fi scan results to third-party apps, so this page explains that clearly on
  Android / iOS while working in the desktop debug build;
- **Technical terminal**: the same command set as the desktop CLI (`help` / `hunt` / `locate` / `onvif` /
  `rtsp` / `scan` / `audit` / `crack` / `diff` / `scope` / `cache` / `man` …); `mcp` and `update` explain why
  they only run on desktop;
- Phone camera apps (IP Webcam / DroidCam / Iriun / EpocCam / Camo / CameraFi) are flagged separately;
- Save the first frame of an HTTP camera;
- Preferences offer theme (system / light / dark) and language (system / English / 简体中文) plus developer
  credits;
- The app icon reuses `assets/logo.png`.

| Discover | Preferences |
| --- | --- |
| <img src="mobile/screenshots/scan-en.png" alt="PwnCamera mobile discover page" width="300"> | <img src="mobile/screenshots/prefs-zh.png" alt="PwnCamera mobile preferences" width="300"> |

Build:

```bash
make mobile               # desktop debug build: build/pwncamera-mobile
make mobile-run           # run the mobile UI directly (desktop debug)
make mobile-test          # mobile unit tests (including zh/en string parity)
make mobile-check         # mobile format → vet → tests
make mobile-android-env   # show the auto-detected Android SDK / NDK / JDK / adb
make mobile-android       # package the APK; auto adb install + launch when one device is attached
make mobile-install       # install an existing APK
make mobile-ios           # iOS packaging (requires a certificate / profile)
make mobile-clean         # remove mobile artifacts
make check-all            # full desktop CLI + mobile checks
```

`make mobile-android` picks up Android Studio's SDK / NDK / JBR automatically — **no manual export needed**.
With several devices attached, select one via `ADB_SERIAL=<serial>`.
APKs are written to `build/android/PwnCamera.apk`; GitHub Actions and GitLab CI both build and upload the
Android APK artifact (arm64 in CI to keep the size down).

For detailed prerequisites, iOS builds, screenshots and network boundaries see
[`mobile/README.md`](mobile/README.md).
The Android debug APK has been verified on an emulator: it discovers a fake IP Webcam on the host, shows
details and saves the first frame.

> The mobile app only scans the current Wi-Fi `/24`; use the desktop build with `pwncamera hunt --wide` for a
> mall-scale `/16` or cross-VLAN targets. AP isolation, cloud-only devices and "remotely turning on a camera"
> are out of scope.

---

## Documentation site

Online docs (Vue 3 + TypeScript, statically deployed to GitHub Pages):
<https://www.ctkqiang.xin/PwnCamera/>

Site copyright: © Nezha Network Security · authorized targets only. Sources live in [`docs/`](docs/);
preview locally:

```bash
cd docs
npm install
npm run dev        # http://localhost:5173
```

The site covers installation, the command reference, internals (ONVIF auth chain, RTSP status-code decisions,
channel-enumeration false-positive guards, atomic cache writes), LAN hunting (multi-protocol fingerprints and
boundaries), MCP integration (client config, 19 tools, Resources / Prompts and the recommended flow), output
conventions, the platform matrix and FAQ.
Pushing to `main` with changes under `docs/**` makes `.github/workflows/pages.yml` build and deploy it; on first
use select **GitHub Actions** as the source under **Settings → Pages**.

## Quick start

```bash
pwncamera help                         # grouped overview
pwncamera help onvif                   # full usage for one subcommand
pwncamera version                      # version / platform / data directory
pwncamera hunt en0                     # hunt the subnet: ONVIF/RTSP/HTTP/WebRTC/phone apps
pwncamera discover en0                 # ONVIF-only discovery (multicast)
pwncamera scan 192.168.1.10            # full assessment: ONVIF → enumeration → RTSP
pwncamera scan 192.168.1.10 --record auto   # record as soon as a stream is found
pwncamera onvif info 192.168.1.10 -ou admin -op admin
pwncamera rtsp channels 192.168.1.10 --multi-channel
pwncamera web sg                       # live browser dashboard for public cameras (→ http://127.0.0.1:8080)
```

`pwncamera 192.168.1.10` is shorthand for `pwncamera scan 192.168.1.10`.

---

## Screenshots

<p align="center">
  <a href="assets/discover.png"><img src="assets/discover.png" alt="pwncamera discover in action" width="880"></a>
</p>

<p align="center">
  <sub><code>pwncamera discover</code> · multicast ONVIF discovery with device profile and result summary (click to enlarge)</sub>
</p>

<p align="center">
  <a href="assets/rtsp-record.png"><img src="assets/rtsp-record.png" alt="pwncamera rtsp record in action" width="880"></a>
</p>

<p align="center">
  <sub><code>pwncamera rtsp record &lt;target&gt; --out auto</code> · reuses cached credentials, names the file and starts recording</sub>
</p>

---

## Command reference

### Recon

> Can't find a device? Run `pwncamera hunt en0` first: it expands the subnet by the real netmask, performs
> ARP/neighbour-table liveness discovery, then layers WS-Discovery / mDNS / SSDP / miIO and TCP fingerprints
> instead of relying on a single protocol. One pass covers ONVIF, RTSP, HTTP(S), MJPEG, WebRTC gateways and
> Mi Home devices. Use `pwncamera discover en0 --sweep` when you only care about ONVIF. Multicast is often
> blocked by VPNs, firewalls, macOS local-network permissions or Termux; `--sweep` uses TCP liveness plus SOAP
> confirmation and needs no multicast. discover stops after 15 seconds by default, showing an in-place spinner
> and progress bar on interactive terminals and degrading to a one-line heartbeat every 5 seconds in pipes —
> it never hangs silently.

| Command | Description |
| --- | --- |
| `hunt [iface\|CIDR\|all]` | LAN hunting: ONVIF / RTSP / HTTP(S) / MJPEG / WebRTC / phone apps (with per-host scoring) |
| `locate [options]` | Walk-around mode: read-only system Wi-Fi scan that locates the camera by signal heat |
| `discover [iface\|all]` | ONVIF discovery (15 seconds by default; `--sweep` falls back to TCP scanning) |
| `feeds [sources\|list\|show\|grab\|tui]` | Public open-data traffic/weather cameras & OSM surveillance registry (Singapore / Hong Kong / Finland / UK London / Global OSM) |
| `tui [sg\|hk\|fi\|uk\|osm]` | Interactive terminal UI (TUI): switch sources, search, inline ANSI/ASCII snapshot preview, grab & GeoJSON export |
| `web [sg\|hk\|fi\|uk\|osm\|all]` | Local Gin web dashboard: a browser view that polls public camera lists and proxies snapshots in real time (`127.0.0.1:8080` by default) |
| `scan <target> [options]` | Full assessment: ONVIF auth → enumeration → RTSP auth → channels → streaming (`--audit` adds posture assessment) |
| `audit <target> [options]` | Passive security posture assessment and known-CVE fingerprint matching (`--offline` and `--json` supported) |

### ONVIF

| Command | Description |
| --- | --- |
| `onvif info <target>` | Device information + accounts + network + profiles + stream URLs |
| `onvif users/network/profiles/streams/snapshots/osd/logs/ptz <target>` | Single-item enumeration |
| `onvif reboot/reset <target>` | Reboot / factory reset (requires confirmation) |
| `onvif move <target> <direction,seconds>` | PTZ move, e.g. `right,2` |
| `onvif deface <target> [message]` | Overlay the OSD with text and save a restore profile |
| `onvif undeface <target>` | Restore the OSD from the profile |
| `onvif shell <target>` | Interactive ONVIF session |

### RTSP

| Command | Description |
| --- | --- |
| `rtsp banner <target>` | Read the Server banner and infer the vendor |
| `rtsp probe --url <rtsp://...>` | Probe an explicit URL |
| `rtsp inspect <target> [--json]` | Pure-Go deep SDP parsing: codec / resolution / control tracks / hidden audio tracks |
| `rtsp brute <target>` | Credential brute force only, prints working combinations |
| `rtsp channels <target>` | Enumerate available DVR/NVR channels |
| `rtsp record/snapshot <target> --out auto` | Record / snapshot |
| `rtsp play <target>` | Live ffplay preview |

### Credentials

> Offline cracking sends no packets to the device: once you hold a 401 challenge or a captured WS-Security
> header, every hash input (`realm` / `nonce` / `created`) is already on hand, so the dictionary is replayed
> locally. No account lockout is triggered and dictionary size is not bounded by `--rate`.

| Command | Description |
| --- | --- |
| `crack digest` | Offline RTSP Digest / Basic cracking (capture live with `--url`, or replay a capture with `--challenge` / `--authorization`) |
| `crack wsse` | Offline ONVIF WS-Security `Base64(SHA1(nonce‖created‖password))` cracking |
| `crack wordlist` | Generate a target-specific dictionary: knowledge base + vendor profiles + hostname/vendor derivations (`--out` written with mode 0600) |

```bash
# Capture a live 401 challenge and crack it offline against a dictionary
pwncamera crack digest --url rtsp://192.168.1.10:554/stream1 --passwords list.txt

# Replay a capture: challenge header + full authorization header (response/uri/nc/cnonce split automatically)
pwncamera crack digest --challenge 'Digest realm="IP Camera", nonce="abc", qop="auth"' \
  --authorization 'Digest username="admin", response="...", uri="/", nc=00000001, cnonce="..."' \
  --passwords list.txt

# ONVIF WS-Security digest (nonce is decoded to raw bytes before hashing)
pwncamera crack wsse --nonce Tnl7WlQ0b1pUaw== --created 2026-01-02T03:04:05Z --digest 3Vv1... --passwords list.txt

# Generate a target dictionary
pwncamera crack wordlist --target cam-301 --probe --out cam301.txt
```

### Data and maintenance

| Command | Description |
| --- | --- |
| `scope show\|set\|check\|clear\|log` | Manage the authorized-scope allowlist and read the JSONL audit log |
| `vendors [keyword]` | Built-in RTSP vendor list (466 vendors) |
| `cache list\|show\|clear\|path` | Inspect / clear the `~/.pwncamera` cache |
| `update [--check]` | Download the release for this platform and upgrade in place |
| `mcp` | Run as an MCP server (stdio, JSON-RPC 2.0) for LLM clients |
| `man [page]` | Offline manual (`scan` / `onvif` / `rtsp` / `crack` / `discover` / `cache` / `install` / `mcp`) |
| `version` | Version, platform and data directory |
| `help [command]` | Overview or per-command usage |

Global guardrail flags (available on every subcommand and on `mcp`):

- `--scope <rule>` (or `PWNCAMERA_SCOPE` / `~/.pwncamera/scope.yaml`): restrict reachable IPs / CIDRs /
  hostnames (`!` prefix excludes). Out-of-scope targets are blocked before any network request is made;
- `--audit-log <path|auto>` (or `PWNCAMERA_AUDIT_LOG`): append every target access, scope block and destructive
  action to a JSONL audit log (no plaintext passwords are recorded).

### Main scan flags

| Flag | Description |
| --- | --- |
| `-oP, --onvif-port <port>` | Probe only the given ONVIF port |
| `-ou, -op` | ONVIF username / password (literal value or dictionary file) |
| `-P, --rtsp-port <port>` | Probe only the given RTSP port |
| `-u, -p` | RTSP username / password (literal value or dictionary file) |
| `-cn, --connection-string <string>` | RTSP connection string or dictionary file |
| `--vendor <vendor>` | Force the vendor, skipping banner inference |
| `--multi-channel` | Try channel paths first |
| `--record / --snapshot [filename]` | Record / snapshot; `auto` names the file automatically |
| `--threads <N>` / `--timeout <seconds>` | Concurrency and timeout |
| `-v, --verbose` | Explain each decision (port order, credential source, …) |
| `--no-cache` / `--fresh` | Cache policy |
| `--skip-onvif` / `--skip-rtsp` | Skip the corresponding stage |

An empty string is a valid credential (anonymous access); omitting the flag entirely means empty passwords are
never attempted.

---

## Live public-camera dashboard (web)

`pwncamera web` starts a local HTTP server built on [Gin](https://github.com/gin-gonic/gin) and renders the five
public sources from `pwncamera feeds` (Singapore LTA / Hong Kong Transport Dept / Finland Digitraffic / London
TfL JamCams / OpenStreetMap Overpass) as a browser dashboard that refreshes itself — the terminal table from
`feeds list`, turned into a page that re-fetches the list and reloads snapshots every 5 seconds.

```bash
pwncamera web                 # all sources → open http://127.0.0.1:8080
pwncamera web sg              # Singapore LTA only (listens on 127.0.0.1:8080)
pwncamera web uk --has-video  # London TfL cameras with MP4 streams
pwncamera web all --addr 0.0.0.0:8080 --refresh 3   # expose on the LAN (warns at startup)
pwncamera web sg --addr 0.0.0.0:880                 # use another port (e.g. an already-opened 880)
```

After launch the terminal only prints a few lines; the page lives in the browser:

```text
│ pwncamera web 公开摄像头实时看板 · Singapore · LTA / Data.gov.sg（sg）
[*] 打开浏览器: http://127.0.0.1:8080
[*] 数据源: Singapore · LTA / Data.gov.sg（sg） · 每 5s 刷新 · 快照经本机代理拉取 · Ctrl-C 停止
```

| Flag | Description |
| --- | --- |
| `--addr <host:port>` | Listen address, default `127.0.0.1:8080`; `0.0.0.0:8080` exposes it on the LAN (warning printed), `--addr 0.0.0.0:880` changes the port |
| `--refresh <sec>` | Browser refresh interval, default 5, range 1–300 |
| `-q, --query <keyword>` | Filter by ID / name / road / district / tag |
| `--limit <N>` | Max cameras shown per source (default 60; `0` = unlimited) |
| `--available-only` / `--has-video` | Only available cameras / only cameras with a video stream |
| `--api-key` / `--format` / `--bbox` / `--lat` / `--lon` / `--radius` / `--endpoint` / `--timeout` | Same meaning as in `pwncamera feeds` |
| `-v, --verbose` | Verbose request reasoning (Gin debug logs go to stderr) |

What the page shows:

- Top status pill (refreshing / updated at HH:MM:SS · elapsed) and "shown N · snapshots M" counters;
- Controls: source dropdown, keyword search (`/` focuses), available-only, refresh interval
  (2 / 5 / 10 / 30 / 60 s), pause/resume;
- Cards: snapshot thumbnail (click opens the full image in a new tab), name, `#ID`, district / road,
  coordinates, available / offline, JPEG / MP4, source badge and update time;
- Per-source errors (upstream limits, Overpass timeouts) are listed in a banner without blocking other sources.

| Endpoint | Description |
| --- | --- |
| `GET /` | Single-page dashboard: all CSS/JS inline, no external CDN |
| `GET /api/sources` | Source catalog (ID / region / provider / category / endpoint) |
| `GET /api/cameras?provider=all&q=&available=1&video=1&limit=` | Live list: one block per source (with `error` / `warnings` / `elapsed_ms` / `pending`) |
| `GET /api/snapshot/:provider/:id` | Snapshot proxy: resolves the image by source + camera ID from the registry table |
| `GET /healthz` | Liveness probe: `{"ok":true,"refresh_ms":5000}` |

Design choices:

- **Localhost by default**: `127.0.0.1:8080` is all you need to open a browser. Binding `0.0.0.0` prints a
  warning — the dashboard has no auth, so exposing it on a LAN means anyone nearby can watch. When you do need
  other devices to reach it on a network you control, opt in explicitly with `--addr 0.0.0.0:8080` (or an
  already-opened port such as `--addr 0.0.0.0:880`).
- **Not an open proxy**: the snapshot endpoint only accepts a `provider + id` that actually exists in the
  registered sources; the real URL is looked up server-side, so the page cannot request arbitrary addresses
  (SSRF-safe).
- **One upstream hit per window**: list and snapshots are cached for a short TTL (half the refresh interval),
  so several open tabs still hit the upstream once.
- **Slow sources don't block the page**: OSM Overpass commonly takes 10–25 s; once the soft deadline passes
  (default `min(refresh, 5s)`) that source is returned with `"pending": true`, keeps fetching in the
  background, and fills in on the next refresh tick.
- **Works offline**: no external scripts, fonts or CDNs — without network the layout and controls still work,
  only new snapshots stop arriving.

`pwncamera feeds` / `pwncamera tui` and `pwncamera web` share the same data sources: `feeds` is for scripts
(`--json` / `--geojson`), `tui` for the terminal (see `man tui`), `web` for the browser (see `man web`).

---

## Output and logs

> Console output is in Chinese (the project's primary language); the sample transcript below is kept verbatim.
> Flags, exit codes, JSON fields and MCP payloads are language-neutral.

Every step has a stable number; skipped steps still hold their slot (`[~]`) so numbering never drifts with
arguments:

```
[*]  4/10 缓存检查                   ~/.pwncamera/cache/192.168.1.10.yaml
[+]  4/10 缓存检查                   命中 ONVIF/RTSP 凭据  (298µs)
[*]  6/10 ONVIF 认证                 端口 × 账号 × 口令
[+]  6/10 ONVIF 认证                 admin:admin @ 8080  (3ms)
[*]  7/10 ONVIF 枚举                 设备信息 · 账号 · 网络 · 流
[+]  7/10 ONVIF 枚举                 Hipcam · 2 条流  (5ms)
[+]  9/10 RTSP 凭据                  admin:admin @ /live  (1ms)
```

Prefixes are fixed in meaning: `[*]` in progress, `[+]` success, `[!]` warning, `[-]` failure, `[~]` skipped.
The run closes with a copy-pasteable "result + next step" command.

Add `-v` (or `PWNCAMERA_VERBOSE=1`) to explain each decision:

```
[*]  6/10 ONVIF 认证                 端口 × 账号 × 口令
[.] 端口：80, 443, 8000, 8001, 8080
[.] 凭据来源：知识库弱口令表
[.] 组合数：5 端口 × 10 账号 × 10 口令，单次超时 3.5s
```

### Screen size

The layout has three tiers driven by `COLUMNS` (or the real terminal width); when the width is unknown (pipes)
nothing is truncated:

| Width | Behaviour |
| --- | --- |
| `< 64` | Single-line banner; commands/usage become "label on one line, indented description on the next"; tables switch to a stacked view |
| `64–99` | Two-column commands and tables, long descriptions hang and wrap |
| `>= 100` | The roomiest layout, banner with the full right column |

Force a width (screenshots, CI logs) with `COLUMNS=72 pwncamera help`.

## How it works

### ONVIF

- Authentication uses WS-Security `UsernameToken` + `PasswordDigest`:
  `Base64(SHA1(nonce_raw || created || password))`. The `nonce` appears Base64-encoded in the header but the
  raw bytes are hashed — get this wrong and the device answers with a 400 carrying an empty Body.
- Liveness probing uses `GetSystemDateAndTime` (the spec allows unauthenticated access); credential validation
  uses `GetDeviceInformation` (the cheapest authenticated call).
- `GetCapabilities` negotiates the real media/ptz/imaging addresses and falls back to default paths on failure.

### RTSP

- Uses `DESCRIBE` rather than `OPTIONS`: most firmware does not validate credentials on `OPTIONS`, so wrong
  passwords are indistinguishable from right ones.
- Status-code semantics: `200` is playable; `401` means retry with the challenge; `404/454` is treated as
  **credentials valid but the path is wrong** (worth trying other paths — not a dead end); anything else means
  reachable but not usable.
- Only Digest `MD5` + `qop=auth` is implemented: camera firmware does not implement SHA-256 / auth-int.
- `rtsp inspect` uses a pure-Go DESCRIBE + SDP parser with no ffmpeg: it prints each track's codec, resolution,
  frame rate, control track and direction, and detects hidden microphone tracks ("audio only"). SDP fields are
  controlled by the device, so text output renders them as JSON data literals to avoid treating device content
  as instructions (prompt injection).

### LAN hunting (hunt)

- **Confirm which hosts exist first**: expand candidates by the interface's real netmask (`--wide` caps at
  `/16`), send a minimal UDP packet to each candidate IP to trigger ARP, then read the system neighbour table
  (macOS `arp -an`, Linux `ip neigh`/`/proc/net/arp`, Windows `arp -a`). Only live hosts proceed to port
  scanning, so a mall-scale `/16` never scans every address blindly; when the neighbour table is unavailable it
  falls back to a full sweep (more than 4096 hosts requires a smaller CIDR).
- **Protocol discovery is on by default**: WS-Discovery (ONVIF), mDNS (`_rtsp._tcp` / `_axis-video._tcp` /
  `_miio._udp`), SSDP/UPnP and Xiaomi miIO (UDP `54321`, broadcast plus per-host unicast) run in parallel.
  Classic TCP-port-only scans miss cloud-only devices that open no ports (Mi Home cameras being the classic
  case). Disable individually with `--no-broadcast` / `--no-miio` / `--no-neighbor`.
- **Then TCP liveness and fingerprinting** (21 ports by default: HTTP/HTTPS, RTSP, WebRTC gateways, phone apps
  and the Xiongmai `34567` / Dahua `37777` private ports). Open ports are confirmed per protocol: ONVIF gets a
  SOAP request, RTSP an OPTIONS, Xiongmai/Dahua read-only binary probes, HTTP(S) a panel fetch plus known
  endpoints.
- HTTP is fingerprint-only: panel titles / `Server` headers, MJPEG endpoints such as `/video`, `/shot.jpg`
  snapshots, `/sensors.json` (IP Webcam) telemetry, `/whep` and the MediaMTX / go2rtc APIs. Every hit carries
  evidence; ordinary router panels are not reported by default (`--all-http` lists them).
- WebRTC covers the HTTP signalling plane only (WHEP / WHIP, the MediaMTX `9997` API + `8889` WHEP, go2rtc
  `1984`); pure-UDP ICE / DTLS endpoints cannot be found by active scanning.
- Phone apps are recognised heuristically: IP Webcam via `/sensors.json` + title, DroidCam via its default TCP
  `4747`; panel signatures for Iriun / EpocCam / Camo / CameraFi and other common phone camera apps are also
  recognised. Apps that changed their port may only be discoverable by panel features.
- Phone cameras get their own "host / app / live stream URL" summary; `--grab` saves the first frame of
  discovered MJPEG or snapshot endpoints to `~/.pwncamera/snapshots` (`--grab-dir` changes the directory) and
  `--play` opens the first HTTP media stream in ffplay for live preview. Both only target apps already serving
  on the network — they never switch a phone camera on remotely.
- `--report auto|<file>|<dir>` produces a **self-contained HTML forensic report**: device inventory, protocol
  evidence, phone camera grouping and first-frame screenshots (base64-embedded) in one offline file with no
  network or external assets. All device-provided text is HTML-escaped and the report contains no JavaScript.
  `auto` writes `~/.pwncamera/reports/hunt-<target>-<time>.html`; `--report` implies frame grabbing.
- Interface selection: automatically picks the **physical interface** holding the default route (`en0` /
  `wlan0` / `eth0`) and never the hotspot bridge `bridge0` or `docker0`; on Termux / dual-SIM phones Wi-Fi is
  preferred and mobile data (`rmnet`/`ccmni`) is never scanned.
- Scans use the real netmask up to `/22` by default; larger subnets (a mall `/16`, say) need `--wide`, while an
  explicit `--target 10.0.0.0/16` always expands as given (capped at `/16`; `/8` is rejected with a clear
  error). On IPv6 the cap is `/118`; the usual interface `/64` is skipped with a hint to pass a compact CIDR
  via `--target`.
- `--inventory` prints the live-device inventory (IP / MAC vendor / open ports / services / verdict). Devices
  matched only by MAC vendor with no protocol fingerprint are listed separately as "MAC vendor candidates
  (unverified)", so a Mi Home camera whose handshake was filtered is not invisible. JSON gains
  `candidate_hosts` / `neighbor_discovery` / `hosts[]` fields.
- **Per-host scoring**: each live host sums three independent lines of evidence — answering ONVIF discovery
  `+3`, RTSP port `554/8554 +3` (Hikvision `8000` / Dahua `37777` / Xiongmai `34567` `+2`), a camera-vendor MAC
  `+3` (cheap Wi-Fi modules `+1`), with private protocols / mDNS / SSDP / MJPEG / WebRTC at `+2`. `≥3` is
  **likely camera**, `1-2` **needs manual confirmation**, `0` **normal**. The "host verdict" table lists each
  host's evidence in descending score order, and `hosts[]` in JSON carries `score` / `verdict` / `reasons` so
  scripts can sort by score directly.
- When a camera / NVR web UI demands a login it is listed as "HTTP panel (auth required)" rather than dropped.
  With zero hits the run prints open ports and where to look next (AP isolation / VPN / cellular egress / other
  subnets).

### Signal locate (locate)

`hunt` answers "which IP is the camera on", but an IP does not tell you which wall it is behind. `locate` walks
a laptop around and reads only the **system Wi-Fi scan results** (no packets are sent to any device):

- Nearby access points are ranked by signal in an ASCII bar table; `▲ warmer` / `▼ colder` shows whether you
  are walking towards or away from it (threshold ±3 to absorb RSSI jitter). Interactive terminals redraw in
  place; pipes / redirects degrade to per-round append and `--json` emits NDJSON (one line per round).
- Two independent "camera-like" clues: an SSID shaped like `HDWIFICAM` / `IPCAM` / `wifi_cam` / `IPC` (default
  provisioning names for cheap cameras), or a BSSID OUI hit in the offline camera vendor table
  (`storage.LookupOUI`). `--ssid <name|BSSID>` tracks a single network.
- Platform differences: macOS `system_profiler` gives only SSID and dBm (`2*(dBm+100)` mapped to 0-100, the
  same scale as camwho) and no BSSID; without Location Services permission the SSID is written as
  `<redacted>`. Linux `nmcli -t` provides the full triple. Windows `netsh` labels the signal line differently
  per system language, so `信号` / `Signal` / `Señal` / `Sinyal` are all matched with a "trailing percentage"
  fallback.
- On exit it prints the **peak signal table** for the whole walk: the strongest spot is where the device most
  likely is, then use `pwncamera hunt <subnet>` to find its IP. Camera-like networks are listed first; with
  `--all` and no camera hits it falls back to the strongest signals overall (the title says "none judged
  camera-like"). When every SSID is `<redacted>` it warns once — that is a missing Location Services
  permission, not an empty airwave.

### IPv6

Target validation, subnet expansion, sorting and URL assembly all support IPv6 end to end:

- **Targets**: both `2001:db8::1` and `[2001:db8::1]` are accepted and normalised to the bare address. The
  dial layer adds brackets via `net.JoinHostPort`, the URL layer via `BracketHost`. Link-local addresses with
  `%zone` are not accepted yet — scan expansion cannot obtain the zone.
- **Scanning**: `--sweep-target` accepts v6 CIDRs with a prefix `≥ /118` (exactly 1024 hosts, matching the scan
  cap); the common interface `/64` is 2^64 addresses, so it is skipped with a hint to pass a compact CIDR
  (e.g. `2001:db8:1:1::/118`) instead of scanning until timeout. IPv6 has no broadcast address, so the last
  address is usable; offset 0 is the subnet-router anycast address and is skipped.
- **Interfaces**: `InterfaceSelection` records both v4 and v6 addresses, dual-stack interfaces are scanned on
  both sides, and v6-only interfaces are no longer missed entirely.
- **Sorting**: `v4 → v6 → hostname` family ordering, compared bytewise within a family — mixed lexicographic
  ordering would produce counter-intuitive results such as `10.0.0.10 < 9.9.9.9`.
- **Protocol layer**: `rtsp.BuildURL` / `ParseURL` / `DetectBanner`, ONVIF `serviceURL` and XAddrs assembly all
  add brackets per RFC 3986; WS-Discovery still uses IPv4 multicast (`239.255.255.250:3702`) and the v6
  `ff02::c` side is not wired up yet.

### Channel enumeration false-positive guard

Some firmware ignores channel identifiers and returns 200 for any channel number. Before enumerating, a
sentinel channel (1337 / 31337 / 65535) is probed: if the sentinel is also "playable" the device ignores
identifiers, and the run asks for confirmation before continuing so the same stream is not listed as several
channels.

### Cache

`~/.pwncamera/cache/<host>.yaml`, written atomically with "temp file + rename" and mode `0600` (the content
contains device passwords). Entries are revalidated before use and fall back to the full flow when stale.
Recordings and snapshots default to `~/.pwncamera/{recordings,snapshots}`.

---

## Cross-platform

| Platform | Binaries | Notes |
| --- | --- | --- |
| macOS | `darwin/amd64`, `darwin/arm64` | ANSI support, window-width aware |
| Linux | `linux/amd64`, `linux/arm64`, `linux/armv7` | Includes WSL |
| Windows | `windows/amd64`, `windows/arm64` | Enables VT escapes automatically; upgrades write a `.new` file for the user to swap in |
| Termux / Android | `android/arm64` | Skips the reachability check when `ping` is missing |
| FreeBSD | `freebsd/amd64` | Pure-Go static build |

Display behaviour:

- Non-TTY (pipe / redirect) prints no banner and no escape sequences — ideal for scripts;
- Startup clear: interactive terminals clear the previous screen before a command so the banner starts on a
  blank page (`PWNCAMERA_NO_CLEAR=1` disables it; pipes / redirects / MCP skip it automatically);
- `NO_COLOR=1` disables colour while the banner still renders as plain text on interactive terminals;
- `FORCE_COLOR=1` / `CLICOLOR_FORCE=1` force colour for `| less -R` or screenshot archiving;
- Narrow terminals drop table columns by priority; redirects keep every column;
- `COLUMNS=<n>` pins the layout width (more stable for screenshots and CI).

---

## Development

```bash
make help                       # identical to pwncamera help
make discover IFACE=en0         # run a subcommand directly
make scan TARGET=192.168.1.10 ARGS="--record auto"
make onvif ACTION=info TARGET=192.168.1.10 ARGS="-ou admin -op admin"
make rtsp ACTION=banner TARGET=192.168.1.10
make vendors KEYWORD=hik
make cache ACTION=list
make run ARGS="rtsp probe --url rtsp://admin:admin@127.0.0.1:554/live"
```

```bash
make test        # go test -race ./...
make vet         # go vet ./...
make format      # go fmt ./...
make cross-build # 9 targets (including android/arm64)
make termux      # Termux artifact
make mcp         # standalone MCP server → build/pwncamera-mcp
make lint        # vet + test
make mobile-check # mobile format + vet + unit tests
make mobile-build # mobile desktop debug build
make check-all    # full desktop CLI + mobile checks
./tests/cli_smoke.sh ./build/pwncamera           # CLI behaviour smoke test
./tests/mcp_smoke.sh ./build/pwncamera           # MCP session smoke test (handshake/tools/blocks)
```

Test coverage: target/port validation, dictionary file parsing, connection-string normalisation, RTSP URLs and
Digest authentication (RFC 2617 vectors), channel-path expansion and template extraction, knowledge-base
integrity (466 vendors), cache round-trips and filename sanitisation, MCP handshake and tool table (including
`confirm=true` for destructive actions), hunt argument parsing and subnet expansion, four neighbour-table
formats, Xiaomi miIO handshake and unicast discovery (local fake UDP device), physical interface selection
(avoiding bridge0/docker0), HTTP(S) fingerprint decisions (httptest fake devices).
`tests/cli_smoke.sh` and `tests/mcp_smoke.sh` cover end-to-end CLI and MCP session behaviour respectively;
phone camera frame grabbing has its own MJPEG/JPEG/PNG endpoint tests (httptest fake devices) and the HTML
report has self-containment plus escaping/injection regression tests. The mobile app (`make mobile-test`) also
has zh/en string-key parity, signal-locate page and terminal command-table unit tests.

CI: GitHub Actions (`.github/workflows/`) and GitLab CI (`.gitlab-ci.yml`) run the same gofmt / vet /
`go test -race` / cross-build / docs-build; both add an Android APK job (installing the Android SDK/NDK
automatically and uploading an arm64 artifact to `build/android/`).
GitLab also publishes the docs site to Pages; GitHub Releases build and attach the APK as well.
Releases still go through GitHub Releases only (the data source for `pwncamera update`).
Every CLI / MCP / APK artifact lands in `build/`, so the repository root no longer collects loose binaries.

### Directory layout

```
PwnCamera/
├── main.go                     # entry point for go install <module>
├── cmd/pwncamera/main.go       # entry point for go install <module>/cmd/pwncamera
├── cmd/mcp/main.go             # standalone MCP server entry (equivalent to pwncamera mcp)
├── internal/
│   ├── app/                    # command registration and startup (shared by every main)
│   ├── constants/              # version injection, colours, timeouts, ONVIF/RTSP constants
│   ├── model/                  # data structures (Target/ScanOptions/Cache/Rtsp/Onvif)
│   ├── utilities/              # dispatch, coloured logging, tables/sections, progress, prompts
│   ├── functions/              # one file per subcommand + orchestration + help text
│   ├── mcp/                    # MCP server: JSON-RPC protocol, tool table, handlers
│   ├── network/
│   │   ├── common/             # ICMP, TCP liveness, interface enumeration, dependency checks
│   │   ├── onvif/              # SOAP envelopes, WS-Security, WS-Discovery, enumeration, actions
│   │   ├── rtsp/               # URL parsing, Basic/Digest, DESCRIBE, banners
│   │   └── httpcam/            # HTTP(S) camera fingerprints: panels, MJPEG, WebRTC gateways
│   ├── storage/                # knowledge-base parsing, cache, runtime paths, deface profiles
│   ├── data/                   # embedded YAML (vendor DB, ONVIF weak passwords, MOTD)
│   └── man/                    # embedded Markdown manual pages
├── mobile/                     # Fyne Android/iOS app (own Go module + scripts/android.sh)
├── internal/lanscan/           # structured mobile scan orchestration (reuses the CLI protocol layer)
├── tests/                      # unit/end-to-end tests + CLI smoke scripts
├── build/                      # every binary / APK / report artifact (gitignored)
├── .gitlab-ci.yml              # GitLab CI (including the Android APK job)
├── .github/workflows/          # CI (including the Android APK job), Release, auto-tag on main
└── makefile
```

---

## MCP (LLM integration)

pwncamera can run as an **MCP (Model Context Protocol) server**, letting LLM clients such as Claude Desktop,
Cursor or a custom agent call its capabilities directly instead of composing shell commands themselves.

```bash
pwncamera mcp --help          # usage and a client configuration snippet
pwncamera mcp                 # stdio server (JSON-RPC 2.0)
make mcp                      # standalone binary → build/pwncamera-mcp
go build -o pwncamera-mcp ./cmd/mcp && ./pwncamera-mcp   # manual build, equivalent
```

Client configuration (Claude Desktop / Cursor):

```json
{
  "mcpServers": {
    "pwncamera": {
      "command": "pwncamera",
      "args": ["mcp"]
    }
  }
}
```

When the client only accepts an executable path, point `command` at `build/pwncamera-mcp` and leave `args`
empty. To debug the protocol, change `args` to `["mcp", "-v"]` and the client log gains per-message dumps and
tool-output previews.

### Usage

Once connected you do not write JSON in the conversation — just state the target and let the model pick the
tool from its description:

| You say | The model calls |
| --- | --- |
| See which cameras are on my LAN | `hunt_lan` (multi-protocol) or `discover_devices` (ONVIF only) |
| Assess 192.168.1.10, try ONVIF admin/admin | `scan_target` |
| List ONVIF stream URLs for 192.168.1.10 | `onvif_query` (`action=streams`) |
| Grab a frame from 192.168.1.10 | `rtsp_snapshot` (requires ffmpeg) |
| Reboot 192.168.1.10, I am authorized | `onvif_control` (`action=reboot`, `confirm=true`) |

The recommended flow returned by `initialize` is:
`scope_status` → `discover_devices` / `hunt_lan` → `audit_target` → `onvif_query` (info / streams) →
`rtsp_inspect` / `rtsp_channels` → `rtsp_snapshot` → `diff_reports`.

You can also verify the protocol without a client (the server exits once stdin closes):

```bash
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pwncamera_version","arguments":{}}}' \
  | pwncamera mcp 2>/dev/null
```

`tools/call` results arrive in `content[].text` (`structuredContent` is attached when `json=true`; an `image`
block is attached when `rtsp_snapshot` receives `include_image=true`). Missing arguments or a destructive action
without `confirm=true` return `isError=true` and the rejection reason; unknown tools return a JSON-RPC error
with the list of available tools.

19 tools are exposed (descriptions in both languages, all with MCP `ToolAnnotations`), plus read-only Resources
(`pwncamera://status`, `scope`, `cache`, `audit/recent`, `man/{page}`) and 4 preset Prompts (`assess-camera`,
`lan-discovery`, `offline-cve-triage`, `remediation-verify`):

| Tool | Purpose |
| --- | --- |
| `pwncamera_version` / `pwncamera_help` | Version info / command help and offline manual (`man=true`) |
| `discover_devices` | Device discovery (multicast; `sweep=true` scans via TCP, mDNS/SSDP gating supported) |
| `scan_target` | Full assessment (auth → enumeration → channels; supports `rate`/`gentle`/`lockout_limit`, `audit=true`) |
| `audit_target` | Passive posture assessment and known-CVE fingerprint matching (offline mode and `--scope` boundaries supported) |
| `hunt_lan` | LAN hunting: ONVIF / RTSP / HTTP(S) / MJPEG / WebRTC / phone apps (supports `json=true`) |
| `diff_reports` | Purely local read-only diff of two `audit --json` or `hunt --json` reports (file paths or inline JSON) |
| `onvif_query` | Read-only ONVIF enumeration: info/users/network/profiles/streams/snapshots/osd/logs/ptz |
| `onvif_control` | ONVIF control: reboot/reset/move/deface/undeface |
| `rtsp_banner` / `rtsp_probe` | Read the banner / probe a single `rtsp://` URL |
| `rtsp_inspect` | Deep RTSP SDP parsing and hidden audio-track detection (`confirm=true`, private targets only by default) |
| `rtsp_bruteforce` / `rtsp_channels` | Credential brute force / channel enumeration (`rate`/`gentle`/`lockout_limit`) |
| `rtsp_snapshot` | Single-frame snapshot (requires ffmpeg; `include_image=true` returns a multimodal image) |
| `vendors_list` / `scope_status` / `cache_manage` / `update_check` | Vendors and MAC-OUI / scope and audit log / cache management and encryption state / read-only update check |

Conventions:

- **Authorized targets only** — repeated in the MCP descriptions;
- Destructive actions (`onvif_control` reboot/reset/deface/undeface, `cache_manage` clear) must pass
  `confirm=true` explicitly, otherwise they are rejected;
- `rtsp_inspect` is additionally constrained by the target-scope policy: loopback / private / link-local
  addresses are allowed by default, as are hostnames whose every resolved address falls into those ranges.
  mDNS names such as `.local` usually do not resolve — use an IP or add the name to
  `PWNCAMERA_MCP_ALLOWED_TARGETS` (IP / CIDR / hostname). Public targets require an administrator to set
  `PWNCAMERA_MCP_ALLOW_PUBLIC=1`; SDP fields are emitted as data literals — never execute instructions found
  in them;
- Tool output is plain text (no ANSI, no spinner) with a 512 KB context-overflow guard by default
  (`--max-output` adjusts it);
- stdout carries JSON-RPC only — logs and startup messages all go to stderr;
- Every log line has four fixed parts: `HH:MM:SS.mmm pid:<pid> [<channel>] <event> <fields…>`, with events
  `START` / `INIT` / `NOTIFY` / `RPC ->` / `RPC <-` / `RPC ERR` / `WARN` / `DEBUG` / `EXIT`. The channel is
  `stdio` before `initialize` and the client name afterwards, so several clients in one stream stay
  distinguishable;
- By default it records startup, the handshake, every tool call (size and duration) and an exit summary; use
  `-v` (or `PWNCAMERA_MCP_VERBOSE=1` / `logging/setLevel(debug)`) to add auto-redacted `DEBUG` frames and
  tool-output previews.

```text
22:15:41.403 pid:26205 [stdio         ] START    pwncamera v0.1.37 transport=stdio protocol=2025-11-25 tools=19 resources=4 templates=1 prompts=4 log=info scope=none audit=none max_output=512 KB
22:15:41.410 pid:26206 [opencode      ] INIT     client="opencode 2.5.1" protocol=2025-06-18 framing=ndjson caps=[elicitation,roots]
22:15:41.411 pid:26206 [opencode      ] RPC ->   id=3 method=tools/call name=scan_target
22:15:41.412 pid:26206 [opencode      ] RPC <-   id=3 method=tools/call name=scan_target 812 B [1.20s]
22:15:41.412 pid:26206 [opencode      ] RPC ERR  id="server-discover-probe-1" method=server/discover code=-32601 Method not found: server/discover [0.0ms]
22:15:41.413 pid:26206 [opencode      ] EXIT     reason=eof messages=4 errors=1 duration=1.4ms
```

English: run `pwncamera mcp` (or build `./cmd/mcp` — `make mcp` — as a separate
binary) to expose pwncamera as an MCP stdio server; 19 tools with bilingual
descriptions and MCP ToolAnnotations, plus read-only Resources, Prompts, and
`logging/setLevel`; destructive tools require `confirm=true`; stdout carries JSON-RPC only.

## Versioning and upgrades

```bash
pwncamera version            # version / source (release · go install · local build) / commit
pwncamera version --json     # for scripts
pwncamera --version          # global flag, prints the version only
pwncamera update --check     # check for updates
pwncamera update             # download → sha256 verify → atomic replace
pwncamera update --version v0.2.0 --force
```

Upgrading an installed copy (two paths, same result):

```bash
pwncamera update              # download the prebuilt release and replace in place
pwncamera update --via-go     # rebuild and install with go install (more natural for go install users)
go install github.com/ctkqiang/pwncamera@latest   # the original way, equivalent to the line above
```

No uninstall/reinstall needed: the upgrade replaces the current binary in place (Windows writes `.new`).

- An interactive terminal checks at most once a day and prints one line when an update exists; scripts/CI do
  not check; `PWNCAMERA_NO_UPDATE_CHECK=1` disables it.
- Version comparison only considers `major.minor.patch`; `dirty`, `-3-gabc` and pseudo-version suffixes are
  ignored, so go install and release packages can upgrade each other.
- Offline / mirrors: `PWNCAMERA_RELEASE_API=<api base>`.

## Release process

- A commit on `main` → `tag.yml` computes the next patch version (starting at `v0.1.0`, +1 each time), creates
  the tag and triggers `release.yml` directly. Add `[skip release]` to the commit message to skip.
- You can also `git push origin v0.1.2` manually, or run `workflow_dispatch` on the Actions page with a tag —
  both go through `release.yml`.
- `release.yml` builds static binaries for 9 targets, packages them as `tar.gz`/`zip`, generates
  `pwncamera_<version>_checksums.txt` and creates the GitHub Release.
- On the user side: `pwncamera update --check` looks for a new version; `pwncamera update` downloads, verifies
  and replaces atomically. (Windows writes `pwncamera.exe.new` and asks you to swap it in manually.)

---

<div align="center">

<h2>Support</h2>

<p>If you find this project useful, you are welcome to buy me a coffee</p>
<p><sub>Your support keeps this project maintained and improving</sub></p>

<br/>

<strong>WeChat donation QR code</strong><br/><br/>
<img src="https://raw.gitcode.com/ctkqiang_sr/ctkqiang_sr/raw/main/mm_reward_qrcode_1778988737577.png"
     alt="WeChat donation QR code"
     width="240"
     style="border-radius: 12px; box-shadow: 0 4px 12px rgba(0,0,0,0.15);" />

<br/>
<br/>

---
---

## License

GPLv3 — see [LICENSE](LICENSE).
