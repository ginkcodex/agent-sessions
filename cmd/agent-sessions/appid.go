package main

// linuxAppID is the GTK application id, desktop entry basename
// (packaging/linux/<linuxAppID>.desktop), hicolor icon name, and Wayland
// xdg_toplevel app_id. Keeping it reverse-DNS with no hyphens avoids KDE's
// KIconLoader dash-fallback (which truncates names like "agent-sessions" to
// "agent" in the active icon theme before falling back to hicolor). Without
// an explicit id Wails derives "org.wails.agent_sessions", which matches no
// desktop entry.
const linuxAppID = "io.github.ginkcode.AgentSessions"

// linuxProgramName is the GLib program name: the X11 WM_CLASS, matched by the
// desktop entry's StartupWMClass, and the directory WebKit keeps localStorage
// in (~/.local/share/agent-sessions). Changing it resets saved preferences.
// Because GTK 4 derives a Wayland toplevel's default app_id from g_get_prgname,
// appid_linux.c overrides each Wayland toplevel's app_id to linuxAppID so
// compositors without gtk_shell1 (such as KDE's KWin) still match the desktop
// entry.
const linuxProgramName = "agent-sessions"
