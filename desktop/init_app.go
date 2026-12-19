//go:build !bindings

package main

import "log"

func prepareDesktopPrimary(d *DesktopApp) (interface{ Release() }, bool) {
	lock, isSecondary := acquireDesktopInstanceLock(desktopInstanceLockDir())
	if isSecondary {
		d.markSecondaryInstance()
		return nil, true
	}
	// Mount the default/last workspace before opening the window so WebView2 never reads a transient
	// needsWorkspace=true state or shows the workspace picker prompt on startup.
	if err := d.Init(); err != nil {
		log.Printf("[weft-desktop] init: %v", err)
	}
	return lock, false
}
