//go:build linux

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

const (
	service   = "universalpad"
	unitPath  = "/etc/systemd/system/" + service + ".service"
	binTarget = "/opt/universalpad/universalpad"
)

func setupConsole(background bool) {}
func pause(background bool)        {}

func needsAdminToInstall() bool { return os.Geteuid() != 0 }

// relaunchAsAdmin runs this program again through sudo (asks for the password once).
func relaunchAsAdmin(args []string) {
	sudo, err := exec.LookPath("sudo")
	if err != nil {
		fmt.Println("Please run it as root (sudo was not found).")
		os.Exit(1)
	}
	me, _ := os.Executable()
	syscall.Exec(sudo, append([]string{"sudo", me}, args...), os.Environ())
	fmt.Println("Could not start sudo.")
	os.Exit(1)
}

func inputHelp() string {
	return "On Linux it needs administrator rights: run it again and enter your password when asked\n" +
		"(or: sudo ./universalpad-linux)."
}

func run(name string, args ...string) string {
	out, _ := exec.Command(name, args...).CombinedOutput()
	return string(out)
}

func have(name string) bool { _, err := exec.LookPath(name); return err == nil }

func firewallWarnings(port int) []string {
	var tips []string
	if have("ufw") {
		out := run("ufw", "status")
		if strings.Contains(out, "Status: active") && !strings.Contains(out, fmt.Sprint(port)) {
			tips = append(tips, fmt.Sprintf("The ufw firewall blocks the phone. Fix:  sudo ufw allow %d/udp", port))
		}
	}
	if have("firewall-cmd") && strings.TrimSpace(run("firewall-cmd", "--state")) == "running" &&
		strings.TrimSpace(run("firewall-cmd", fmt.Sprintf("--query-port=%d/udp", port))) != "yes" {
		tips = append(tips, fmt.Sprintf("firewalld blocks the phone. Fix:  sudo firewall-cmd --permanent --add-port=%d/udp && sudo firewall-cmd --reload", port))
	}
	return tips
}

func openFirewall(port int) {
	if have("ufw") && strings.Contains(run("ufw", "status"), "Status: active") {
		run("ufw", "allow", fmt.Sprintf("%d/udp", port))
		fmt.Printf("Opened UDP port %d in the ufw firewall.\n", port)
	}
	if have("firewall-cmd") && strings.TrimSpace(run("firewall-cmd", "--state")) == "running" {
		run("firewall-cmd", "--permanent", fmt.Sprintf("--add-port=%d/udp", port))
		run("firewall-cmd", "--reload")
		fmt.Printf("Opened UDP port %d in firewalld.\n", port)
	}
}

func platformTips() []string { return nil }

func installedPath() string { return binTarget }

func autostartInstalled() bool { _, err := os.Stat(unitPath); return err == nil }

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	out.Close()
	return os.Rename(tmp, dst) // works even while the old copy is running
}

func installAutostart(pin string, port int, name string) {
	me, _ := os.Executable()
	os.MkdirAll("/opt/universalpad", 0755)
	if me != binTarget {
		if err := copyFile(me, binTarget); err != nil {
			fmt.Println("Could not copy the program:", err)
			os.Exit(1)
		}
	}
	unit := fmt.Sprintf(`[Unit]
Description=Universal Pad companion
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=%s --background --pin %s --port %d --name "%s"
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
`, binTarget, pin, port, strings.ReplaceAll(name, `"`, ""))
	if err := os.WriteFile(unitPath, []byte(unit), 0644); err != nil {
		fmt.Println("Could not set up automatic start:", err)
		os.Exit(1)
	}
	run("systemctl", "daemon-reload")
	run("systemctl", "enable", service)
	run("systemctl", "restart", service)
	openFirewall(port)
	fmt.Println("\nDone! Universal Pad now runs in the background and starts with the computer.")
}

func uninstallAutostart() {
	if os.Geteuid() != 0 {
		relaunchAsAdmin([]string{"--uninstall"})
	}
	run("systemctl", "disable", "--now", service)
	os.Remove(unitPath)
	os.Remove(binTarget)
	run("systemctl", "daemon-reload")
	fmt.Println("Automatic start removed.")
}

func stopOldHint() string {
	return "pkill -f universalpad   (use sudo pkill -f universalpad if it was started with sudo)"
}

func installHint() string { return "./universalpad-linux --install   (asks for your password once)" }
