<div align="center">
  <img src="assets/icons/hicolor/128x128/apps/zapret-go.png" width="88" height="88" alt="Open padlock with a Wi-Fi signal">
  <h1>zapret-go</h1>
  <p>Compare 24 zapret profiles in your terminal and see which hosts respond on your network.</p>
  <p>
    <a href="#linux"><img alt="Linux: NFQUEUE" src="https://img.shields.io/badge/Linux-NFQUEUE-333?style=flat&logo=linux&logoColor=white"></a>
    <a href="tui/go.mod"><img alt="Go: 1.26+" src="https://img.shields.io/badge/Go-1.26%2B-007d9c?style=flat&logo=go&logoColor=white"></a>
  </p>
  <p><a href="#linux"><strong>Install on Linux</strong></a> · <a href="#windows-x64">Windows x64</a> · <a href="#testing">Compare profiles</a></p>
</div>

Start with two profiles and a baseline run with zapret stopped. The report shows which requests succeeded over HTTP/1.1, TLS 1.2 and TLS 1.3. You can inspect each host before choosing a profile. A comparison leaves your saved selection unchanged.

<a id="-installation"></a>
<a id="-requirements"></a>

## Installation

Install [v0.1.1](https://github.com/3xiie/zapret-go/releases/tag/v0.1.1) as a regular user in an empty folder. Choose the command for your system. You do not need Git, Go or a compiler.

### Linux

Use **Bash** on Linux x64 with glibc 2.38+ and NFQUEUE. Check the [runtime packages](#linux-runtime-packages) if a dependency is missing.

```bash
curl -q -fsSLO https://raw.githubusercontent.com/3xiie/zapret-go/v0.1.1/get-zapret.sh && bash ./get-zapret.sh
```

### Windows x64

Use **64-bit PowerShell 5.1 or later** on Windows 10 or 11 with `curl.exe` and `ping.exe`.

```powershell
curl.exe -q -fsSLO https://raw.githubusercontent.com/3xiie/zapret-go/v0.1.1/get-zapret.ps1; if ($LASTEXITCODE -eq 0) { .\get-zapret.ps1 }
```

### First launch

Both installers verify the archive with SHA-256 and check the profiles offline. They leave an existing `zapret-go` folder untouched. When you see `Ready.`, open the menu from the same folder:

- **Linux:** run `./zapret-go/zapret.sh`.
- **Windows x64:** double-click `zapret-go\zapret-go.bat` in Explorer or run `.\zapret-go\zapret.cmd` in PowerShell.

> [!IMPORTANT]
> Live actions require `sudo` on Linux or an Administrator terminal on Windows. Live WinDivert operation and recovery still need testing on Windows hardware. If Windows blocks the driver, review the system logs and keep security protections enabled.

Open the `zapret-go` directory before running the remaining commands. Press `F2` to switch between English and Russian. Open **Diagnostics** with `6` to check your setup before starting the engine. You can also run these checks from the project directory:

- **Linux:** `./zapret.sh check all`, `./zapret.sh diag`, `./zapret.sh status`
- **Windows:** `.\zapret.cmd check`, `.\zapret.cmd diag`, `.\zapret.cmd status`

### Linux runtime packages

**Linux x86-64** requires glibc 2.38 or later, NFQUEUE support, Bash, curl, tar, gzip, coreutils, awk, Python 3, `flock`, `ping`, nftables or iptables, LuaJIT, zlib, libmnl, libnfnetlink and libnetfilter_queue.

<details>
<summary>Ubuntu 24.04 or Debian 13 runtime packages</summary>

```bash
sudo apt update
sudo apt install curl python3 \
  util-linux iputils-ping nftables \
  libluajit-5.1-2 zlib1g libmnl0 \
  libnfnetlink0 libnetfilter-queue1
```

</details>

<details>
<summary>Arch Linux and CachyOS runtime packages</summary>

```bash
sudo pacman -S --needed curl python \
  util-linux iputils nftables luajit \
  zlib libmnl libnfnetlink \
  libnetfilter_queue
```

</details>

### Manual installation

- **Linux:** extract the [Linux x64 archive](https://github.com/3xiie/zapret-go/releases/download/v0.1.1/zapret-go-linux-x64.tar.gz) and run `./zapret-go/zapret.sh check all`. For older glibc versions, [build from source](#building-from-source).
- **Windows x64:** extract the entire [Windows x64 ZIP](https://github.com/3xiie/zapret-go/releases/download/v0.1.1/zapret-go-windows-x64.zip) and run `.\install.ps1` in the extracted `zapret-go` folder. The ZIP includes `winws2.exe`, `cygwin1.dll`, `WinDivert.dll` and `WinDivert64.sys`. Setup verifies their hashes and starts the engine with `--version` to check that Windows can load it.

If Windows reports `0xc0000135`, close the menu and run `.\install.ps1` again. It downloads only missing or damaged runtime files. If the error persists, check Windows Security's protection history and the Application log in Event Viewer. Keep security protections enabled.

<a id="-features"></a>
<a id="-usage"></a>

## Usage

Use `Tab` or `Shift+Tab` to switch sections, arrow keys to move, `Enter` to select and `Esc` to go back. Press `q` to close the menu. **The engine keeps running when you quit.**

| Key | Section | Action |
| --- | --- | --- |
| `1` | Overview | Start, stop or restart the local engine. |
| `2` | Strategies | Save a profile for the next start. |
| `3` | Testing | Compare selected profiles. |
| `4` | History | Open a report with `Enter`. |
| `5` | Settings | Change values with `←` or `→`, then save with `s`. |
| `6` | Diagnostics | Check dependencies and update lists. |
| `7` | Lists | Search `/`, add `a`, edit `e` or delete `d`. |

> [!WARNING]
> Starting the engine and running comparisons can interrupt connections. These actions run code with elevated privileges. Review the scripts, profiles and Lua files first. Keep the directory writable only by trusted users and stop other zapret instances before testing.

<a id="-testing"></a>

## Testing

1. Open **Testing** and select **HTTP**. Leave **Compare without zapret** on to measure the same targets with the local engine stopped.
2. Press `Space` to toggle a profile. Use `a` to select or clear all, or `/` to enter a range such as `1,3-5,8`.
3. Press `F5` to review the selection and confirm. `Esc` cancels the run and starts restoring the previous state.
4. Open a result with `Enter` to inspect individual hosts. To keep a profile, select it in **Strategies** and restart the local engine.

**HTTP** checks the [built-in targets](scripts/targets.txt) and domains in `lists/list-general-user.txt`. **DPI** uses [Hyperion targets](https://github.com/hyperion-cs/dpi-checkers) and sends 64 KiB of random data per host and protocol with `IPSET_MODE=any`. **Both** runs HTTP first, then tests up to ten top profiles in DPI mode.

### Reading the results

If the baseline has 8 successful requests and a profile has 11, the report shows a gain of **+3**. Check which hosts account for that difference: a higher total can hide a failure on the service you use most.

- The ranking counts successful HTTP/TLS requests. Ping breaks ties. Profiles that fail to start or exit early rank last.
- `403` and `404` count as replies. A reply confirms connectivity, but playback or voice calls may still fail.
- `LIKELY_BLOCKED` indicates a timeout after uploading data without receiving a response. The cause remains uncertain.

Reports stay in `test results/` in the language selected for the run. Open them again in **History**.

### Windows boot startup

For optional startup, stop the local engine and run `.\zapret.cmd autostart` from an Administrator terminal. The [setup script](scripts/autostart.ps1) copies the runtime and current settings to `%ProgramFiles%\zapret-go` and registers a `zapret-go` startup task as SYSTEM. Changes in your working folder stay local.

### Linux boot startup

Save your profile and settings, then run `./zapret.sh autostart` once. The [installer](scripts/autostart.sh) uses `sudo` to copy the runtime, profiles, lists and configuration to `/opt/zapret-linux`. It enables `zapret-linux.service` for the next boot, leaves the current process running and refuses to overwrite an existing installation.

**Seeing `systemd` next to the PID?** Both **Overview** and `./zapret.sh status` recognize the installed service. The menu still edits the local checkout. Changing a profile here or updating the repository leaves the installed copy unchanged.

- Check the service after reboot: `systemctl status zapret-linux`
- Stop it before local testing: `sudo systemctl stop zapret-linux`
- Stop it and disable startup: `sudo systemctl disable --now zapret-linux`

<a id="-configuration"></a>

## Configuration

The menu saves changes in `config.env`. Restart the local engine to apply them. See [config.default.env](config.default.env) for the full list of values.

- **Profile:** `STRATEGY` defaults to `general`. Use the [profile](profiles/) filename without `.conf`.
- **Traffic:** `GAME_FILTER_MODE` defaults to `disabled`. The TCP and UDP ranges both default to `1024-65535`. `IPSET_MODE` defaults to `loaded` and `YOUTUBE_WS_MODE` to `disabled`.
- **Linux:** `FWTYPE=auto` prefers nftables, then iptables. `QNUM=200` selects the queue. Leave `NFQWS2_BIN` empty for automatic engine discovery.

<a id="linux-hosts-file"></a>

### Hosts file

**Diagnostics → Download hosts for review** saves a file under `.state/`. **HOSTS: Check services** checks addresses over HTTPS. Neither action edits `/etc/hosts`.

Press `s` in the check report to save the verified addresses. Linux requests `sudo`. Windows requires an Administrator terminal and uses the Windows hosts file. Saving replaces previous zapret-go entries, including entries for hosts that failed this check. Manual aliases take precedence. The changes survive engine shutdown. Use **HOSTS: Remove zapret-go entries** to clear tagged rows.

<a id="-data"></a>

## Data

Back up `config.env`, `.language`, `lists/*-user.txt` and `test results/` before replacing a checkout. Use ASCII or Punycode for personal domains. Updating IPSet replaces `lists/ipset-all.txt`.

### Updating an existing checkout

Recover any interrupted test first. Stop the local engine and close the interface. For a release installation, install the new version in a separate directory and copy your settings and personal lists after reviewing them. Keep the original directory until you verify the new installation. For a Git checkout, run `git pull --ff-only` and repeat the [source build](#building-from-source).

<a id="-recovery"></a>

## Recovery

Keep `.state/` intact. It holds the process identity, active configuration, logs and recovery markers. From the same checkout, choose **Overview → Restore state** or run:

- **Linux:** `sudo ./zapret.sh recover`
- **Windows (Administrator):** `.\zapret.cmd recover`

The lock covers one checkout. If connectivity still differs after stopping the engine, check for other copies, a [systemd service](#linux-boot-startup) or persistent [hosts entries](#hosts-file).

<a id="-how-it-works"></a>
<a id="-project-structure"></a>

## How it works

The [Go interface](tui/) shares the profile selector, list editor and report viewer across platforms. On Linux, [zapret.sh](zapret.sh) calls the [Bash controller](scripts/daemon.sh), and [firewall rules](scripts/firewall.sh) send matching outbound packets to `nfqws2` through NFQUEUE. On Windows, [zapret.cmd](zapret.cmd) launches the Go controller, which runs `winws2.exe` with WinDivert.

<a id="-development"></a>

## Development

### Building from source

On Linux, use [Go 1.26 or later](https://go.dev/doc/install) and a kernel with NFQUEUE support. The build downloads Go modules and a pinned version of the Linux engine from GitHub.

<details>
<summary>Debian and Ubuntu dependencies</summary>

Install Go separately if needed, then run:

```bash
sudo apt update
sudo apt install git build-essential \
  pkg-config libluajit-5.1-dev \
  zlib1g-dev libmnl-dev \
  libnfnetlink-dev \
  libnetfilter-queue-dev \
  python3 util-linux sudo curl \
  iputils-ping nftables
```

</details>

<details>
<summary>Arch Linux and CachyOS dependencies</summary>

```bash
sudo pacman -S --needed base-devel \
  git go luajit zlib libmnl \
  libnfnetlink libnetfilter_queue \
  python util-linux sudo curl \
  iputils nftables
```

</details>

<details>
<summary>Other Linux distributions</summary>

Install Bash, Git, Make, a C compiler, `pkg-config`, Python 3, `flock`, `sudo`, curl, iputils `ping` and either nftables or iptables. Include development headers for LuaJIT, zlib, libmnl, libnfnetlink and libnetfilter_queue.

</details>

Run the [installer](install.sh) as your regular user in a directory you control:

```bash
git clone https://github.com/3xiie/zapret-go.git
cd zapret-go
./install.sh
```

The installer builds `nfqws2` and the terminal interface, creates missing lists and checks all 24 profiles without changing firewall rules. When you see `Ready.`, open the menu:

```bash
./zapret.sh
```

On Windows x64, install Git for Windows and [Go 1.26+ for amd64](https://go.dev/dl/) in addition to the [runtime requirements](#windows-x64). Run in PowerShell:

```powershell
git clone https://github.com/3xiie/zapret-go.git
cd zapret-go
.\install.ps1
.\zapret.cmd
```

### Testing the interface

From the repository root on Linux:

```bash
go -C tui test -race ./...
go -C tui vet ./...
go -C tui build -o ../bin/zapret-tui .
```

The tests use a local HTTPS server and a simulated controller. The [Windows workflow](.github/workflows/windows.yml) checks installation, personal list preservation and offline profile validation. These tests leave live firewall rules and driver behavior unverified.

The profiles adapt [Flowseal's strategies](https://github.com/Flowseal/zapret-discord-youtube/tree/88eb5d4a216c6d68ca3acd23a331038b52d3b889). The Linux build uses [bol-van's zapret2](https://github.com/bol-van/zapret2/tree/83e0350d7552bffa07f9feb0c06ced6222868a95). See the [MIT license](LICENSE.txt) for zapret-go. Upstream components retain their own licenses.
