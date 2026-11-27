//go:build darwin

package main

import (
	"time"
	"unicode/utf16"

	"github.com/ebitengine/purego"
)

// macOS Quartz events (via purego: no C compiler needed). Needs the Accessibility permission.
type macInput struct {
	held     int    // mouse buttons held
	flags    uint64 // modifier flags
	lastDown time.Time
	lastBtn  int
	clicks   int64
	media    func(key int, down bool)
}

type cgPoint struct{ X, Y float64 }

var (
	cgEventCreate                   func(uintptr) uintptr
	cgEventGetLocation              func(uintptr) cgPoint
	cgEventCreateMouseEvent         func(uintptr, uint32, cgPoint, uint32) uintptr
	cgEventCreateScrollWheelEvent2  func(uintptr, uint32, uint32, int32, int32, int32) uintptr
	cgEventCreateKeyboardEvent      func(uintptr, uint16, bool) uintptr
	cgEventKeyboardSetUnicodeString func(uintptr, uint64, *uint16)
	cgEventSetFlags                 func(uintptr, uint64)
	cgEventSetIntegerValueField     func(uintptr, uint32, int64)
	cgEventPost                     func(uint32, uintptr)
	cfRelease                       func(uintptr)
)

func newInput() (Input, error) {
	as, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	purego.RegisterLibFunc(&cgEventCreate, as, "CGEventCreate")
	purego.RegisterLibFunc(&cgEventGetLocation, as, "CGEventGetLocation")
	purego.RegisterLibFunc(&cgEventCreateMouseEvent, as, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&cgEventCreateScrollWheelEvent2, as, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&cgEventCreateKeyboardEvent, as, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&cgEventKeyboardSetUnicodeString, as, "CGEventKeyboardSetUnicodeString")
	purego.RegisterLibFunc(&cgEventSetFlags, as, "CGEventSetFlags")
	purego.RegisterLibFunc(&cgEventSetIntegerValueField, as, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&cgEventPost, as, "CGEventPost")
	purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
	m := &macInput{lastBtn: -1}
	m.media = initMediaKeys()
	return m, nil
}

// Media keys are "system defined" NSEvents: built through the Objective-C runtime.
func initMediaKeys() func(int, bool) {
	objc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		return nil
	}
	var getClass func(string) uintptr
	var selName func(string) uintptr
	var makeEvent func(cls, sel uintptr, typ uint64, loc cgPoint, flags uint64, ts float64, win int64, ctx uintptr, sub int16, d1, d2 int64) uintptr
	var toCG func(obj, sel uintptr) uintptr
	purego.RegisterLibFunc(&getClass, objc, "objc_getClass")
	purego.RegisterLibFunc(&selName, objc, "sel_registerName")
	purego.RegisterLibFunc(&makeEvent, objc, "objc_msgSend")
	purego.RegisterLibFunc(&toCG, objc, "objc_msgSend")
	cls := getClass("NSEvent")
	selMake := selName("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:")
	selCG := selName("CGEvent")
	return func(key int, down bool) {
		flags := uint64(0xB00)
		if down {
			flags = 0xA00
		}
		ev := makeEvent(cls, selMake, 14, cgPoint{}, flags, 0, 0, 0, 8, int64(key<<16)|int64(flags), -1)
		if ev != 0 {
			cgEventPost(0, toCG(ev, selCG))
		}
	}
}

func canUseInput() bool { return true }

func (m *macInput) Name() string { return "macOS Quartz events" }

func (m *macInput) post(ev uintptr) {
	if ev != 0 {
		cgEventPost(0, ev)
		cfRelease(ev)
	}
}

func (m *macInput) pos() cgPoint {
	e := cgEventCreate(0)
	p := cgEventGetLocation(e)
	cfRelease(e)
	return p
}

func (m *macInput) Move(dx, dy int) {
	p := m.pos()
	p.X += float64(dx)
	p.Y += float64(dy)
	if p.X < 0 {
		p.X = 0
	}
	if p.Y < 0 {
		p.Y = 0
	}
	t, b := uint32(5), uint32(0) // mouse moved
	switch {
	case m.held&1 != 0:
		t, b = 6, 0 // left dragged
	case m.held&2 != 0:
		t, b = 7, 1 // right dragged
	case m.held != 0:
		t, b = 27, 2 // other dragged
	}
	ev := cgEventCreateMouseEvent(0, t, p, b)
	cgEventSetIntegerValueField(ev, 4, int64(dx)) // delta X (games / 3D apps)
	cgEventSetIntegerValueField(ev, 5, int64(dy))
	m.post(ev)
}

func (m *macInput) Button(i int, down bool) {
	types := [5][3]uint32{{1, 2, 0}, {3, 4, 1}, {25, 26, 2}, {25, 26, 3}, {25, 26, 4}}
	if i < 0 || i > 4 {
		return
	}
	if down {
		if time.Since(m.lastDown) < 450*time.Millisecond && m.lastBtn == i {
			m.clicks++
		} else {
			m.clicks = 1
		}
		m.lastDown, m.lastBtn = time.Now(), i
		m.held |= 1 << i
	} else {
		m.held &^= 1 << i
	}
	t := types[i][1]
	if down {
		t = types[i][0]
	}
	ev := cgEventCreateMouseEvent(0, t, m.pos(), types[i][2])
	cgEventSetIntegerValueField(ev, 1, m.clicks) // click state: makes double-clicks work
	m.post(ev)
}

func (m *macInput) Scroll(wheel, pan int) {
	m.post(cgEventCreateScrollWheelEvent2(0, 1, 2, int32(wheel), int32(-pan), 0))
}

func (m *macInput) Key(usage int, down bool) {
	if f, ok := macModFlags[usage]; ok {
		if down {
			m.flags |= f
		} else {
			m.flags &^= f
		}
	}
	code, ok := macKeys[usage]
	if !ok {
		return
	}
	ev := cgEventCreateKeyboardEvent(0, code, down)
	cgEventSetFlags(ev, m.flags)
	m.post(ev)
}

func (m *macInput) Consumer(usage int) {
	if key, ok := ccMacNX[usage]; ok && m.media != nil {
		m.media(key, true)
		m.media(key, false)
	}
}

func (m *macInput) Text(s string) {
	units := utf16.Encode([]rune(s))
	for i := 0; i < len(units); i += 20 {
		end := i + 20
		if end > len(units) {
			end = len(units)
		}
		chunk := units[i:end]
		for _, down := range []bool{true, false} {
			ev := cgEventCreateKeyboardEvent(0, 0, down)
			cgEventKeyboardSetUnicodeString(ev, uint64(len(chunk)), &chunk[0])
			m.post(ev)
		}
	}
}

func (m *macInput) Close() {}
