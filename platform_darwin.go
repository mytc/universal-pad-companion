//go:build darwin

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func setupConsole(background bool) {}
func pause(background bool)        {}

func needsAdminToInstall() bool     { return false }
func relaunchAsAdmin(args []string) {}
func inputHelp() string {
	return "Allow Universal Pad (or Terminal) in System Settings → Privacy & Security → Accessibility."
}
func firewallWarnings(port int) []string { return nil }
func platformTips() []string {
	return []string{"Mac: allow it in System Settings → Privacy & Security → Accessibility,",
		"     or the cursor will not move."}
}

var (
	appDir    = filepath.Join(home(), "Library", "Application Support", "UniversalPad")
	plistPath = filepath.Join(home(), "Library", "LaunchAgents", "com.tckuan.universalpad.plist")
)

func installedPath() string { return filepath.Join(appDir, "universalpad") }

func autostartInstalled() bool { _, err := os.Stat(plistPath); return err == nil }

func installAutostart(pin string, port int, name string) {
	me, _ := os.Executable()
	os.MkdirAll(appDir, 0755)
	target := filepath.Join(appDir, "universalpad")
	if me != target {
		in, err := os.Open(me)
		if err == nil {
			tmp := target + ".new"
			out, err2 := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
			if err2 == nil {
				io.Copy(out, in)
				out.Close()
				os.Rename(tmp, target)
			}
			in.Close()
		}
	}
	args := []string{target, "--background", "--pin", pin, "--port", fmt.Sprint(port), "--name", name}
	var items strings.Builder
	for _, a := range args {
		items.WriteString("<string>" + xmlEscape(a) + "</string>")
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Label</key><string>com.tckuan.universalpad</string>
<key>ProgramArguments</key><array>` + items.String() + `</array>
<key>RunAtLoad</key><true/><key>KeepAlive</key><true/>
</dict></plist>
`
	os.MkdirAll(filepath.Dir(plistPath), 0755)
	os.WriteFile(plistPath, []byte(plist), 0644)
	exec.Command("launchctl", "unload", plistPath).Run()
	exec.Command("launchctl", "load", plistPath).Run()
	fmt.Println("\nDone! Universal Pad now runs in the background and starts when you log in.")
	fmt.Println("Allow it in System Settings → Privacy & Security → Accessibility if the cursor does not move.")
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func uninstallAutostart() {
	exec.Command("launchctl", "unload", plistPath).Run()
	os.Remove(plistPath)
	fmt.Println("Automatic start removed.")
}

func stopOldHint() string { return "pkill -f universalpad" }

func installHint() string { return "./UniversalPad-mac --install" }
