# Universal Pad companion

The free companion app for **[Universal Pad](https://9-sec.com/universal-pad-companion-apps/)**, the Android app
that turns your phone into a touchpad, keyboard, TV remote and voice-typing mic.

You only need the companion for **Wi-Fi mode** (computers without Bluetooth). In Bluetooth mode nothing has to be
installed on the computer.

## Download

| System | File |
|---|---|
| Windows 10 / 11 | [UniversalPad-windows.exe](../../releases/latest/download/UniversalPad-windows.exe) |
| Mac (Intel + Apple Silicon) | [UniversalPad-mac](../../releases/latest/download/UniversalPad-mac) |
| Linux (x86-64 + ARM64) | [universalpad-linux](../../releases/latest/download/universalpad-linux) |

Linux / Mac in one line:

```sh
curl -fsSL https://9-sec.com/universal-pad-companion-apps/get | sh
```

One file per system, no installer, no runtime. The first time it asks whether to **start automatically**
with the computer; press Enter for yes. It then shows the computer's **IP address** and **4-digit PIN**: in the
phone app tap **Search for computers**, enter the PIN and tap **Use**.

Step-by-step guide: <https://9-sec.com/universal-pad-companion-apps/install/>

### Python version (no app download)

Prefer running Python directly? [`python/universalpad.py`](python/universalpad.py) is the same companion as a single
script: Python 3.6+, standard library only, same behaviour (all options except `--dry-run`).

```sh
curl -fsSLO https://raw.githubusercontent.com/mytc/universal-pad-companion/main/python/universalpad.py
python3 universalpad.py          # Windows: py universalpad.py
```

On Linux it may ask for your password (to create the virtual mouse); on macOS allow Terminal in
Privacy & Security → Accessibility.

## Options

| Option | |
|---|---|
| `--install` / `--uninstall` | start automatically with the computer / stop that |
| `--test [IP]` | check whether a companion answers on the network |
| `--type "text"` | type a test text into the focused window after 2 s |
| `--dry-run` | print events instead of controlling the computer |
| `--pin 1234`, `--new-pin`, `--name "My PC"`, `--port 50505` | |

## Questions, problems, ideas

[Open an issue](../../issues/new/choose): please don't include personal information (issues are public).

## How it works

- Listens on **UDP 50505** on your local network only. The phone pairs with a 4-digit PIN; packets from other
  addresses are ignored. No internet access, no data collection.
- Mouse / keyboard input: Windows `SendInput`, macOS Quartz events (via [purego](https://github.com/ebitengine/purego),
  no cgo), Linux `/dev/uinput` (works on X11, Wayland and the console).
- Typing any language over Wi-Fi: Windows / macOS Unicode key events; Linux X11 maps a spare keycode to the
  character (via [xgb](https://github.com/jezek/xgb)); native Wayland apps use `wtype` if installed.
- Automatic start: Linux systemd service, Windows "Run" registry entry (per user), macOS LaunchAgent.

## Build from source

```sh
./build.sh          # Go 1.22+; outputs dist/
```

The Windows build is a GUI-subsystem program (no console window in the background); when opened by double-click it
opens its own console for the questions and the PIN.
