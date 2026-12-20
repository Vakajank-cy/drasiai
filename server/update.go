package main

// The server keeps itself up to date: every few hours it asks GitHub for the newest release and,
// when nobody is playing, swaps in the new program and starts it again (Windows, Linux and Mac).

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const updateRepo = "Vakajank-cy/drasiai"

func assetName() string {
	switch runtime.GOOS {
	case "windows":
		return "DrasiaiServer-windows.exe"
	case "linux":
		return "DrasiaiServer-linux"
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return "DrasiaiServer-mac-arm64"
		}
		return "DrasiaiServer-mac-x64"
	}
	return ""
}

// newer reports whether version a is newer than b ("v1.10.0" > "1.9.2").
func newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parts(v string) [3]int {
	var out [3]int
	for i, s := range strings.SplitN(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".", 3) {
		n, _ := strconv.Atoi(strings.TrimFunc(s, func(r rune) bool { return r < '0' || r > '9' }))
		out[i] = n
	}
	return out
}

// latestAsset returns the newest version and the download address of this computer's server file.
func latestAsset() (string, string, error) {
	c := &http.Client{Timeout: 30 * time.Second}
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/"+updateRepo+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "DrasiaiServer/"+version)
	resp, err := c.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", fmt.Errorf("GitHub %d", resp.StatusCode)
	}
	var rel struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", "", err
	}
	for _, a := range rel.Assets {
		if a.Name == assetName() {
			return rel.Tag, a.URL, nil
		}
	}
	return rel.Tag, "", nil
}

// selfUpdate downloads the new server next to this one, swaps the files and starts it.
// It returns only if something went wrong (on success the program exits).
func selfUpdate(url string, closeServer func()) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	c := &http.Client{Timeout: 10 * time.Minute}
	resp, err := c.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download %d", resp.StatusCode)
	}
	tmp := exe + ".new"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, resp.Body)
	f.Close()
	if err != nil || n < 1<<20 {
		os.Remove(tmp)
		return fmt.Errorf("download incomplete (%d bytes): %v", n, err)
	}
	// check that the new file runs and is really newer
	out, err := exec.Command(tmp, "-version").Output()
	if err != nil || !strings.Contains(string(out), "Drasiai server") {
		os.Remove(tmp)
		return fmt.Errorf("the new server does not start: %v", err)
	}
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil { // Windows allows renaming a running program
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Rename(old, exe)
		return err
	}
	closeServer() // free the port for the new server
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		os.Rename(old, exe)
		return err
	}
	log.Printf("updated to %s, the new server is running (pid %d)", strings.TrimSpace(string(out)), cmd.Process.Pid)
	os.Exit(0)
	return nil
}

// updateLoop checks for a new version every 6 hours and updates when no room is being played.
func (s *Server) updateLoop(closeServer func()) {
	if os.Getenv("DRASIAI_NO_UPDATE") != "" || assetName() == "" {
		return
	}
	// tidy up after the previous update
	if exe, err := os.Executable(); err == nil {
		os.Remove(exe + ".old")
	}
	time.Sleep(2 * time.Minute)
	for {
		tag, url, err := latestAsset()
		switch {
		case err != nil:
			log.Printf("update check: %v", err)
		case url != "" && newer(tag, version):
			if s.hub.Active() == 0 {
				log.Printf("updating %s -> %s", version, tag)
				if err := selfUpdate(url, closeServer); err != nil {
					log.Printf("update failed: %v", err)
				}
			} else {
				log.Printf("%s is ready, waiting until nobody is playing", tag)
				time.Sleep(10 * time.Minute)
				continue
			}
		}
		time.Sleep(6 * time.Hour)
	}
}
