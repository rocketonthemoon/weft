//go:build bindings

package main

func prepareDesktopPrimary(_ *DesktopApp) (interface{ Release() }, bool) {
	return nil, false
}
