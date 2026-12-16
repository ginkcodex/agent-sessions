//go:build linux && desktop

package main

/*
#cgo pkg-config: gtk4
#include <stdlib.h>
void setup_linux_app_identity(const char *app_id);
void apply_linux_window_app_id(void *native, const char *app_id);
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// configureLinuxAppIdentity sets GTK's default icon name and hooks
// GtkApplication::window-added so every Wayland toplevel sends linuxAppID
// instead of linuxProgramName.
func configureLinuxAppIdentity() {
	application.InvokeSync(func() {
		cID := C.CString(linuxAppID)
		defer C.free(unsafe.Pointer(cID))
		C.setup_linux_app_identity(cID)
	})
}

// configureLinuxWindowIdentity applies linuxAppID to a single window's Wayland
// surface once it is ready. Safe to call repeatedly.
func configureLinuxWindowIdentity(window *application.WebviewWindow) {
	application.InvokeAsync(func() {
		if native := window.NativeWindow(); native != nil {
			cID := C.CString(linuxAppID)
			defer C.free(unsafe.Pointer(cID))
			C.apply_linux_window_app_id(native, cID)
		}
	})
}
