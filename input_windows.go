//go:build windows

package main

import (
	"encoding/binary"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// Windows SendInput. INPUT is 40 bytes on 64-bit Windows: type @0, union @8.
type windowsInput struct{}

var (
	user32        = syscall.NewLazyDLL("user32.dll")
	procSendInput = user32.NewProc("SendInput")
)

const inputSize = 40

func newInput() (Input, error) {
	if err := procSendInput.Find(); err != nil {
		return nil, err
	}
	return &windowsInput{}, nil
}

func canUseInput() bool { return true }

func (w *windowsInput) Name() string { return "Windows SendInput" }

func mouseInput(flags, data uint32, dx, dy int32) []byte {
	b := make([]byte, inputSize)
	binary.LittleEndian.PutUint32(b[0:], 0) // INPUT_MOUSE
	binary.LittleEndian.PutUint32(b[8:], uint32(dx))
	binary.LittleEndian.PutUint32(b[12:], uint32(dy))
	binary.LittleEndian.PutUint32(b[16:], data)
	binary.LittleEndian.PutUint32(b[20:], flags)
	return b
}

func keyInput(vk, scan uint16, flags uint32) []byte {
	b := make([]byte, inputSize)
	binary.LittleEndian.PutUint32(b[0:], 1) // INPUT_KEYBOARD
	binary.LittleEndian.PutUint16(b[8:], vk)
	binary.LittleEndian.PutUint16(b[10:], scan)
	binary.LittleEndian.PutUint32(b[12:], flags)
	return b
}

func send(items ...[]byte) {
	if len(items) == 0 {
		return
	}
	buf := make([]byte, 0, len(items)*inputSize)
	for _, it := range items {
		buf = append(buf, it...)
	}
	procSendInput.Call(uintptr(len(items)), uintptr(unsafe.Pointer(&buf[0])), uintptr(inputSize))
}

const (
	keyExtended = 0x0001
	keyUp       = 0x0002
	keyUnicode  = 0x0004
	keyScancode = 0x0008
)

func (w *windowsInput) Move(dx, dy int) { send(mouseInput(0x0001, 0, int32(dx), int32(dy))) }

func (w *windowsInput) Button(i int, down bool) {
	flags := [5][2]uint32{{0x2, 0x4}, {0x8, 0x10}, {0x20, 0x40}, {0x80, 0x100}, {0x80, 0x100}}
	if i < 0 || i > 4 {
		return
	}
	f := flags[i][1]
	if down {
		f = flags[i][0]
	}
	var data uint32
	if i == 3 {
		data = 1
	} else if i == 4 {
		data = 2
	}
	send(mouseInput(f, data, 0, 0))
}

func (w *windowsInput) Scroll(wheel, pan int) {
	if wheel != 0 {
		send(mouseInput(0x0800, uint32(int32(wheel*120)), 0, 0))
	}
	if pan != 0 {
		send(mouseInput(0x1000, uint32(int32(pan*120)), 0, 0))
	}
}

func (w *windowsInput) Key(usage int, down bool) {
	code := linuxCode(usage)
	if code == 0 {
		return
	}
	flags := uint32(keyScancode)
	if !down {
		flags |= keyUp
	}
	if ext, ok := winExtended[code]; ok {
		code = ext
		flags |= keyExtended
	} else if code > 88 {
		return
	}
	send(keyInput(0, code, flags))
}

func (w *windowsInput) Consumer(usage int) {
	if vk, ok := ccWinVK[usage]; ok {
		send(keyInput(vk, 0, keyExtended), keyInput(vk, 0, keyExtended|keyUp))
	}
}

func (w *windowsInput) Text(s string) {
	var items [][]byte
	for _, u := range utf16.Encode([]rune(s)) {
		items = append(items, keyInput(0, u, keyUnicode), keyInput(0, u, keyUnicode|keyUp))
	}
	send(items...)
}

func (w *windowsInput) Close() {}
