#!/usr/bin/env python3
"""
Universal Pad companion (Python version): lets the Universal Pad Android app control this computer over Wi-Fi.
Same behaviour as the single-file companion app, for people who prefer to run Python directly.

    python3 universalpad.py              (Windows: double-click it, or py universalpad.py)

The first time it asks whether to start automatically with the computer: press Enter for yes and it
sets everything up (on Linux it asks for your password once and opens the firewall port).

Works on Windows, macOS and Linux (X11 and Wayland) with Python 3.6+ and no extra packages.
It prints this computer's IP address and a PIN; enter them in the app (or tap Search).

Options:  --port 50505   --pin 1234   --new-pin   --name "My PC"
          --test [IP]   check from any computer whether a receiver answers (no IP = search)
          --install     start automatically in the background (Linux: at boot, needs sudo;
                        Windows / Mac: at login)
          --uninstall   undo that
"""
import argparse
import ctypes
import ctypes.util
import os
import random
import shutil
import socket
import struct
import subprocess
import sys
import time

PORT = 50505
VERSION = "1.2"
SESSION_TIMEOUT = 6.0

# --------------------------------------------------------------------------- key tables
# HID keyboard usage (index) -> Linux evdev key code. Linux codes 1..88 equal PC (set 1) scan codes.
HID_TO_LINUX = [
    0, 0, 0, 0, 30, 48, 46, 32, 18, 33, 34, 35, 23, 36, 37, 38,
    50, 49, 24, 25, 16, 19, 31, 20, 22, 47, 17, 45, 21, 44, 2, 3,
    4, 5, 6, 7, 8, 9, 10, 11, 28, 1, 14, 15, 57, 12, 13, 26,
    27, 43, 43, 39, 40, 41, 51, 52, 53, 58, 59, 60, 61, 62, 63, 64,
    65, 66, 67, 68, 87, 88, 99, 70, 119, 110, 102, 104, 111, 107, 109, 106,
    105, 108, 103, 69, 98, 55, 74, 78, 96, 79, 80, 81, 75, 76, 77, 71,
    72, 73, 82, 83, 86, 127,
]
# Modifier bits 0..7 (HID usages 0xE0..0xE7): LCtrl LShift LAlt LGui RCtrl RShift RAlt RGui
MOD_LINUX = [29, 42, 56, 125, 97, 54, 100, 126]


def linux_code(usage):
    if 0xE0 <= usage <= 0xE7:
        return MOD_LINUX[usage - 0xE0]
    if 0 <= usage < len(HID_TO_LINUX):
        return HID_TO_LINUX[usage]
    return 0


# Linux code -> Windows extended scan code (keys that need the E0 prefix)
WIN_EXTENDED = {102: 0x47, 103: 0x48, 104: 0x49, 105: 0x4B, 106: 0x4D, 107: 0x4F, 108: 0x50,
                109: 0x51, 110: 0x52, 111: 0x53, 97: 0x1D, 100: 0x38, 125: 0x5B, 126: 0x5C,
                96: 0x1C, 98: 0x35, 99: 0x37, 127: 0x5D}

# HID usage -> macOS virtual key code
MAC_KEYS = {
    0x04: 0, 0x05: 11, 0x06: 8, 0x07: 2, 0x08: 14, 0x09: 3, 0x0A: 5, 0x0B: 4, 0x0C: 34, 0x0D: 38,
    0x0E: 40, 0x0F: 37, 0x10: 46, 0x11: 45, 0x12: 31, 0x13: 35, 0x14: 12, 0x15: 15, 0x16: 1,
    0x17: 17, 0x18: 32, 0x19: 9, 0x1A: 13, 0x1B: 7, 0x1C: 16, 0x1D: 6,
    0x1E: 18, 0x1F: 19, 0x20: 20, 0x21: 21, 0x22: 23, 0x23: 22, 0x24: 26, 0x25: 28, 0x26: 25, 0x27: 29,
    0x28: 36, 0x29: 53, 0x2A: 51, 0x2B: 48, 0x2C: 49, 0x2D: 27, 0x2E: 24, 0x2F: 33, 0x30: 30,
    0x31: 42, 0x32: 42, 0x33: 41, 0x34: 39, 0x35: 50, 0x36: 43, 0x37: 47, 0x38: 44, 0x39: 57,
    0x3A: 122, 0x3B: 120, 0x3C: 99, 0x3D: 118, 0x3E: 96, 0x3F: 97, 0x40: 98, 0x41: 100,
    0x42: 101, 0x43: 109, 0x44: 103, 0x45: 111, 0x46: 105, 0x47: 107, 0x48: 113,
    0x49: 114, 0x4A: 115, 0x4B: 116, 0x4C: 117, 0x4D: 119, 0x4E: 121,
    0x4F: 124, 0x50: 123, 0x51: 125, 0x52: 126,
    0xE0: 59, 0xE1: 56, 0xE2: 58, 0xE3: 55, 0xE4: 62, 0xE5: 60, 0xE6: 61, 0xE7: 54,
}
MAC_MOD_FLAGS = {0xE0: 0x40000, 0xE4: 0x40000, 0xE1: 0x20000, 0xE5: 0x20000,
                 0xE2: 0x80000, 0xE6: 0x80000, 0xE3: 0x100000, 0xE7: 0x100000}

# Consumer (media) usages
CC_LINUX = {0xCD: 164, 0xB5: 163, 0xB6: 165, 0xB7: 166, 0xE9: 115, 0xEA: 114, 0xE2: 113,
            0x223: 172, 0x224: 158, 0x6F: 225, 0x70: 224}
CC_WIN_VK = {0xCD: 0xB3, 0xB5: 0xB0, 0xB6: 0xB1, 0xB7: 0xB2, 0xE9: 0xAF, 0xEA: 0xAE, 0xE2: 0xAD,
             0x223: 0xAC, 0x224: 0xA6}
CC_MAC_NX = {0xCD: 16, 0xB5: 17, 0xB6: 18, 0xE9: 0, 0xEA: 1, 0xE2: 7, 0x6F: 2, 0x70: 3}


# --------------------------------------------------------------------------- backends
class Backend:
    name = "?"

    def move(self, dx, dy): pass

    def button(self, index, down): pass  # 0 left, 1 right, 2 middle, 3 back, 4 forward

    def scroll(self, wheel, pan): pass  # wheel + = up, pan + = right (notches)

    def key(self, usage, down): pass  # HID keyboard usage, modifiers are 0xE0..0xE7

    def consumer(self, usage): pass

    def text(self, s): pass

    def close(self): pass


# --------------------------------------------------------------------------- Linux: type any language
def find_session():
    """Find the logged-in desktop (DISPLAY, XAUTHORITY, Wayland) from a normal user's process.
    Works when this runs as root (background service) too."""
    best = {}
    for pid in os.listdir("/proc"):
        if not pid.isdigit():
            continue
        try:
            st = os.stat("/proc/" + pid)
            if st.st_uid < 1000 or st.st_uid == 65534:
                continue
            with open("/proc/%s/environ" % pid, "rb") as f:
                env = dict(kv.split(b"=", 1) for kv in f.read().split(b"\0") if b"=" in kv)
        except (OSError, ValueError):
            continue
        s = {"uid": st.st_uid, "gid": st.st_gid,
             "display": env.get(b"DISPLAY", b"").decode(errors="ignore"),
             "xauth": env.get(b"XAUTHORITY", b"").decode(errors="ignore"),
             "wayland": env.get(b"WAYLAND_DISPLAY", b"").decode(errors="ignore"),
             "runtime": env.get(b"XDG_RUNTIME_DIR", b"").decode(errors="ignore")}
        if not s["display"] and not s["wayland"]:
            continue
        if s["display"] and not s["xauth"]:
            try:
                import pwd
                p = os.path.join(pwd.getpwuid(st.st_uid).pw_dir, ".Xauthority")
                if os.path.exists(p):
                    s["xauth"] = p
            except (KeyError, ImportError):
                pass
        if not best or (not best.get("xauth") and s["xauth"]) or (not best.get("display") and s["display"]):
            best = s
        if best.get("display") and best.get("xauth"):
            break
    return best


class X11Typer:
    """Types any Unicode text into the X11 desktop like xdotool: a spare keycode is mapped to the
    character's keysym for a moment and pressed through XTest (libX11 / libXtst via ctypes)."""

    def __init__(self):
        self.d = None

    def _open(self):
        from ctypes import c_void_p, c_int, c_uint, c_ulong, c_char_p, c_ubyte, POINTER
        sess = find_session()
        display = sess.get("display") or os.environ.get("DISPLAY")
        if not display:
            raise OSError("no X11 desktop session found")
        if sess.get("xauth"):
            os.environ["XAUTHORITY"] = sess["xauth"]
        x = ctypes.cdll.LoadLibrary(ctypes.util.find_library("X11") or "libX11.so.6")
        t = ctypes.cdll.LoadLibrary(ctypes.util.find_library("Xtst") or "libXtst.so.6")
        x.XOpenDisplay.restype = c_void_p
        x.XOpenDisplay.argtypes = [c_char_p]
        x.XDisplayKeycodes.argtypes = [c_void_p, POINTER(c_int), POINTER(c_int)]
        x.XGetKeyboardMapping.restype = POINTER(c_ulong)
        x.XGetKeyboardMapping.argtypes = [c_void_p, c_ubyte, c_int, POINTER(c_int)]
        x.XChangeKeyboardMapping.argtypes = [c_void_p, c_int, c_int, POINTER(c_ulong), c_int]
        x.XFree.argtypes = [c_void_p]
        x.XSync.argtypes = [c_void_p, c_int]
        t.XTestFakeKeyEvent.argtypes = [c_void_p, c_uint, c_int, c_ulong]
        d = x.XOpenDisplay(display.encode())
        if not d:
            raise OSError("cannot open the X display " + display)
        self.x, self.t, self.d = x, t, d

    def type(self, text):
        from ctypes import c_int, c_ulong, byref
        if self.d is None:
            self._open()
        x, t, d = self.x, self.t, self.d
        lo, hi, per = c_int(), c_int(), c_int()
        x.XDisplayKeycodes(d, byref(lo), byref(hi))
        count = hi.value - lo.value + 1
        syms = x.XGetKeyboardMapping(d, lo.value, count, byref(per))
        n = per.value
        spare = 0
        for kc in range(hi.value, lo.value - 1, -1):
            off = (kc - lo.value) * n
            if all(syms[off + j] == 0 for j in range(n)):
                spare = kc
                break
        x.XFree(syms)
        if not spare:
            raise OSError("no free keycode")
        try:
            for ch in text:
                o = ord(ch)
                ks = 0xFF0D if ch == "\n" else 0xFF09 if ch == "\t" else (o if o < 0x100 else 0x01000000 | o)
                arr = (c_ulong * n)(*([ks] * n))
                x.XChangeKeyboardMapping(d, spare, n, arr, 1)
                x.XSync(d, 0)
                time.sleep(0.025)  # let applications see the new mapping
                t.XTestFakeKeyEvent(d, spare, 1, 0)
                t.XTestFakeKeyEvent(d, spare, 0, 0)
                x.XSync(d, 0)
                time.sleep(0.01)
        finally:
            arr = (c_ulong * n)(*([0] * n))
            x.XChangeKeyboardMapping(d, spare, n, arr, 1)
            x.XSync(d, 0)


_x11 = X11Typer()


def type_text_linux(s):
    """Native Wayland apps: 'wtype' inside the user's session. Otherwise X11 directly (no extra tools)."""
    sess = find_session()
    wtype = shutil.which("wtype")
    if sess.get("wayland") and wtype:
        env = {"WAYLAND_DISPLAY": sess["wayland"], "XDG_RUNTIME_DIR": sess.get("runtime", "")}
        def drop():
            if os.geteuid() == 0:
                os.setgid(sess["gid"])
                os.setuid(sess["uid"])
        if subprocess.call([wtype, s], env=env, preexec_fn=drop) == 0:
            return
    try:
        _x11.type(s)
    except Exception as e:
        _x11.d = None  # reconnect next time (e.g. after logging out and in)
        print("  could not type %r: %s (Wayland desktops: install 'wtype')" % (s, e))



class LinuxUInput(Backend):
    """Virtual input device via /dev/uinput: works on X11, Wayland and the console."""
    name = "Linux uinput (virtual mouse + keyboard)"
    EV_SYN, EV_KEY, EV_REL = 0, 1, 2
    REL_X, REL_Y, REL_HWHEEL, REL_WHEEL = 0, 1, 6, 8
    BTNS = [0x110, 0x111, 0x112, 0x113, 0x114]

    def __init__(self):
        import fcntl
        self.fd = os.open("/dev/uinput", os.O_WRONLY | os.O_NONBLOCK)
        UI_SET_EVBIT, UI_SET_KEYBIT, UI_SET_RELBIT, UI_DEV_CREATE = 0x40045564, 0x40045565, 0x40045566, 0x5501
        for ev in (self.EV_KEY, self.EV_REL):
            fcntl.ioctl(self.fd, UI_SET_EVBIT, ev)
        for code in list(range(1, 256)) + self.BTNS:
            fcntl.ioctl(self.fd, UI_SET_KEYBIT, code)
        for rel in (self.REL_X, self.REL_Y, self.REL_WHEEL, self.REL_HWHEEL):
            fcntl.ioctl(self.fd, UI_SET_RELBIT, rel)
        # legacy struct uinput_user_dev: name[80], input_id, ff_effects_max, abs arrays
        dev = struct.pack("=80sHHHHI" + "i" * 256, b"Universal Pad", 0x06, 0x1209, 0x5250, 1, 0, *([0] * 256))
        os.write(self.fd, dev)
        fcntl.ioctl(self.fd, UI_DEV_CREATE)
        time.sleep(0.3)  # let the desktop pick up the new device

    def _emit(self, t, code, value):
        os.write(self.fd, struct.pack("llHHi", 0, 0, t, code, value))

    def _syn(self):
        self._emit(self.EV_SYN, 0, 0)

    def move(self, dx, dy):
        if dx: self._emit(self.EV_REL, self.REL_X, dx)
        if dy: self._emit(self.EV_REL, self.REL_Y, dy)
        self._syn()

    def button(self, index, down):
        self._emit(self.EV_KEY, self.BTNS[index], 1 if down else 0)
        self._syn()

    def scroll(self, wheel, pan):
        if wheel: self._emit(self.EV_REL, self.REL_WHEEL, wheel)
        if pan: self._emit(self.EV_REL, self.REL_HWHEEL, pan)
        self._syn()

    def key(self, usage, down):
        code = linux_code(usage)
        if code:
            self._emit(self.EV_KEY, code, 1 if down else 0)
            self._syn()

    def consumer(self, usage):
        code = CC_LINUX.get(usage)
        if code:
            self._emit(self.EV_KEY, code, 1); self._syn()
            self._emit(self.EV_KEY, code, 0); self._syn()

    def text(self, s):
        type_text_linux(s)

    def close(self):
        try:
            import fcntl
            fcntl.ioctl(self.fd, 0x5502)  # UI_DEV_DESTROY
            os.close(self.fd)
        except OSError:
            pass


class LinuxXTest(Backend):
    """Fallback for X11 when /dev/uinput is not accessible."""
    name = "X11 XTest"

    def __init__(self):
        from ctypes import c_void_p, c_int, c_uint, c_ulong, c_char_p
        self.x11 = ctypes.cdll.LoadLibrary(ctypes.util.find_library("X11") or "libX11.so.6")
        self.xt = ctypes.cdll.LoadLibrary(ctypes.util.find_library("Xtst") or "libXtst.so.6")
        self.x11.XOpenDisplay.restype = c_void_p
        self.x11.XOpenDisplay.argtypes = [c_char_p]
        self.x11.XFlush.argtypes = [c_void_p]
        self.xt.XTestFakeRelativeMotionEvent.argtypes = [c_void_p, c_int, c_int, c_ulong]
        self.xt.XTestFakeButtonEvent.argtypes = [c_void_p, c_uint, c_int, c_ulong]
        self.xt.XTestFakeKeyEvent.argtypes = [c_void_p, c_uint, c_int, c_ulong]
        self.d = self.x11.XOpenDisplay(None)
        if not self.d:
            raise OSError("cannot open the X display")

    def _flush(self):
        self.x11.XFlush(self.d)

    def move(self, dx, dy):
        self.xt.XTestFakeRelativeMotionEvent(self.d, dx, dy, 0)
        self._flush()

    def button(self, index, down):
        self.xt.XTestFakeButtonEvent(self.d, [1, 3, 2, 8, 9][index], 1 if down else 0, 0)
        self._flush()

    def _clicks(self, btn, n):
        for _ in range(n):
            self.xt.XTestFakeButtonEvent(self.d, btn, 1, 0)
            self.xt.XTestFakeButtonEvent(self.d, btn, 0, 0)

    def scroll(self, wheel, pan):
        if wheel: self._clicks(4 if wheel > 0 else 5, abs(wheel))
        if pan: self._clicks(7 if pan > 0 else 6, abs(pan))
        self._flush()

    def key(self, usage, down):
        code = linux_code(usage)
        if code:
            self.xt.XTestFakeKeyEvent(self.d, code + 8, 1 if down else 0, 0)
            self._flush()

    def consumer(self, usage):
        code = CC_LINUX.get(usage)
        if code:
            self.xt.XTestFakeKeyEvent(self.d, code + 8, 1, 0)
            self.xt.XTestFakeKeyEvent(self.d, code + 8, 0, 0)
            self._flush()

    def text(self, s):
        type_text_linux(s)


class WindowsInput(Backend):
    name = "Windows SendInput"

    def __init__(self):
        from ctypes import wintypes
        ULONG_PTR = ctypes.c_size_t

        class MOUSEINPUT(ctypes.Structure):
            _fields_ = [("dx", wintypes.LONG), ("dy", wintypes.LONG), ("mouseData", wintypes.DWORD),
                        ("dwFlags", wintypes.DWORD), ("time", wintypes.DWORD), ("dwExtraInfo", ULONG_PTR)]

        class KEYBDINPUT(ctypes.Structure):
            _fields_ = [("wVk", wintypes.WORD), ("wScan", wintypes.WORD), ("dwFlags", wintypes.DWORD),
                        ("time", wintypes.DWORD), ("dwExtraInfo", ULONG_PTR)]

        class HARDWAREINPUT(ctypes.Structure):
            _fields_ = [("uMsg", wintypes.DWORD), ("wParamL", wintypes.WORD), ("wParamH", wintypes.WORD)]

        class _U(ctypes.Union):
            _fields_ = [("mi", MOUSEINPUT), ("ki", KEYBDINPUT), ("hi", HARDWAREINPUT)]

        class INPUT(ctypes.Structure):
            _fields_ = [("type", wintypes.DWORD), ("u", _U)]

        self.MOUSEINPUT, self.KEYBDINPUT, self.INPUT = MOUSEINPUT, KEYBDINPUT, INPUT
        self.user32 = ctypes.WinDLL("user32", use_last_error=True)
        self.user32.SendInput.argtypes = [wintypes.UINT, ctypes.POINTER(INPUT), ctypes.c_int]

    def _send(self, *items):
        arr = (self.INPUT * len(items))(*items)
        self.user32.SendInput(len(items), arr, ctypes.sizeof(self.INPUT))

    def _mouse(self, flags, data=0, dx=0, dy=0):
        i = self.INPUT(type=0)
        i.u.mi = self.MOUSEINPUT(dx, dy, data & 0xFFFFFFFF, flags, 0, 0)
        return i

    def _kbd(self, vk=0, scan=0, flags=0):
        i = self.INPUT(type=1)
        i.u.ki = self.KEYBDINPUT(vk, scan, flags, 0, 0)
        return i

    def move(self, dx, dy):
        self._send(self._mouse(0x0001, dx=dx, dy=dy))

    def button(self, index, down):
        flags = [(0x2, 0x4), (0x8, 0x10), (0x20, 0x40), (0x80, 0x100), (0x80, 0x100)][index][0 if down else 1]
        data = 1 if index == 3 else 2 if index == 4 else 0
        self._send(self._mouse(flags, data))

    def scroll(self, wheel, pan):
        if wheel: self._send(self._mouse(0x0800, wheel * 120))
        if pan: self._send(self._mouse(0x1000, pan * 120))

    def key(self, usage, down):
        code = linux_code(usage)
        if not code:
            return
        flags = 0x0008 | (0 if down else 0x0002)  # SCANCODE | KEYUP
        if code in WIN_EXTENDED:
            code, flags = WIN_EXTENDED[code], flags | 0x0001
        elif code > 88:
            return
        self._send(self._kbd(scan=code, flags=flags))

    def consumer(self, usage):
        vk = CC_WIN_VK.get(usage)
        if vk:
            self._send(self._kbd(vk=vk, flags=0x1), self._kbd(vk=vk, flags=0x1 | 0x2))

    def text(self, s):
        data = s.encode("utf-16-le")
        items = []
        for i in range(0, len(data), 2):
            unit = data[i] | (data[i + 1] << 8)
            items += [self._kbd(scan=unit, flags=0x4), self._kbd(scan=unit, flags=0x4 | 0x2)]
        if items:
            self._send(*items)


class MacInput(Backend):
    name = "macOS Quartz events"

    def __init__(self):
        from ctypes import c_void_p, c_uint32, c_int32, c_int64, c_uint64, c_uint16, c_bool, c_double, c_ulong, POINTER

        class CGPoint(ctypes.Structure):
            _fields_ = [("x", c_double), ("y", c_double)]

        class CGSize(ctypes.Structure):
            _fields_ = [("width", c_double), ("height", c_double)]

        class CGRect(ctypes.Structure):
            _fields_ = [("origin", CGPoint), ("size", CGSize)]

        self.CGPoint = CGPoint
        q = ctypes.cdll.LoadLibrary("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices")
        q.CGEventCreate.restype = c_void_p
        q.CGEventCreate.argtypes = [c_void_p]
        q.CGEventGetLocation.restype = CGPoint
        q.CGEventGetLocation.argtypes = [c_void_p]
        q.CGEventCreateMouseEvent.restype = c_void_p
        q.CGEventCreateMouseEvent.argtypes = [c_void_p, c_uint32, CGPoint, c_uint32]
        q.CGEventCreateScrollWheelEvent2.restype = c_void_p
        q.CGEventCreateScrollWheelEvent2.argtypes = [c_void_p, c_uint32, c_uint32, c_int32, c_int32, c_int32]
        q.CGEventCreateKeyboardEvent.restype = c_void_p
        q.CGEventCreateKeyboardEvent.argtypes = [c_void_p, c_uint16, c_bool]
        q.CGEventKeyboardSetUnicodeString.argtypes = [c_void_p, c_ulong, POINTER(c_uint16)]
        q.CGEventSetFlags.argtypes = [c_void_p, c_uint64]
        q.CGEventSetIntegerValueField.argtypes = [c_void_p, c_uint32, c_int64]
        q.CGEventPost.argtypes = [c_uint32, c_void_p]
        q.CFRelease.argtypes = [c_void_p]
        q.CGGetActiveDisplayList.argtypes = [c_uint32, POINTER(c_uint32), POINTER(c_uint32)]
        q.CGDisplayBounds.restype = CGRect
        q.CGDisplayBounds.argtypes = [c_uint32]
        self.q = q
        self.c_uint16 = c_uint16
        self.held = 0          # mouse button mask
        self.flags = 0         # modifier flags
        self.bounds = None
        self.bounds_time = 0
        self.last_down = (0, -1, 0)  # time, button, click count
        self.nx = None
        try:
            self.nx = self._init_media()
        except Exception:
            pass

    def _init_media(self):
        from ctypes import c_void_p, c_uint64, c_double, c_int64, c_int16, c_char_p, CFUNCTYPE
        objc = ctypes.cdll.LoadLibrary(ctypes.util.find_library("objc"))
        ctypes.cdll.LoadLibrary("/System/Library/Frameworks/AppKit.framework/AppKit")
        objc.objc_getClass.restype = c_void_p
        objc.objc_getClass.argtypes = [c_char_p]
        objc.sel_registerName.restype = c_void_p
        objc.sel_registerName.argtypes = [c_char_p]
        addr = ctypes.cast(objc.objc_msgSend, c_void_p).value
        make = CFUNCTYPE(c_void_p, c_void_p, c_void_p, c_uint64, self.CGPoint, c_uint64, c_double,
                         c_int64, c_void_p, c_int16, c_int64, c_int64)(addr)
        get_cg = CFUNCTYPE(c_void_p, c_void_p, c_void_p)(addr)
        cls = objc.objc_getClass(b"NSEvent")
        sel_make = objc.sel_registerName(b"otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:")
        sel_cg = objc.sel_registerName(b"CGEvent")

        def post(key, down):
            flags = 0xA00 if down else 0xB00
            ev = make(cls, sel_make, 14, self.CGPoint(0, 0), flags, 0.0, 0, None, 8, (key << 16) | flags, -1)
            if ev:
                self.q.CGEventPost(0, get_cg(ev, sel_cg))
        return post

    def _post(self, ev):
        if ev:
            self.q.CGEventPost(0, ev)
            self.q.CFRelease(ev)

    def _pos(self):
        e = self.q.CGEventCreate(None)
        p = self.q.CGEventGetLocation(e)
        self.q.CFRelease(e)
        return p

    def _screen(self):
        now = time.time()
        if self.bounds is None or now - self.bounds_time > 3:
            ids = (ctypes.c_uint32 * 16)()
            n = ctypes.c_uint32(0)
            self.q.CGGetActiveDisplayList(16, ids, ctypes.byref(n))
            xs, ys, xe, ye = [], [], [], []
            for i in range(n.value):
                r = self.q.CGDisplayBounds(ids[i])
                xs.append(r.origin.x); ys.append(r.origin.y)
                xe.append(r.origin.x + r.size.width - 1); ye.append(r.origin.y + r.size.height - 1)
            self.bounds = (min(xs), min(ys), max(xe), max(ye)) if xs else (0, 0, 10000, 10000)
            self.bounds_time = now
        return self.bounds

    def move(self, dx, dy):
        p = self._pos()
        x0, y0, x1, y1 = self._screen()
        x = min(max(p.x + dx, x0), x1)
        y = min(max(p.y + dy, y0), y1)
        if self.held & 1: t, b = 6, 0      # left dragged
        elif self.held & 2: t, b = 7, 1    # right dragged
        elif self.held: t, b = 27, 2       # other dragged
        else: t, b = 5, 0                  # moved
        ev = self.q.CGEventCreateMouseEvent(None, t, self.CGPoint(x, y), b)
        self.q.CGEventSetIntegerValueField(ev, 4, dx)  # delta X (for games / 3D apps)
        self.q.CGEventSetIntegerValueField(ev, 5, dy)
        self._post(ev)

    def button(self, index, down):
        types = [(1, 2, 0), (3, 4, 1), (25, 26, 2), (25, 26, 3), (25, 26, 4)]
        t_down, t_up, b = types[index]
        now = time.time()
        if down:
            last_t, last_b, count = self.last_down
            count = count + 1 if (now - last_t < 0.45 and last_b == index) else 1
            self.last_down = (now, index, count)
            self.held |= 1 << index
        else:
            self.held &= ~(1 << index)
        count = self.last_down[2]
        ev = self.q.CGEventCreateMouseEvent(None, t_down if down else t_up, self._pos(), b)
        self.q.CGEventSetIntegerValueField(ev, 1, count)  # click state, needed for double clicks
        self._post(ev)

    def scroll(self, wheel, pan):
        self._post(self.q.CGEventCreateScrollWheelEvent2(None, 1, 2, wheel, -pan, 0))

    def key(self, usage, down):
        if usage in MAC_MOD_FLAGS:
            f = MAC_MOD_FLAGS[usage]
            self.flags = (self.flags | f) if down else (self.flags & ~f)
        code = MAC_KEYS.get(usage)
        if code is None:
            return
        ev = self.q.CGEventCreateKeyboardEvent(None, code, down)
        self.q.CGEventSetFlags(ev, self.flags)
        self._post(ev)

    def consumer(self, usage):
        key = CC_MAC_NX.get(usage)
        if key is not None and self.nx:
            self.nx(key, True)
            self.nx(key, False)

    def text(self, s):
        data = s.encode("utf-16-le")
        units = [data[i] | (data[i + 1] << 8) for i in range(0, len(data), 2)]
        for i in range(0, len(units), 20):
            chunk = units[i:i + 20]
            buf = (self.c_uint16 * len(chunk))(*chunk)
            for down in (True, False):
                ev = self.q.CGEventCreateKeyboardEvent(None, 0, down)
                self.q.CGEventKeyboardSetUnicodeString(ev, len(chunk), buf)
                self._post(ev)


LINUX_HELP = """
Cannot open /dev/uinput (needed to create a virtual mouse on Linux).
Either run with sudo:
    sudo python3 universalpad.py
or allow your user once (then log out and in again):
    echo 'KERNEL=="uinput", TAG+="uaccess", OPTIONS+="static_node=uinput"' | sudo tee /etc/udev/rules.d/60-universalpad-uinput.rules
    sudo modprobe uinput && sudo udevadm control --reload && sudo udevadm trigger
"""


def make_backend():
    if sys.platform.startswith("win"):
        return WindowsInput()
    if sys.platform == "darwin":
        return MacInput()
    try:
        return LinuxUInput()
    except OSError as e:
        uinput_error = e
    if os.environ.get("DISPLAY") and not os.environ.get("WAYLAND_DISPLAY"):
        try:
            b = LinuxXTest()
            print("Note: using X11 fallback (/dev/uinput not accessible: %s)" % uinput_error)
            return b
        except OSError:
            pass
    print(LINUX_HELP)
    sys.exit(1)


# --------------------------------------------------------------------------- server
class Server:
    def __init__(self, backend, port, pin, name):
        self.b, self.port, self.pin, self.name = backend, port, pin, name
        self.session = None
        self.phone = ""
        self.last = 0
        self.seq = 0
        self.btns, self.mods, self.keys = 0, 0, set()
        self.fails = {}  # ip -> (count, blocked_until)

    def apply(self, btns, mods, keys):
        """Bring buttons/keys to the given state (the phone sends the full state)."""
        b = self.b
        for i in range(5):
            bit = 1 << i
            if (btns & bit) != (self.btns & bit):
                b.button(i, bool(btns & bit))
        self.btns = btns
        for k in self.keys - keys:
            b.key(k, False)
        for i in range(8):
            bit = 1 << i
            if (mods & bit) != (self.mods & bit):
                b.key(0xE0 + i, bool(mods & bit))
        self.mods = mods
        for k in keys - self.keys:
            b.key(k, True)
        self.keys = set(keys)

    def end(self, reason):
        if self.session is None:
            return
        try:
            self.apply(0, 0, set())
        except Exception:
            pass
        print("%s  Disconnected (%s)" % (time.strftime("%H:%M:%S"), reason))
        self.session = None

    def handle(self, sock, data, addr):
        msg = data.decode("utf-8", "replace")
        now = time.time()
        if msg.startswith("VER?"):
            sock.sendto(("VER " + VERSION).encode("utf-8"), addr)
            return
        if msg.startswith("RMOUSE?"):
            sock.sendto(("RMOUSE! " + self.name).encode("utf-8"), addr)
            return
        cmd, rest = msg[:1], msg[2:]

        if cmd == "H":
            parts = rest.split(" ", 1)
            ip = addr[0]
            count, until = self.fails.get(ip, (0, 0))
            if now < until:
                sock.sendto(b"WAIT", addr)
                return
            if parts[0] != self.pin:
                count += 1
                self.fails[ip] = (0, now + 30) if count >= 5 else (count, 0)
                sock.sendto(b"NO", addr)
                print("%s  Wrong PIN from %s" % (time.strftime("%H:%M:%S"), ip))
                return
            self.fails.pop(ip, None)
            if self.session and self.session != addr:
                sock.sendto(b"BYE", self.session)
                self.end("another phone connected")
            if self.session != addr:
                self.phone = parts[1] if len(parts) > 1 else ip
                print("%s  Connected: %s (%s)" % (time.strftime("%H:%M:%S"), self.phone, ip))
            self.session, self.last, self.seq = addr, now, 0
            self.btns, self.mods, self.keys = 0, 0, set()
            sock.sendto(("OK " + self.name).encode("utf-8"), addr)
            return

        if addr != self.session:
            return  # not paired with a PIN: ignore
        self.last = now
        if cmd == "M":
            dx, dy, w, p = (int(v) for v in rest.split())
            if dx or dy:
                self.b.move(dx, dy)
            if w or p:
                self.b.scroll(w, p)
        elif cmd == "S":
            v = [int(x) for x in rest.split()]
            if v[0] < self.seq:
                return  # out-of-date state packet
            self.seq = v[0]
            self.apply(v[1], v[2], set(v[3:9]))
        elif cmd == "C":
            self.b.consumer(int(rest))
        elif cmd == "T":
            self.b.text(rest)
        elif cmd == "P":
            sock.sendto(b"P", addr)
        elif cmd == "Q":
            self.end("phone disconnected")

    def run(self):
        sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        try:
            sock.bind(("0.0.0.0", self.port))
        except OSError as e:
            print("Cannot listen on UDP port %d (%s). Is another receiver already running?" % (self.port, e))
            self.b.close()
            sys.exit(1)
        sock.settimeout(0.5)
        try:
            while True:
                try:
                    data, addr = sock.recvfrom(4096)
                    self.handle(sock, data, addr)
                except socket.timeout:
                    pass
                except (ValueError, IndexError):
                    pass  # malformed packet
                except OSError as e:
                    if getattr(e, "winerror", None) == 10054:
                        continue  # Windows: ICMP port unreachable from a closed phone socket
                    print("Input error:", e)
                if self.session and time.time() - self.last > SESSION_TIMEOUT:
                    self.end("timed out")
        except KeyboardInterrupt:
            print("\nStopping.")
        finally:
            if self.session:
                try:
                    sock.sendto(b"BYE", self.session)
                except OSError:
                    pass
                self.end("receiver stopped")
            self.b.close()
            sock.close()


def firewall_warnings(port):
    """Detect a firewall that would silently drop the phone's packets, and say how to open it."""
    tips = []
    if sys.platform.startswith("linux"):
        def run(cmd):
            try:
                return subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                      universal_newlines=True, timeout=5).stdout
            except Exception:
                return ""
        if shutil.which("ufw"):
            out = run(["ufw", "status"])
            if "Status: active" in out and str(port) not in out:
                tips.append("ufw firewall is ON and blocks the phone. Fix:  sudo ufw allow %d/udp" % port)
            elif "Status" not in out:
                tips.append("(could not check ufw without sudo; if it is on:  sudo ufw allow %d/udp)" % port)
        if shutil.which("firewall-cmd"):
            if run(["firewall-cmd", "--state"]).strip() == "running":
                if run(["firewall-cmd", "--query-port=%d/udp" % port]).strip() != "yes":
                    tips.append("firewalld is ON and blocks the phone. Fix:\n"
                                "      sudo firewall-cmd --permanent --add-port=%d/udp && sudo firewall-cmd --reload" % port)
    elif sys.platform.startswith("win"):
        tips.append("If Windows asks, allow Python on Private networks (otherwise the phone gets no answer).")
    return tips


def test_mode(target, port):
    """--test: send discovery/ping packets like the app does and report who answers."""
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.setsockopt(socket.SOL_SOCKET, socket.SO_BROADCAST, 1)
    s.settimeout(0.5)
    dest = target or "255.255.255.255"
    print("Asking %s (UDP %d)…" % (dest, port))
    seen = set()
    end = time.time() + 3
    while time.time() < end:
        try:
            s.sendto(b"RMOUSE?", (dest, port))
            d, a = s.recvfrom(512)
            if a[0] not in seen:
                seen.add(a[0])
                print("  answered: %s  (%s)" % (a[0], d.decode("utf-8", "replace")[8:]))
        except socket.timeout:
            pass
        except OSError as e:
            print("  error:", e)
            break
    if not seen:
        print("No answer. On the computer: is the receiver still running (with sudo on Linux)?")
        print("Is a firewall blocking UDP %d? Are both on the same network (not a guest Wi-Fi)?" % port)


SERVICE = "universalpad"   # same service name as the single-file companion: one replaces the other


def install(pin, port, name):
    """Make the receiver start automatically in the background."""
    me = os.path.abspath(__file__)
    args = ["--pin", pin, "--port", str(port), "--name", name]
    if sys.platform.startswith("linux"):
        if os.geteuid() != 0:
            sys.exit("Run with sudo:  sudo python3 %s --install" % os.path.basename(me))
        os.makedirs("/opt/universalpad", exist_ok=True)
        shutil.copy(me, "/opt/universalpad/universalpad.py")
        quoted = " ".join('"%s"' % x.replace('"', "") for x in args)
        unit = ("[Unit]\nDescription=Universal Pad companion\nAfter=network-online.target\n"
                "Wants=network-online.target\n\n[Service]\n"
                "ExecStart=%s /opt/universalpad/universalpad.py %s\n"
                "Restart=always\nRestartSec=3\n\n[Install]\nWantedBy=multi-user.target\n") % (sys.executable, quoted)
        with open("/etc/systemd/system/%s.service" % SERVICE, "w") as f:
            f.write(unit)
        subprocess.call(["systemctl", "daemon-reload"])
        subprocess.call(["systemctl", "enable", "--now", SERVICE], stderr=subprocess.DEVNULL)
        subprocess.call(["systemctl", "restart", SERVICE])
        open_firewall_linux(port)
        print("\nDone! Universal Pad now runs in the background and starts with the computer.")
        print("  status:  systemctl status %s" % SERVICE)
        print("  log:     journalctl -u %s -f" % SERVICE)
        print("  remove:  sudo python3 %s --uninstall" % os.path.basename(me))
    elif sys.platform.startswith("win"):
        folder = os.path.join(os.environ.get("LOCALAPPDATA", os.path.expanduser("~")), "UniversalPad")
        os.makedirs(folder, exist_ok=True)
        target = os.path.join(folder, "universalpad.py")
        shutil.copy(me, target)
        pyw = os.path.join(os.path.dirname(sys.executable), "pythonw.exe")
        if not os.path.exists(pyw):
            pyw = sys.executable
        startup = os.path.join(os.environ["APPDATA"], "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
        bat = os.path.join(startup, "Universal Pad companion.bat")
        with open(bat, "w") as f:
            f.write('@start "" "%s" "%s" %s\r\n' % (pyw, target, " ".join('"%s"' % x for x in args)))
        subprocess.Popen([pyw, target] + args, creationflags=0x00000008)  # DETACHED_PROCESS
        print("\nDone! Universal Pad now runs in the background and starts when you sign in.")
        print("If Windows asks, allow Python on Private networks.")
        print("  remove:  py %s --uninstall" % os.path.basename(me))
    elif sys.platform == "darwin":
        folder = os.path.expanduser("~/Library/Application Support/RemoteMouse")
        os.makedirs(folder, exist_ok=True)
        target = os.path.join(folder, "universalpad.py")
        shutil.copy(me, target)
        plist = os.path.expanduser("~/Library/LaunchAgents/com.tckuan.universalpad.plist")
        items = "".join("<string>%s</string>" % x for x in [sys.executable, target] + args)
        with open(plist, "w") as f:
            f.write('<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict>'
                    "<key>Label</key><string>com.tckuan.universalpad</string>"
                    "<key>ProgramArguments</key><array>%s</array>"
                    "<key>RunAtLoad</key><true/><key>KeepAlive</key><true/></dict></plist>\n" % items)
        subprocess.call(["launchctl", "unload", plist], stderr=subprocess.DEVNULL)
        subprocess.call(["launchctl", "load", plist])
        print("\nDone! Universal Pad now runs in the background and starts when you log in.")
        print("Allow Python in System Settings → Privacy & Security → Accessibility if the cursor does not move.")
    print("\n  Computer : %s\n  IP       : %s\n  PIN      : %s" % (name, ", ".join(local_ips()), pin))
    print("\nOn the phone: Wi-Fi → Search for computers → enter the PIN → Use.")
    print("You can close this window.")


def open_firewall_linux(port):
    """Open the UDP port in ufw / firewalld if they are active (runs as root during install)."""
    def run(cmd):
        try:
            return subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                  universal_newlines=True, timeout=15).stdout
        except Exception:
            return ""
    if shutil.which("ufw") and "Status: active" in run(["ufw", "status"]):
        run(["ufw", "allow", "%d/udp" % port])
        print("Opened UDP port %d in the ufw firewall." % port)
    if shutil.which("firewall-cmd") and run(["firewall-cmd", "--state"]).strip() == "running":
        run(["firewall-cmd", "--permanent", "--add-port=%d/udp" % port])
        run(["firewall-cmd", "--reload"])
        print("Opened UDP port %d in firewalld." % port)


def autostart_installed():
    if sys.platform.startswith("linux"):
        return os.path.exists("/etc/systemd/system/%s.service" % SERVICE)
    if sys.platform.startswith("win"):
        return os.path.exists(os.path.join(os.environ.get("APPDATA", ""), "Microsoft", "Windows", "Start Menu",
                                           "Programs", "Startup", "Universal Pad companion.bat"))
    if sys.platform == "darwin":
        return os.path.exists(os.path.expanduser("~/Library/LaunchAgents/com.tckuan.universalpad.plist"))
    return False


def already_running(port):
    """True if a receiver already answers on this computer (e.g. the background copy)."""
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.settimeout(0.5)
    try:
        s.sendto(b"RMOUSE?", ("127.0.0.1", port))
        return s.recvfrom(512)[0].startswith(b"RMOUSE!")
    except OSError:
        return False
    finally:
        s.close()


def running_version(port):
    """Version of the copy running on this computer ("1.0" if it doesn't answer the version query)."""
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.settimeout(0.6)
    try:
        s.sendto(b"VER?", ("127.0.0.1", port))
        r = s.recvfrom(64)[0].decode("utf-8", "replace")
        return r[4:].strip() if r.startswith("VER ") else "1.0"
    except OSError:
        return "1.0"
    finally:
        s.close()


CONFIG = os.path.join(os.path.expanduser("~"), ".universalpad_config")


def declined_before():
    """True only if the user answered No (older versions also remembered failed / cancelled setups)."""
    try:
        with open(CONFIG) as f:
            return "autostart=no" in f.read()
    except OSError:
        return False


def remember_declined():
    try:
        with open(CONFIG, "w") as f:
            f.write("autostart=no\n")
    except OSError:
        pass


def ask_yes(question):
    try:
        ans = input(question + " [Y/n] ").strip().lower()
    except (EOFError, KeyboardInterrupt):
        print()
        return False
    return ans in ("", "y", "yes")


def pause_on_windows():
    """Double-clicked windows close immediately; keep the message readable."""
    if sys.platform.startswith("win") and sys.stdin and sys.stdin.isatty():
        try:
            input("\nPress Enter to close this window.")
        except (EOFError, KeyboardInterrupt):
            pass


def sudo_again(extra):
    """Linux: run this script again with administrator rights (asks for the password once)."""
    me = os.path.abspath(__file__)
    os.execvp("sudo", ["sudo", sys.executable, me] + extra)


def uninstall():
    if sys.platform.startswith("linux"):
        if os.geteuid() != 0:
            sys.exit("Run with sudo.")
        subprocess.call(["systemctl", "disable", "--now", SERVICE])
        for f in ("/etc/systemd/system/%s.service" % SERVICE, "/opt/universalpad/universalpad.py"):
            try:
                os.remove(f)
            except OSError:
                pass
        subprocess.call(["systemctl", "daemon-reload"])
    elif sys.platform.startswith("win"):
        try:
            os.remove(os.path.join(os.environ["APPDATA"], "Microsoft", "Windows", "Start Menu", "Programs",
                                   "Startup", "Universal Pad companion.bat"))
        except OSError:
            pass
        print("Removed from startup. (A copy running now stops at the next sign-out, or end it in Task Manager: pythonw.)")
    elif sys.platform == "darwin":
        plist = os.path.expanduser("~/Library/LaunchAgents/com.tckuan.universalpad.plist")
        subprocess.call(["launchctl", "unload", plist], stderr=subprocess.DEVNULL)
        try:
            os.remove(plist)
        except OSError:
            pass
    print("Uninstalled.")


def local_ips():
    ips = []
    try:
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.connect(("10.255.255.255", 1))
        ips.append(s.getsockname()[0])
        s.close()
    except OSError:
        pass
    try:
        for ip in socket.gethostbyname_ex(socket.gethostname())[2]:
            if not ip.startswith("127.") and ip not in ips:
                ips.append(ip)
    except OSError:
        pass
    return ips or ["(unknown)"]


def load_pin(path, new):
    if not new:
        try:
            with open(path) as f:
                pin = f.read().strip()
            if pin.isdigit() and len(pin) == 4:
                return pin
        except OSError:
            pass
    pin = "%04d" % random.SystemRandom().randint(0, 9999)
    try:
        with open(path, "w") as f:
            f.write(pin)
    except OSError:
        pass
    return pin


def main():
    try:
        sys.stdout.reconfigure(line_buffering=True)  # show messages immediately, also in log files
    except AttributeError:
        pass
    ap = argparse.ArgumentParser(description="Universal Pad companion (Wi-Fi mode)")
    ap.add_argument("--port", type=int, default=PORT)
    ap.add_argument("--pin", help="use this 4-digit PIN instead of the saved one")
    ap.add_argument("--new-pin", action="store_true", help="generate a new PIN")
    ap.add_argument("--name", default=socket.gethostname(), help="name shown on the phone")
    ap.add_argument("--test", nargs="?", const="", metavar="IP", help="check whether a receiver answers")
    ap.add_argument("--install", action="store_true", help="run automatically in the background")
    ap.add_argument("--uninstall", action="store_true", help="stop running automatically")
    ap.add_argument("--no-ask", action="store_true", help="don't ask about starting automatically")
    ap.add_argument("--type", metavar="TEXT", help="type this text into the focused window after 2 s (typing check)")
    ap.add_argument("--version", action="version", version="Universal Pad companion %s (Python)" % VERSION)
    a = ap.parse_args()
    if a.type:
        time.sleep(2)
        if sys.platform.startswith("linux"):
            type_text_linux(a.type)
        else:
            make_backend().text(a.type)
        print("Typed.")
        return
    if a.test is not None:
        test_mode(a.test, a.port)
        return
    if a.uninstall:
        uninstall()
        return

    pin = a.pin or load_pin(os.path.join(os.path.expanduser("~"), ".universalpad_pin"), a.new_pin)
    linux_user = sys.platform.startswith("linux") and os.geteuid() != 0
    same = ["--pin", pin, "--port", str(a.port), "--name", a.name]
    if a.install:
        if linux_user:
            print("Setting up automatic start needs your password once.")
            sudo_again(["--install"] + same)
        install(pin, a.port, a.name)
        pause_on_windows()
        return

    # Already running in the background? Just show how to connect.
    if already_running(a.port):
        rv = running_version(a.port)
        if rv != VERSION:
            print("An older Universal Pad (version %s) is running on this computer. This one is version %s." % (rv, VERSION))
            if autostart_installed() and sys.stdin is not None and sys.stdin.isatty() and not a.no_ask:
                if ask_yes("Replace it with this version?"):
                    if linux_user:
                        print("This needs your password once.")
                        sudo_again(["--install"] + same)
                    install(pin, a.port, a.name)
                pause_on_windows()
                return
            print("Close it in its window (Ctrl+C), then run this again.")
            pause_on_windows()
            return
        print("Universal Pad %s is already running on this computer%s."
              % (VERSION, " and starts automatically" if autostart_installed() else ""))
        print("\n  Computer : %s\n  IP       : %s\n  PIN      : %s" % (a.name, ", ".join(local_ips()), pin))
        print("\nOn the phone: Wi-Fi → Search for computers → enter the PIN → Use.")
        if autostart_installed():
            print("(To stop starting automatically: run it with --uninstall)")
        pause_on_windows()
        return

    # First run: offer to start automatically, so it never has to be started by hand.
    interactive = sys.stdin is not None and sys.stdin.isatty() and not a.no_ask
    if interactive and not autostart_installed() and not declined_before():
        print("Welcome to Universal Pad (Wi-Fi companion %s, Python).\n" % VERSION)
        yes = ask_yes("Start Universal Pad automatically every time this computer starts?")
        if not yes:
            remember_declined()
        if yes:
            if linux_user:
                print("This needs your password once.")
                sudo_again(["--install"] + same)
            install(pin, a.port, a.name)
            pause_on_windows()
            return
        print("OK. It runs now while this window stays open (you can turn on automatic start later with --install).\n")

    # Linux without access to the virtual mouse (and no X11 fallback): ask for the password.
    if linux_user and interactive and not os.access("/dev/uinput", os.W_OK) \
            and not (os.environ.get("DISPLAY") and not os.environ.get("WAYLAND_DISPLAY")):
        print("Controlling the mouse on Linux needs your password.")
        sudo_again(["--no-ask"] + same)
    backend = make_backend()
    print("=" * 46)
    print(" Universal Pad companion %s (Python)" % VERSION)
    print("=" * 46)
    print(" Computer : %s" % a.name)
    print(" IP       : %s" % ", ".join(local_ips()))
    print(" PIN      : %s" % pin)
    print(" Input    : %s" % backend.name)
    print("-" * 46)
    for tip in firewall_warnings(a.port):
        print(" ! " + tip)
    if sys.platform == "darwin":
        print(" macOS: allow your Terminal in System Settings → Privacy &")
        print(" Security → Accessibility, or the cursor will not move.")
    if sys.platform.startswith("win"):
        print(" Windows: if asked, allow Python on Private networks.")
    if not autostart_installed():
        print(" Not set to start with the computer: it works while this window is open.")
        print(" To start automatically:  python3 universalpad.py --install")
    print(" Waiting for the phone… (Ctrl+C to stop)\n")
    Server(backend, a.port, pin, a.name).run()


if __name__ == "__main__":
    main()
