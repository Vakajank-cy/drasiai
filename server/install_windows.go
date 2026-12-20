//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// installOverOld: when this server is started from somewhere else (for example Downloads) and an
// installed server exists in %LOCALAPPDATA%\Programs\Drasiai, it stops the old one, puts itself there
// and starts it. So updating by hand is just: download the new file and double-click it.
func installOverOld() bool {
	if len(os.Args) > 1 {
		return false
	}
	self, err := os.Executable()
	if err != nil {
		return false
	}
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Drasiai")
	target := filepath.Join(dir, "DrasiaiServer.exe")
	if _, err := os.Stat(target); err != nil || strings.EqualFold(filepath.Clean(self), filepath.Clean(target)) {
		return false
	}
	hide := &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	kill := exec.Command("taskkill", "/F", "/IM", "DrasiaiServer.exe", "/FI", fmt.Sprintf("PID ne %d", os.Getpid()))
	kill.SysProcAttr = hide
	_ = kill.Run()
	var copyErr error
	for i := 0; i < 20; i++ { // the old program may need a moment to let go of its file
		time.Sleep(500 * time.Millisecond)
		if copyErr = copyFile(self, target); copyErr == nil {
			break
		}
	}
	if copyErr != nil {
		log.Printf("install: %v", copyErr)
		return false
	}
	cmd := exec.Command(target, "-port", "8700")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		log.Printf("install start: %v", err)
		return false
	}
	log.Printf("installed %s to %s and started it", version, target)
	return true
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, b, 0o755); err != nil {
		return err
	}
	old := dst + ".old"
	os.Remove(old)
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, old); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return os.Rename(tmp, dst)
}
