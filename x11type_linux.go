//go:build linux

package main

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

// Types any Unicode text (Chinese, Thai, emoji…) into the desktop, the way xdotool does: a spare
// keycode is temporarily mapped to the character's keysym and pressed through XTest. Works when
// the companion runs as a background system service too: it finds the logged-in user's display
// and its access key (XAUTHORITY) from the session's own processes.
type unicodeTyper struct {
	mu   sync.Mutex
	conn *xgb.Conn
}

var typer unicodeTyper

type session struct {
	display, xauth, wayland, runtimeDir string
	uid, gid                            uint32
}

// findSession looks for a desktop process of a normal user (uid >= 1000) that has DISPLAY set.
func findSession() (session, bool) {
	var best session
	found := false
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		fi, err := os.Stat("/proc/" + e.Name())
		if err != nil {
			continue
		}
		st := fi.Sys().(*syscall.Stat_t)
		if st.Uid < 1000 || st.Uid == 65534 {
			continue
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/environ")
		if err != nil {
			continue
		}
		s := session{uid: st.Uid, gid: st.Gid}
		for _, kv := range strings.Split(string(data), "\x00") {
			switch {
			case strings.HasPrefix(kv, "DISPLAY="):
				s.display = kv[8:]
			case strings.HasPrefix(kv, "XAUTHORITY="):
				s.xauth = kv[11:]
			case strings.HasPrefix(kv, "WAYLAND_DISPLAY="):
				s.wayland = kv[16:]
			case strings.HasPrefix(kv, "XDG_RUNTIME_DIR="):
				s.runtimeDir = kv[16:]
			}
		}
		if s.display == "" && s.wayland == "" {
			continue
		}
		if s.display != "" && s.xauth == "" {
			if u, err := user.LookupId(strconv.Itoa(int(st.Uid))); err == nil {
				if p := filepath.Join(u.HomeDir, ".Xauthority"); fileExists(p) {
					s.xauth = p
				}
			}
		}
		// prefer a process that has everything we need
		if !found || (best.xauth == "" && s.xauth != "") || (best.display == "" && s.display != "") {
			best, found = s, true
		}
		if best.display != "" && best.xauth != "" {
			break
		}
	}
	return best, found
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func (t *unicodeTyper) connect() error {
	if t.conn != nil {
		return nil
	}
	display, xauth := os.Getenv("DISPLAY"), os.Getenv("XAUTHORITY")
	if s, ok := findSession(); ok && s.display != "" {
		display, xauth = s.display, s.xauth
	}
	if display == "" {
		return errors.New("no X11 desktop session found")
	}
	if xauth != "" {
		os.Setenv("XAUTHORITY", xauth)
	}
	c, err := xgb.NewConnDisplay(display)
	if err != nil {
		return err
	}
	if err := xtest.Init(c); err != nil {
		c.Close()
		return err
	}
	t.conn = c
	return nil
}

// Type writes s into the focused window. Returns an error if no X11 desktop is reachable.
func (t *unicodeTyper) Type(s string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.connect(); err != nil {
		return err
	}
	err := t.typeX11(s)
	if err != nil { // the session may have ended (log out / in): reconnect once
		t.conn.Close()
		t.conn = nil
		if err = t.connect(); err == nil {
			err = t.typeX11(s)
		}
	}
	return err
}

func (t *unicodeTyper) typeX11(s string) error {
	c := t.conn
	setup := xproto.Setup(c)
	minKc, maxKc := setup.MinKeycode, setup.MaxKeycode
	km, err := xproto.GetKeyboardMapping(c, minKc, byte(int(maxKc)-int(minKc)+1)).Reply()
	if err != nil {
		return err
	}
	per := int(km.KeysymsPerKeycode)
	var spare xproto.Keycode
	for kc := int(maxKc); kc >= int(minKc) && spare == 0; kc-- {
		off, empty := (kc-int(minKc))*per, true
		for j := 0; j < per; j++ {
			if km.Keysyms[off+j] != 0 {
				empty = false
				break
			}
		}
		if empty {
			spare = xproto.Keycode(kc)
		}
	}
	if spare == 0 {
		return errors.New("no free keycode")
	}
	root := setup.DefaultScreen(c).Root
	syms := make([]xproto.Keysym, per)
	defer func() { // give the spare key back
		for j := range syms {
			syms[j] = 0
		}
		xproto.ChangeKeyboardMappingChecked(c, 1, spare, byte(per), syms).Check()
	}()
	for _, r := range s {
		ks := xproto.Keysym(r)
		switch {
		case r == '\n':
			ks = 0xff0d // Return
		case r == '\t':
			ks = 0xff09 // Tab
		case r >= 0x100:
			ks = xproto.Keysym(0x01000000 | uint32(r)) // Unicode keysym
		}
		for j := range syms {
			syms[j] = ks
		}
		if err := xproto.ChangeKeyboardMappingChecked(c, 1, spare, byte(per), syms).Check(); err != nil {
			return err
		}
		xproto.GetInputFocus(c).Reply()   // round trip: mapping is in place
		time.Sleep(25 * time.Millisecond) // let applications see the new mapping
		xtest.FakeInput(c, xproto.KeyPress, byte(spare), 0, root, 0, 0, 0)
		xtest.FakeInput(c, xproto.KeyRelease, byte(spare), 0, root, 0, 0, 0)
		if _, err := xproto.GetInputFocus(c).Reply(); err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

// typeWayland: native Wayland desktops need the 'wtype' tool; run it inside the user's session.
func typeWayland(s string) error {
	sess, ok := findSession()
	path, err := exec.LookPath("wtype")
	if !ok || sess.wayland == "" || err != nil {
		return errors.New("wtype not available")
	}
	cmd := exec.Command(path, s)
	cmd.Env = []string{"WAYLAND_DISPLAY=" + sess.wayland, "XDG_RUNTIME_DIR=" + sess.runtimeDir}
	if os.Geteuid() == 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: sess.uid, Gid: sess.gid}}
	}
	return cmd.Run()
}
