// Universal Pad companion: lets the Universal Pad Android app control this computer over Wi-Fi.
// One file, nothing to install. The first time it asks whether to start automatically.
package main

import (
	"bufio"
	"crypto/rand"
	"flag"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultPort = 50505

var version = "1.2"

func logf(format string, a ...any) { fmt.Printf(format, a...) }

func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

func loadPin(newPin bool) string {
	path := filepath.Join(home(), ".universalpad_pin")
	if !newPin {
		if b, err := os.ReadFile(path); err == nil {
			p := strings.TrimSpace(string(b))
			if len(p) == 4 && strings.Trim(p, "0123456789") == "" {
				return p
			}
		}
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(10000))
	p := fmt.Sprintf("%04d", n.Int64())
	os.WriteFile(path, []byte(p), 0600)
	return p
}

func localIPs() []string {
	var out []string
	if c, err := net.Dial("udp4", "10.255.255.255:1"); err == nil { // no packet is sent
		out = append(out, c.LocalAddr().(*net.UDPAddr).IP.String())
		c.Close()
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
			ip := ipn.IP.String()
			private := ipn.IP.IsPrivate()
			seen := false
			for _, o := range out {
				seen = seen || o == ip
			}
			if !seen && private && !strings.HasPrefix(ip, "172.17.") && !strings.HasPrefix(ip, "10.0.3.") {
				out = append(out, ip)
			}
		}
	}
	if len(out) == 0 {
		return []string{"(unknown)"}
	}
	return out
}

// alreadyRunning: does a companion already answer on this computer (e.g. the background copy)?
func alreadyRunning(port int) bool {
	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return false
	}
	defer c.Close()
	c.Write([]byte("RMOUSE?"))
	c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 512)
	n, err := c.Read(buf)
	return err == nil && strings.HasPrefix(string(buf[:n]), "RMOUSE!")
}

// runningVersion asks the copy running on this computer for its version ("1.0" if it doesn't answer).
func runningVersion(port int) string {
	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return ""
	}
	defer c.Close()
	c.Write([]byte("VER?"))
	c.SetReadDeadline(time.Now().Add(600 * time.Millisecond))
	buf := make([]byte, 64)
	n, err := c.Read(buf)
	if err != nil || !strings.HasPrefix(string(buf[:n]), "VER ") {
		return "1.0"
	}
	return strings.TrimSpace(string(buf[4:n]))
}

func testMode(target string, port int) {
	dest := "255.255.255.255"
	if target != "" {
		dest = target
	}
	fmt.Printf("Asking %s (UDP %d)…\n", dest, port)
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	defer c.Close()
	addr := &net.UDPAddr{IP: net.ParseIP(dest), Port: port}
	seen := map[string]bool{}
	buf := make([]byte, 512)
	end := time.Now().Add(3 * time.Second)
	for time.Now().Before(end) {
		c.WriteToUDP([]byte("RMOUSE?"), addr)
		c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, from, err := c.ReadFromUDP(buf)
		if err == nil && strings.HasPrefix(string(buf[:n]), "RMOUSE!") && !seen[from.IP.String()] {
			seen[from.IP.String()] = true
			fmt.Printf("  answered: %s  (%s)\n", from.IP, strings.TrimSpace(string(buf[7:n])))
		}
	}
	if len(seen) == 0 {
		fmt.Println("No answer. Is Universal Pad running on the computer? Is a firewall blocking UDP", port, "?")
		fmt.Println("Are both on the same network (not a guest Wi-Fi)?")
	}
}

func showConnectInfo(name, pin string) {
	fmt.Printf("\n  Computer : %s\n  IP       : %s\n  PIN      : %s\n", name, strings.Join(localIPs(), ", "), pin)
	fmt.Println("\nOn the phone: Wi-Fi → Search for computers → enter the PIN → Use.")
}

func askYes(question string) bool {
	fmt.Print(question + " [Y/n] ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		fmt.Println()
		return false
	}
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "" || a == "y" || a == "yes"
}

func isInteractive() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

var configPath = filepath.Join(home(), ".universalpad_config")

func main() {
	port := flag.Int("port", defaultPort, "UDP port")
	pinFlag := flag.String("pin", "", "use this 4-digit PIN instead of the saved one")
	newPin := flag.Bool("new-pin", false, "make a new PIN")
	hostname, _ := os.Hostname()
	name := flag.String("name", hostname, "computer name shown on the phone")
	test := flag.Bool("test", false, "check whether a companion answers (optionally followed by an IP)")
	install := flag.Bool("install", false, "start automatically with the computer")
	uninstall := flag.Bool("uninstall", false, "stop starting automatically")
	noAsk := flag.Bool("no-ask", false, "don't ask about starting automatically")
	background := flag.Bool("background", false, "run silently (used by automatic start)")
	dryRun := flag.Bool("dry-run", false, "print events instead of controlling the computer")
	typeText := flag.String("type", "", "type this text into the focused window after 2 s (checks typing of other languages)")
	flag.Parse()

	setupConsole(*background)
	defer pause(*background)

	if *typeText != "" {
		time.Sleep(2 * time.Second)
		if err := typeOnly(*typeText); err != nil {
			fmt.Println("Typing failed:", err)
			os.Exit(1)
		}
		fmt.Println("Typed.")
		return
	}
	if *test {
		testMode(flag.Arg(0), *port)
		return
	}
	if *uninstall {
		uninstallAutostart()
		return
	}
	pin := *pinFlag
	if pin == "" {
		pin = loadPin(*newPin)
	}
	same := []string{"--pin", pin, "--port", fmt.Sprint(*port), "--name", *name}

	if *install {
		if needsAdminToInstall() {
			fmt.Println("Setting up automatic start needs your password once.")
			relaunchAsAdmin(append([]string{"--install"}, same...))
		}
		installAutostart(pin, *port, *name)
		showConnectInfo(*name, pin)
		fmt.Println("You can close this window.")
		return
	}

	if !*background {
		// A different (older or newer) copy is set up to start automatically: offer to replace it.
		if autostartInstalled() && installedDiffers() && isInteractive() && !*noAsk {
			fmt.Println("Universal Pad is set up on this computer, but with a different version.")
			if askYes("Update it to this version?") {
				if needsAdminToInstall() {
					fmt.Println("This needs your password once.")
					relaunchAsAdmin(append([]string{"--install"}, same...))
				}
				installAutostart(pin, *port, *name)
				showConnectInfo(*name, pin)
				fmt.Println("You can close this window.")
				return
			}
		}
		if alreadyRunning(*port) {
			if rv := runningVersion(*port); rv != version {
				fmt.Printf("An older Universal Pad (version %s) is running on this computer. This file is version %s.\n\n", rv, version)
				if autostartInstalled() && isInteractive() && !*noAsk {
					if askYes("Replace it with this version?") {
						if needsAdminToInstall() {
							fmt.Println("This needs your password once.")
							relaunchAsAdmin(append([]string{"--install"}, same...))
						}
						installAutostart(pin, *port, *name)
						showConnectInfo(*name, pin)
						fmt.Println("You can close this window.")
					}
					return
				}
				fmt.Println("It is running in another window or terminal: close it there (or press Ctrl+C in it),")
				fmt.Println("then open this file again. Or stop it with:  " + stopOldHint())
				return
			}
			msg := "Universal Pad " + version + " is already running on this computer"
			if autostartInstalled() {
				msg += " and starts automatically"
			}
			fmt.Println(msg + ".")
			showConnectInfo(*name, pin)
			if autostartInstalled() {
				fmt.Println("(To stop starting automatically, run it with --uninstall)")
			}
			return
		}
		interactive := isInteractive() && !*noAsk
		// Ask until set up, unless the user said No. (1.0/1.1 remembered "asked" even when the
		// setup failed or was cancelled, so their old config file is ignored on purpose.)
		cfg, _ := os.ReadFile(configPath)
		declined := strings.Contains(string(cfg), "autostart=no")
		if interactive && !autostartInstalled() && !declined {
			fmt.Print("Welcome to Universal Pad (Wi-Fi companion " + version + ").\n\n")
			yes := askYes("Start Universal Pad automatically every time this computer starts?")
			if !yes {
				os.WriteFile(configPath, []byte("autostart=no\n"), 0644)
			}
			if yes {
				if needsAdminToInstall() {
					fmt.Println("This needs your password once.")
					relaunchAsAdmin(append([]string{"--install"}, same...))
				}
				installAutostart(pin, *port, *name)
				showConnectInfo(*name, pin)
				fmt.Println("You can close this window.")
				return
			}
			fmt.Print("OK. It runs now while this window stays open (automatic start: run it with --install).\n\n")
		}
		if !canUseInput() && interactive && !*dryRun {
			fmt.Println("Controlling the mouse on Linux needs your password.")
			relaunchAsAdmin(append([]string{"--no-ask"}, same...))
		}
	}

	var in Input
	var err error
	if *dryRun {
		in = dryInput{}
	} else {
		in, err = newInput()
	}
	if err != nil {
		fmt.Println("Cannot control the mouse / keyboard:", err)
		fmt.Println(inputHelp())
		os.Exit(1)
	}
	if !*background {
		fmt.Println(strings.Repeat("=", 46))
		fmt.Println(" Universal Pad companion " + version)
		fmt.Println(strings.Repeat("=", 46))
		fmt.Printf(" Computer : %s\n IP       : %s\n PIN      : %s\n Input    : %s\n", *name, strings.Join(localIPs(), ", "), pin, in.Name())
		fmt.Println(strings.Repeat("-", 46))
		for _, tip := range firewallWarnings(*port) {
			fmt.Println(" ! " + tip)
		}
		for _, tip := range platformTips() {
			fmt.Println(" " + tip)
		}
		if !autostartInstalled() {
			fmt.Println(" Not set to start with the computer: it works while this window is open.")
			fmt.Println(" To start automatically:  " + installHint())
		}
		fmt.Println(" Waiting for the phone… (close this window or Ctrl+C to stop)")
		fmt.Println()
	}
	srv := &Server{in: in, port: *port, pin: pin, name: *name, log: logf}
	if err := srv.Run(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
