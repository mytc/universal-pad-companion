package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const sessionTimeout = 6 * time.Second

type failInfo struct {
	count int
	until time.Time
}

// Server speaks the Wi-Fi protocol of the Android app (see DESIGN.md):
//
//	RMOUSE? → RMOUSE! name    H pin phone → OK name | NO | WAIT
//	M dx dy wheel pan    S seq buttons mods k1..k6    C usage    T text    P (→ P)    Q
type Server struct {
	in      Input
	port    int
	pin     string
	name    string
	session *net.UDPAddr
	last    time.Time
	seq     int
	btns    int
	mods    int
	keys    map[int]bool
	fails   map[string]failInfo
	log     func(format string, a ...any)
}

func now() string { return time.Now().Format("15:04:05") }

// apply brings buttons / keys to the given state (the phone always sends the full state).
func (s *Server) apply(btns, mods int, keys map[int]bool) {
	for i := 0; i < 5; i++ {
		bit := 1 << i
		if btns&bit != s.btns&bit {
			s.in.Button(i, btns&bit != 0)
		}
	}
	s.btns = btns
	for k := range s.keys {
		if !keys[k] {
			s.in.Key(k, false)
		}
	}
	for i := 0; i < 8; i++ {
		bit := 1 << i
		if mods&bit != s.mods&bit {
			s.in.Key(0xE0+i, mods&bit != 0)
		}
	}
	s.mods = mods
	for k := range keys {
		if !s.keys[k] {
			s.in.Key(k, true)
		}
	}
	s.keys = keys
}

func (s *Server) end(reason string) {
	if s.session == nil {
		return
	}
	s.apply(0, 0, map[int]bool{})
	s.log("%s  Disconnected (%s)\n", now(), reason)
	s.session = nil
}

func sameAddr(a, b *net.UDPAddr) bool {
	return a != nil && b != nil && a.IP.Equal(b.IP) && a.Port == b.Port
}

func atoi(s string) int {
	v, err := strconv.Atoi(s)
	if err != nil {
		panic(err) // caught in handle: malformed packet
	}
	return v
}

func (s *Server) handle(conn *net.UDPConn, data []byte, addr *net.UDPAddr) {
	defer func() { recover() }() // ignore malformed packets
	msg := string(data)
	reply := func(r string) { conn.WriteToUDP([]byte(r), addr) }
	if strings.HasPrefix(msg, "VER?") { // which version is running (1.0 did not answer this)
		reply("VER " + version)
		return
	}
	if strings.HasPrefix(msg, "RMOUSE?") {
		reply("RMOUSE! " + s.name)
		return
	}
	if len(msg) == 0 {
		return
	}
	cmd, rest := msg[:1], ""
	if len(msg) > 2 {
		rest = msg[2:]
	}
	if cmd == "H" {
		parts := strings.SplitN(rest, " ", 2)
		ip := addr.IP.String()
		f := s.fails[ip]
		if time.Now().Before(f.until) {
			reply("WAIT")
			return
		}
		if parts[0] != s.pin {
			f.count++
			if f.count >= 5 {
				f = failInfo{0, time.Now().Add(30 * time.Second)}
			}
			s.fails[ip] = f
			reply("NO")
			s.log("%s  Wrong PIN from %s\n", now(), ip)
			return
		}
		delete(s.fails, ip)
		if s.session != nil && !sameAddr(s.session, addr) {
			conn.WriteToUDP([]byte("BYE"), s.session)
			s.end("another phone connected")
		}
		if !sameAddr(s.session, addr) {
			phone := ip
			if len(parts) > 1 {
				phone = parts[1]
			}
			s.log("%s  Connected: %s (%s)\n", now(), phone, ip)
		}
		s.session, s.last, s.seq = addr, time.Now(), 0
		s.btns, s.mods, s.keys = 0, 0, map[int]bool{}
		reply("OK " + s.name)
		return
	}
	if !sameAddr(s.session, addr) {
		return // not paired with the PIN
	}
	s.last = time.Now()
	switch cmd {
	case "M":
		f := strings.Fields(rest)
		dx, dy, w, p := atoi(f[0]), atoi(f[1]), atoi(f[2]), atoi(f[3])
		if dx != 0 || dy != 0 {
			s.in.Move(dx, dy)
		}
		if w != 0 || p != 0 {
			s.in.Scroll(w, p)
		}
	case "S":
		f := strings.Fields(rest)
		seq := atoi(f[0])
		if seq < s.seq {
			return // out-of-date state packet
		}
		s.seq = seq
		keys := map[int]bool{}
		for i := 3; i < len(f) && i < 9; i++ {
			keys[atoi(f[i])] = true
		}
		s.apply(atoi(f[1]), atoi(f[2]), keys)
	case "C":
		s.in.Consumer(atoi(strings.TrimSpace(rest)))
	case "T":
		s.in.Text(rest)
	case "P":
		reply("P")
	case "Q":
		s.end("phone disconnected")
	}
}

// Run listens until Ctrl+C / termination.
func (s *Server) Run() error {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: s.port})
	if err != nil {
		return fmt.Errorf("cannot listen on UDP port %d (%v); is Universal Pad already running?", s.port, err)
	}
	defer conn.Close()
	s.keys = map[int]bool{}
	s.fails = map[string]failInfo{}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		if s.session != nil {
			conn.WriteToUDP([]byte("BYE"), s.session)
		}
		s.end("receiver stopped")
		s.in.Close()
		os.Exit(0)
	}()

	buf := make([]byte, 4096)
	for {
		conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, addr, err := conn.ReadFromUDP(buf)
		if err == nil {
			s.handle(conn, buf[:n], addr)
		} else {
			var ne net.Error
			if !(errors.As(err, &ne) && ne.Timeout()) {
				time.Sleep(50 * time.Millisecond) // e.g. Windows "connection reset" after a phone left
			}
		}
		if s.session != nil && time.Since(s.last) > sessionTimeout {
			s.end("timed out")
		}
	}
}
