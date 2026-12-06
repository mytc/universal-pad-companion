//go:build windows

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// The .exe is built as a Windows GUI program (no console), so the background copy is invisible.
// When opened normally it creates its own console window for the questions and the PIN.

var (
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procAttachConsole = kernel32.NewProc("AttachConsole")
	procAllocConsole  = kernel32.NewProc("AllocConsole")
	ownConsole        bool
)

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func setupConsole(background bool) {
	if background {
		return
	}
	// Started from cmd / PowerShell: use that window. Double-clicked: open a new one.
	if r, _, _ := procAttachConsole.Call(uintptr(^uint32(0))); r == 0 {
		procAllocConsole.Call()
		ownConsole = true
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = f
	}
}

// pause keeps a double-clicked window open so the message can be read.
func pause(background bool) {
	if background || !ownConsole {
		return
	}
	fmt.Print("\nPress Enter to close this window.")
	bufio.NewReader(os.Stdin).ReadString('\n')
}

func needsAdminToInstall() bool     { return false }
func relaunchAsAdmin(args []string) {}
func inputHelp() string             { return "" }
func firewallWarnings(port int) []string {
	return nil
}
func platformTips() []string {
	return []string{"Windows: if asked, allow Universal Pad on Private networks."}
}

func installDir() string {
	d := os.Getenv("LOCALAPPDATA")
	if d == "" {
		d = home()
	}
	return filepath.Join(d, "UniversalPad")
}

func hidden(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd
}

func installedPath() string { return filepath.Join(installDir(), "UniversalPad.exe") }

func autostartInstalled() bool {
	return hidden(exec.Command("reg", "query", runKey, "/v", "UniversalPad")).Run() == nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func installAutostart(pin string, port int, name string) {
	me, _ := os.Executable()
	dir := installDir()
	os.MkdirAll(dir, 0755)
	target := filepath.Join(dir, "UniversalPad.exe")
	if !strings.EqualFold(me, target) {
		stopBackground()
		if err := copyFile(me, target); err != nil {
			fmt.Println("Could not copy the program:", err)
			return
		}
	}
	args := []string{"--background", "--pin", pin, "--port", fmt.Sprint(port), "--name", name}
	cmdline := fmt.Sprintf(`"%s" --background --pin %s --port %d --name "%s"`, target, pin, port, strings.ReplaceAll(name, `"`, ""))
	if err := hidden(exec.Command("reg", "add", runKey, "/v", "UniversalPad", "/t", "REG_SZ", "/d", cmdline, "/f")).Run(); err != nil {
		fmt.Println("Could not set up automatic start:", err)
		return
	}
	hidden(exec.Command(target, args...)).Start() // start now, without a window
	fmt.Println("\nDone! Universal Pad now runs in the background and starts when you sign in.")
	fmt.Println("If Windows asks, allow Universal Pad on Private networks.")
}

// stopBackground ends the background copy (not this one).
func stopBackground() {
	hidden(exec.Command("taskkill", "/F", "/FI", "IMAGENAME eq UniversalPad.exe", "/FI", fmt.Sprintf("PID ne %d", os.Getpid()))).Run()
}

func uninstallAutostart() {
	hidden(exec.Command("reg", "delete", runKey, "/v", "UniversalPad", "/f")).Run()
	stopBackground()
	fmt.Println("Automatic start removed.")
}

func stopOldHint() string { return "Task Manager → end \"UniversalPad\"" }

func installHint() string {
	return "close this window, delete .universalpad_config in your user folder, open the file again and answer Yes"
}
