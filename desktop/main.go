package main

import (
	"log"
	goRuntime "runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

func main() {
	desktopApp := NewDesktopApp(desktopStaticFS())
	instanceLock, isSecondary := acquireDesktopInstanceLock(desktopInstanceLockDir())
	if instanceLock != nil {
		defer instanceLock.Release()
	}
	if !isSecondary {
		// Mount the default/last workspace before opening the window so WebView2 never reads a transient
		// needsWorkspace=true state or shows the workspace picker prompt on startup.
		if err := desktopApp.Init(); err != nil {
			log.Printf("[weft-desktop] init: %v", err)
		}
	}

	var appMenu *menu.Menu
	if goRuntime.GOOS == "darwin" {
		appMenu = buildDesktopMenu(desktopApp)
	}

	// The minimum size keeps the canvas roomy beside the docked panels; 700 tall still fits a 1366×768 laptop.
	err := wails.Run(&options.App{
		Title:     "Weft",
		Width:     1440,
		Height:    900,
		MinWidth:  1200,
		MinHeight: 700,
		Frameless: goRuntime.GOOS == "windows",
		Menu:      appMenu,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               desktopSingleInstanceID,
			OnSecondInstanceLaunch: desktopApp.SecondInstance,
		},
		AssetServer: &assetserver.Options{
			Assets:  desktopApp.AssetsFS(),
			Handler: desktopApp.Handler(),
		},
		BackgroundColour: &options.RGBA{R: 22, G: 22, B: 26, A: 255},
		OnStartup:        desktopApp.Startup,
		OnDomReady:       desktopApp.DomReady,
		OnShutdown:       desktopApp.Shutdown,
		Bind: []interface{}{
			desktopApp,
		},
		Mac: &mac.Options{
			TitleBar:             mac.TitleBarHiddenInset(),
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			About: &mac.AboutInfo{
				Title:   "Weft",
				Message: "Self-hosted HTML/CSS design canvas with a live MCP server",
			},
		},
		Windows: &windows.Options{
			Theme: windows.Dark,
		},
	})
	if err != nil {
		log.Fatalf("[weft-desktop] %v", err)
	}
}
