<div align="center">
  <img src="assets/icons/hicolor/256x256/apps/zapret-go.png" width="112" height="112" alt="Open padlock with a Wi-Fi signal">
  <h1>zapret-go</h1>
  <p>Manage zapret profiles and compare internet connectivity from your terminal.</p>
  <p><strong>Linux</strong> · Windows x64 preview · English / Russian · <a href="LICENSE.txt">MIT</a></p>
</div>

Pick from 24 Flowseal profiles, compare each one against a run with zapret stopped, and review the results by host and protocol. You choose which profile to keep. Running a comparison leaves your saved selection alone.

[Install](#installation) · [Keyboard controls](#usage) · [Read a report](#testing) · [Restore state](#recovery) · [Development](#development)

<a id="-installation"></a>
<a id="-requirements"></a>

## Installation

### Linux

Use a directory you control and run the installer as your regular user. You need [Go 1.26 or newer](https://go.dev/doc/install), a kernel with NFQUEUE support, and access to GitHub and Go modules.

<details>
<summary>Debian and Ubuntu packages</summary>

Install Go separately if your distribution ships an older version.

```bash
sudo apt update
sudo apt install git build-essential pkg-config libluajit-5.1-dev zlib1g-dev \
  libmnl-dev libnfnetlink-dev libnetfilter-queue-dev python3 util-linux \
  sudo curl iputils-ping nftables
```

</details>

<details>
<summary>Arch Linux and CachyOS packages</summary>

```bash
sudo pacman -S --needed base-devel git go luajit zlib libmnl libnfnetlink \
  libnetfilter_queue python util-linux sudo curl iputils nftables
```

</details>

<details>
<summary>Other Linux distributions</summary>

Install Bash, Git, Make, a C compiler, `pkg-config`, Python 3, `flock`, `sudo`, curl, iputils `ping`, and either nftables or iptables. The engine build needs development files for LuaJIT, zlib, libmnl, libnfnetlink, and libnetfilter_queue.

</details>

```bash
git clone https://github.com/3xiie/zapret-go.git
cd zapret-go
./install.sh
```

[The Linux installer](install.sh) builds the terminal interface and `nfqws2` in `bin/`, creates missing lists, and validates every profile. It leaves existing settings, personal lists, and firewall rules in place.

Look for this line before opening the interface:

```text
Ready. Run ./zapret.sh to open the terminal interface.
```

```bash
./zapret.sh
```

### Windows x64 preview

Use Windows 10 or 11 x64 with Git for Windows, [Go 1.26+ for amd64](https://go.dev/dl/), PowerShell 5.1+, `curl.exe`, and `ping.exe`. Open a regular PowerShell session:

```powershell
git clone https://github.com/3xiie/zapret-go.git
cd zapret-go
.\install.ps1
.\zapret.cmd
```

[The Windows installer](install.ps1) checks SHA-256 hashes for `winws2.exe`, `cygwin1.dll`, `WinDivert.dll`, and `WinDivert64.sys`, builds the interface, and checks profiles offline.

> [!IMPORTANT]
> Live WinDivert operation and recovery still need validation on Windows hardware. Live actions require an Administrator terminal. If Windows blocks the driver, stop and review the system logs. Keep Windows security protections enabled.

### First launch

Open **Overview** to see the state of this checkout. Press `F2` to switch between English and Russian, then `6` to open **Diagnostics**. You can validate the profiles before starting the engine.

| Task | Linux | Windows PowerShell |
| --- | --- | --- |
| Validate all profiles offline | `./zapret.sh check all` | `.\zapret.cmd check` |
| Inspect dependencies and privileges | `./zapret.sh diag` | `.\zapret.cmd diag` |
| Check the local process | `./zapret.sh status` | `.\zapret.cmd status` |

### Updating an existing checkout

Stop the local engine and close the interface. If a test was interrupted, [restore its previous state](#recovery) first. Run `git pull --ff-only`, then rerun the installer for your platform. A separate [systemd installation](#linux-boot-startup) keeps its own copy of the files.

<a id="-features"></a>
<a id="-usage"></a>

## Usage

Use `Tab` and `Shift+Tab` to switch sections, the arrow keys to move, `Enter` to select, and `Esc` to go back. Press `q` to close the interface. **Closing the interface leaves the engine running.**

| Key | Section | What you can do |
| --- | --- | --- |
| `1` | Overview | Start, stop, or restart the engine. Restore state after an interrupted test. |
| `2` | Strategies | Choose the profile for the next start. |
| `3` | Testing | Select profiles, a test mode, and a baseline. |
| `4` | History | Press `Enter` to open a saved report, including older Python reports. |
| `5` | Settings | Change a value with `←` or `→` and save with `s`. |
| `6` | Diagnostics | Check the system, validate profiles, or review list updates. |
| `7` | Lists | Search with `/`, add with `a`, edit with `e`, or delete with `d`. |

English is the default. Choose the language before a comparison to set the report language. Existing reports keep their original text.

> [!WARNING]
> Live actions run privileged code from this directory and can interrupt connections. Review the scripts, profiles, and Lua files before granting access. Only trusted users should have write access. Stop other zapret instances before starting a comparison.

<a id="-testing"></a>

## Testing

In **Testing**, press `Space` to toggle a profile, `a` to select or clear all, or `/` to enter a range such as `1,3-5,8`. Press `F5` to review the selection before confirming. During a run, `Esc` cancels the test and starts restoring the previous state.

| Mode | What the report measures |
| --- | --- |
| HTTP | HTTP/1.1, TLS 1.2, TLS 1.3, and ping against the [target list](scripts/targets.txt). |
| DPI | TCP transfers using a 64 KiB random upload per host and protocol. The targets come from [Hyperion](https://github.com/hyperion-cs/dpi-checkers). |
| Both | The HTTP round runs first. Up to ten of the highest-ranked profiles advance to the DPI round. |

### Reading the results

**Compare without zapret** is on by default. The baseline stops this checkout's engine. Other network software stays active. Open **History** to compare the totals and inspect individual hosts.

- **Δ vs baseline** counts additional successful requests. For example, 11 successes against a baseline of 8 gives `+3`.
- **Ranking** uses the number of successful HTTP/TLS requests. Ping breaks ties. Profiles that failed to start or exited early appear last.
- **HTTP 403 or 404** counts as a response. The server replied, even if it denied access or could not find the page. These checks cannot confirm video playback or voice calls.
- **`LIKELY_BLOCKED`** means the upload timed out without receiving data. The timeout alone cannot establish the cause.

<a id="-configuration"></a>

## Configuration

The interface reads [the defaults](config.default.env) and saves local settings in `config.env`. Restart the engine to apply a new profile or filter setting.

| Setting | Default | Purpose |
| --- | --- | --- |
| `STRATEGY` | `general` | Profile name without `.conf` |
| `GAME_FILTER_MODE` | `disabled` | Extra traffic filters for TCP, UDP, or both |
| `GAME_FILTER_TCP_RANGE`, `GAME_FILTER_UDP_RANGE` | `1024-65535` | Port ranges for those filters |
| `IPSET_MODE` | `loaded` | How the engine uses the local IP list |
| `YOUTUBE_WS_MODE` | `disabled` | YouTube WebSocket handling |
| `FWTYPE` | `auto` | Linux firewall backend, preferring nftables over iptables |
| `QNUM` | `200` | Linux NFQUEUE number |
| `NFQWS2_BIN` | Empty | Optional Linux engine path |
| `DEBUG_LOG` | `0` | Engine debug logging |

### Linux hosts file

**Download hosts for review** saves a copy under `.state/`. **HOSTS: Check services** checks addresses and shows a report. Both actions leave `/etc/hosts` unchanged.

Pressing `s` in the check report requests `sudo` to save verified entries to `/etc/hosts`. Manual aliases take precedence. These entries persist after the engine stops. Use **HOSTS: Remove zapret-go entries (sudo)** to remove the records tagged `# zapret-go:dns`.

<a id="-data"></a>

## Data

Git ignores these files in each checkout. Back up your settings and personal lists before replacing the directory.

| Path | Contents |
| --- | --- |
| `config.env`, `.language` | Local settings and the interface language |
| `lists/*-user.txt` | Personal domains and exclusions. Enter domain names in ASCII or Punycode. |
| `lists/ipset-all.txt` | Working copy of the seed IP list. An IPSet update replaces it. |
| `test results/` | Timestamped text reports with rankings and per-host results |
| `.state/` | Process identity, active settings, logs, and recovery markers |

<a id="-recovery"></a>

## Recovery

Keep `.state/` intact after an interrupted test. From the same checkout, choose **Overview → Restore state** or use the command for your platform:

| Linux | Windows PowerShell as Administrator |
| --- | --- |
| `sudo ./zapret.sh recover` | `.\zapret.cmd recover` |

The project lock covers one checkout. If the interface shows a stopped engine but network behavior has changed, check for another copy, a system service, or saved [hosts entries](#linux-hosts-file).

### Linux boot startup

On a systemd host, `./zapret.sh autostart` uses `sudo` to copy the runtime, current configuration, lists, and profiles into a root-owned snapshot at `/opt/zapret-linux`. It enables `zapret-linux.service` for the next boot and leaves the current process alone. The installer refuses to overwrite an existing installation.

The terminal interface tracks only its own checkout. Edits here do not update the snapshot.

| Task | Command |
| --- | --- |
| Check the service after reboot | `systemctl status zapret-linux` |
| Stop it before local tests | `sudo systemctl stop zapret-linux` |
| Stop it and disable future boot startup | `sudo systemctl disable --now zapret-linux` |

<a id="-how-it-works"></a>
<a id="-project-structure"></a>

## How it works

The [Go interface](tui/) shares the profile selector, list editor, test runner, and report viewer across platforms. The operating system determines how it controls the engine:

- **Linux:** [zapret.sh](zapret.sh) delegates to the [Bash controller](scripts/daemon.sh). [Firewall rules](scripts/firewall.sh) send matching outbound traffic to `nfqws2` through NFQUEUE.
- **Windows:** [zapret.cmd](zapret.cmd) launches the Go controller, which starts `winws2.exe` with WinDivert. It does not register a startup service.

<a id="-development"></a>

## Development

From the repository root, use the Go version specified in [tui/go.mod](tui/go.mod):

```bash
go -C tui test -race ./...
go -C tui vet ./...
go -C tui build -o ../bin/zapret-tui .
```

The Go tests use a local HTTPS server and a simulated controller. The [Windows workflow](.github/workflows/windows.yml) also checks the installer, preservation of a personal list, and offline validation from outside the project root. These checks do not exercise live firewall rules or the Windows driver.

The [profiles](profiles/) adapt work by [Flowseal](https://github.com/Flowseal/zapret-discord-youtube/tree/88eb5d4a216c6d68ca3acd23a331038b52d3b889). The Linux installer builds [zapret2 by bol-van](https://github.com/bol-van/zapret2/tree/83e0350d7552bffa07f9feb0c06ced6222868a95). See the [MIT license](LICENSE.txt) and [third-party notices](THIRD_PARTY_NOTICES.txt) for attribution and redistribution terms.
