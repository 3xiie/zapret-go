<div align="center">

# 🧭 zapret-go

**Manage 24 Flowseal profiles on Linux, compare them with your usual connection, and review results in a Go terminal interface.**

![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-007D9C?style=for-the-badge&logo=go&logoColor=white)
![Bubble Tea v2](https://img.shields.io/badge/Bubble_Tea-v2-8441AF?style=for-the-badge)
![Linux](https://img.shields.io/badge/Linux-20232A?style=for-the-badge&logo=linux&logoColor=FCC624)
![Netfilter](https://img.shields.io/badge/Netfilter-NFQUEUE-147D73?style=for-the-badge)

[Features](#-features) · [Installation](#-installation) · [Usage](#-usage) · [Testing](#-testing) · [Recovery](#-recovery)

</div>

---

## 📑 Table of Contents

- [Features](#-features) · [How it works](#-how-it-works)
- [Requirements](#-requirements) · [Installation](#-installation)
- [Usage](#-usage) · [Testing](#-testing)
- [Configuration](#-configuration) · [Data](#-data)
- [Recovery](#-recovery) · [Development](#-development) · [Project structure](#-project-structure)

## ✨ Features

| Feature | What you can do |
|---|---|
| Profile manager | Select a profile, change filters and check the generated arguments before starting. |
| Comparison tests | Measure HTTP/1.1, TLS 1.2, TLS 1.3 and ping, or run the TCP transfer test. Compare results against a baseline with this instance stopped. |
| List editor | Search, add, edit and remove personal domains and IP exclusions with format and duplicate checks. |
| History | Open text reports, including reports from the earlier Python runner. |
| Recovery | Restore the previous service state after an interrupted test. A directory lock prevents conflicting operations in the same checkout. |

> [!IMPORTANT]
> **Linux is the only supported platform today.** The interface supports English and Russian. Native Windows support is planned. This checkout requires Linux Netfilter, Bash and `/proc`; it does not ship a Windows backend. See [Flowseal's original Windows project](https://github.com/Flowseal/zapret-discord-youtube) for Windows.

## 🔄 How it works

1. The Go interface reads the configuration and lists the profiles adapted from [Flowseal](https://github.com/Flowseal/zapret-discord-youtube/tree/88eb5d4a216c6d68ca3acd23a331038b52d3b889).
2. The controller expands the selected profile and checks its arguments with [nfqws2](https://github.com/bol-van/zapret2/tree/83e0350d7552bffa07f9feb0c06ced6222868a95).
3. On start, the controller installs rules for **locally generated outbound traffic**. The engine reads packets from NFQUEUE. Stopping the instance removes its rules.

```mermaid
flowchart LR
    UI[Go TUI] --> CLI[zapret.sh]
    CLI --> Controller[Bash controller]
    Controller --> FW[nftables or iptables]
    Controller --> Engine[nfqws2]
    FW --> Q[NFQUEUE] --> Engine
    UI --> Tests[Go test runner] --> Reports[Local reports]
```

## 📦 Requirements

- Linux with NFQUEUE support, nftables or iptables, Bash, Python 3, `flock`, `sudo`, curl and iputils `ping`.
- Git, Go **1.26+**, Make, a C compiler and `pkg-config`. Development libraries: LuaJIT, zlib, libmnl, libnfnetlink and libnetfilter_queue.
- Network access to GitHub and Go modules. This repository is private: accept your invitation and authenticate Git for GitHub first.

**Debian / Ubuntu** — install [Go](https://go.dev/doc/install) separately if your distribution ships an older version:

```bash
sudo apt update
sudo apt install git build-essential pkg-config libluajit-5.1-dev zlib1g-dev libmnl-dev libnfnetlink-dev libnetfilter-queue-dev python3 util-linux sudo curl iputils-ping nftables
```

**Arch Linux / CachyOS** — dependencies from the official repositories:

```bash
sudo pacman -S --needed base-devel git go luajit zlib libmnl libnfnetlink libnetfilter_queue python util-linux sudo curl iputils nftables
```

## 🚀 Installation

Run as your regular user in a directory you control:

```bash
git clone https://github.com/3xiie/zapret-go.git && cd zapret-go && ./install.sh
```

The installer builds the TUI and a pinned revision of `nfqws2` inside the checkout, initializes missing lists and checks every profile. It preserves existing user lists and `config.env`. It does not start a service, install system packages or change firewall rules.

```bash
./zapret.sh
```

To update, stop this instance first if it is running, then rebuild from the checkout:

```bash
git pull --ff-only && ./install.sh
```

## 🧭 Usage

**English is the default.** Press `F2` or open `5` → **Settings → Language** and use `←` / `→` or `Enter` to toggle English and Russian. The interface updates immediately and saves the choice in `.language` in this checkout, independently of `config.env`. Switch before starting a test to choose the language of its report. Existing reports retain their original text.

Use `Tab` / `Shift+Tab` to switch sections, `↑` / `↓` to navigate, `Enter` to select, `Esc` to go back and `q` to quit. Mouse clicks and scrolling are supported. The sidebar collapses below 76 columns; the minimum size is 38×14.

| Key | Section | Main action |
|---|---|---|
| `1` | Overview | Check status, start, stop or restart the engine. |
| `2` | Strategies | Save the profile for the next start. |
| `3` | Testing | Select profiles and run comparisons. |
| `4` | History | Open a report with `Enter`. |
| `5` | Settings | Change values with `←` / `→`, save with `s`. |
| `6` | Diagnostics | Check the system, update IPs or download a hosts file for review. |
| `7` | Lists | Add (`a`), edit (`e`), delete (`d`) or search (`/`). |

```bash
./zapret.sh status
./zapret.sh diag
./zapret.sh check all       # validate arguments without changing rules
sudo ./zapret.sh start
sudo ./zapret.sh firewall status
sudo ./zapret.sh restart
sudo ./zapret.sh stop
```

> [!WARNING]
> Start, stop and recovery execute privileged code from this checkout. Review the scripts, profiles and Lua files before granting sudo access. Keep the directory writable only by trusted users. Closing the TUI leaves a running service active.

## 🧪 Testing

```bash
./zapret.sh test
```

Choose a mode, use `Space` to toggle profiles, `a` to select or clear all, or `/` to enter a range such as `1,3-5,8`. Press `F5` to review the confirmation screen. Tests temporarily change network rules and may interrupt connections. `Esc` cancels and begins restoration.

| Mode | Measurement |
|---|---|
| Standard | HTTPS HEAD requests and ping against `scripts/targets.txt`. Any received HTTP response, including 403 or 404, counts as connectivity. |
| DPI | A 64 KiB random POST per protocol and host from the [Hyperion suite](https://github.com/hyperion-cs/dpi-checkers). `MONITOR_HOST` selects a single hostname. IPSet temporarily switches to `any`. |

**Compare without zapret** is enabled by default. It stops this instance for a control run; other network software stays active. `Δ` is the change in successful HTTP/TLS requests compared with that run. Ping breaks ties. The highest-ranked profile is not applied automatically.

> [!NOTE]
> A successful request does not verify video playback or voice calls. `LIKELY_BLOCKED` means the upload timed out without receiving data; it does not establish the cause.

## ⚙️ Configuration

`config.default.env` supplies the defaults. Saving in the TUI creates `config.env`. Changes take effect on the next start or restart.

| Key | Default | Options or purpose |
|---|---|---|
| `STRATEGY` | `general` | Profile filename without `.conf` |
| `GAME_FILTER_MODE` | `disabled` | `disabled`, `tcp`, `udp`, `all` |
| `GAME_FILTER_TCP_RANGE`, `GAME_FILTER_UDP_RANGE` | `1024-65535` | Extra port ranges when enabled |
| `IPSET_MODE` | `loaded` | `loaded` uses the local list; `none` uses a placeholder; `any` removes the IP restriction |
| `YOUTUBE_WS_MODE` | `disabled` | `disabled`, `ws-fake`, `ws-disorder`, `ws-disorder2` |
| `FWTYPE` | `auto` | Prefer `nftables`, fall back to `iptables` |
| `QNUM` | `200` | Choose an unused NFQUEUE number |
| `NFQWS2_BIN` | empty | Optional path to an existing engine |
| `DEBUG_LOG` | `0` | Set to `1` for engine debugging |

When conntrack accounting is disabled, all matching packets may enter the queue, increasing CPU usage. The controller leaves the kernel setting unchanged.

## 💾 Data

| Local path | Contents |
|---|---|
| `lists/*-user.txt` | Personal domains, exclusions and IP/CIDR entries. Use ASCII or Punycode for domain names. |
| `lists/ipset-all.txt` | Working IP list initialized from `lists/ipset-default.txt`. `./zapret.sh ipset` replaces it. |
| `.state/` | PID, active settings, recovery markers, runtime arguments and `nfqws2.out.log`. |
| `test results/` | Timestamped reports with per-host details and rankings. |

These files and `config.env` are excluded from Git. `./zapret.sh hosts` saves a file for review without modifying `/etc/hosts`.

## 🛟 Recovery

If a test was interrupted, choose **Overview → Restore state** or run:

```bash
sudo ./zapret.sh recover
```

Keep `.state/` until recovery finishes. The lock only covers one checkout. Avoid running multiple copies or a separate systemd instance at the same time. The optional unit in `.service/` expects a separately managed, root-owned installation at `/opt/zapret-linux`.

## 🛠️ Development

```bash
go -C tui test -race ./...
go -C tui vet ./...
go -C tui build -o ../bin/zapret-tui .
./zapret.sh check all
```

The tests use a local HTTPS server and a simulated controller. Checking profile arguments does not exercise live firewall rules.

## 📁 Project Structure

```text
zapret-go/
├── install.sh            # build in the checkout
├── zapret.sh             # CLI and TUI entry point
├── config.default.env    # defaults
├── tui/                  # Go UI, test runner and tests
├── scripts/              # daemon, firewall, updates and diagnostics
├── profiles/             # 24 converted Flowseal profiles
├── lists/                # domain lists and seed IP data
├── lua/                  # engine scripts
├── bin/                  # tracked profile assets and local builds
└── .service/             # optional systemd unit
```
