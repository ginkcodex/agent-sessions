package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The desktop entry has to be named after the application id, claim its
// windows' X11 WM_CLASS (the program name), and reference a hyphen-free icon
// name matching the hicolor files. KDE's KIconLoader splits hyphenated icon
// names on '-' in the active theme before falling back to hicolor, so a name
// like "agent-sessions" can be hijacked by a theme icon named "agent".
func TestDesktopEntryMatchesLinuxAppID(t *testing.T) {
	if strings.Contains(linuxAppID, "-") {
		t.Fatalf("linuxAppID %q contains '-', which triggers KDE KIconLoader dash-fallback", linuxAppID)
	}
	path := filepath.Join("..", "..", "packaging", "linux", linuxAppID+".desktop")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no desktop entry named after the application id: %v", err)
	}
	lines := make(map[string]bool)
	for _, line := range strings.Split(string(data), "\n") {
		lines[strings.TrimSpace(line)] = true
	}
	for _, want := range []string{
		"StartupWMClass=" + linuxProgramName,
		"Icon=" + linuxAppID,
	} {
		if !lines[want] {
			t.Errorf("%s lacks %q", path, want)
		}
	}
}

// Linux packages must install pre-scaled PNGs into the standard hicolor theme
// under linuxAppID, rather than a single oversized PNG in legacy /usr/share/pixmaps.
func TestNfpmInstallsHicolorIcons(t *testing.T) {
	path := filepath.Join("..", "..", "packaging", "nfpm.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	text := string(data)
	if strings.Contains(text, "/usr/share/pixmaps/") {
		t.Errorf("%s still installs into legacy /usr/share/pixmaps/", path)
	}
	for _, size := range []int{16, 32, 48, 64, 128, 256, 512} {
		want := fmt.Sprintf("/usr/share/icons/hicolor/%dx%d/apps/%s.png", size, size, linuxAppID)
		if !strings.Contains(text, want) {
			t.Errorf("%s missing hicolor icon entry %q", path, want)
		}
	}
}
