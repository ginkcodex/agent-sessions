//go:build !linux && desktop

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// configureLinuxAppIdentity and configureLinuxWindowIdentity are Linux-only.
func configureLinuxAppIdentity()                                     {}
func configureLinuxWindowIdentity(window *application.WebviewWindow) {}
