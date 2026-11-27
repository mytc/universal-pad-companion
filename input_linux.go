//go:build linux

package main

import (
	"encoding/binary"
	"syscall"
	"time"
	"unsafe"
)

// Virtual mouse + keyboard via /dev/uinput: works on X11, Wayland and the text console.
type linuxInput struct {
	fd int
}

const (
	evSyn, evKey, evRel           = 0, 1, 2
	relX, relY, relHWheel, relWhl = 0, 1, 6, 8
	uiSetEvbit                    = 0x40045564
	uiSetKeybit                   = 0x40045565
	uiSetRelbit                   = 0x40045566
	uiDevCreate                   = 0x5501
	uiDevDestroy                  = 0x5502
)

var linuxButtons = [5]uint16{0x110, 0x111, 0x112, 0x113, 0x114}

func ioctl(fd int, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, arg); e != 0 {
		return e
	}
	return nil
}

func newInput() (Input, error) {
	fd, err := syscall.Open("/dev/uinput", syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	for _, ev := range []uintptr{evKey, evRel} {
		if err := ioctl(fd, uiSetEvbit, ev); err != nil {
			return nil, err
		}
	}
	for code := 1; code < 256; code++ {
		ioctl(fd, uiSetKeybit, uintptr(code))
	}
	for _, b := range linuxButtons {
		ioctl(fd, uiSetKeybit, uintptr(b))
	}
	for _, r := range []uintptr{relX, relY, relWhl, relHWheel} {
		ioctl(fd, uiSetRelbit, r)
	}
	// legacy struct uinput_user_dev: name[80], input_id{bustype, vendor, product, version}, ff_effects_max, abs[4][64]
	dev := make([]byte, 80+8+4+4*64*4)
	copy(dev, "Universal Pad")
	binary.LittleEndian.PutUint16(dev[80:], 0x06) // BUS_VIRTUAL
	binary.LittleEndian.PutUint16(dev[82:], 0x1209)
	binary.LittleEndian.PutUint16(dev[84:], 0x5250)
	binary.LittleEndian.PutUint16(dev[86:], 1)
	if _, err := syscall.Write(fd, dev); err != nil {
		return nil, err
	}
	if err := ioctl(fd, uiDevCreate, 0); err != nil {
		return nil, err
	}
	time.Sleep(300 * time.Millisecond) // let the desktop pick up the new device
	return &linuxInput{fd: fd}, nil
}

// canUseInput reports whether newInput can work without administrator rights.
func canUseInput() bool {
	return syscall.Access("/dev/uinput", 2 /* W_OK */) == nil
}

func (l *linuxInput) Name() string { return "Linux virtual mouse + keyboard (uinput)" }

var timevalSize = int(unsafe.Sizeof(syscall.Timeval{}))

func (l *linuxInput) emit(t, code uint16, value int32) {
	b := make([]byte, timevalSize+8)
	binary.LittleEndian.PutUint16(b[timevalSize:], t)
	binary.LittleEndian.PutUint16(b[timevalSize+2:], code)
	binary.LittleEndian.PutUint32(b[timevalSize+4:], uint32(value))
	syscall.Write(l.fd, b)
}

func (l *linuxInput) syn() { l.emit(evSyn, 0, 0) }

func (l *linuxInput) Move(dx, dy int) {
	if dx != 0 {
		l.emit(evRel, relX, int32(dx))
	}
	if dy != 0 {
		l.emit(evRel, relY, int32(dy))
	}
	l.syn()
}

func (l *linuxInput) Button(i int, down bool) {
	if i < 0 || i >= len(linuxButtons) {
		return
	}
	l.emit(evKey, linuxButtons[i], b2i(down))
	l.syn()
}

func (l *linuxInput) Scroll(wheel, pan int) {
	if wheel != 0 {
		l.emit(evRel, relWhl, int32(wheel))
	}
	if pan != 0 {
		l.emit(evRel, relHWheel, int32(pan))
	}
	l.syn()
}

func (l *linuxInput) Key(usage int, down bool) {
	if c := linuxCode(usage); c != 0 {
		l.emit(evKey, c, b2i(down))
		l.syn()
	}
}

func (l *linuxInput) Consumer(usage int) {
	if c, ok := ccLinux[usage]; ok {
		l.emit(evKey, c, 1)
		l.syn()
		l.emit(evKey, c, 0)
		l.syn()
	}
}

// Text types any language. Native Wayland apps need 'wtype'; X11 (and XWayland) apps are typed directly.
func (l *linuxInput) Text(s string) {
	if sess, ok := findSession(); ok && sess.wayland != "" {
		if typeWayland(s) == nil {
			return
		}
	}
	if err := typer.Type(s); err != nil {
		logf("  could not type %q: %v (Wayland desktops: install 'wtype')\n", s, err)
	}
}

func (l *linuxInput) Close() {
	ioctl(l.fd, uiDevDestroy, 0)
	syscall.Close(l.fd)
}

func b2i(b bool) int32 {
	if b {
		return 1
	}
	return 0
}
