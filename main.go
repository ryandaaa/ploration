package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	_ = os.Setenv("LC_NUMERIC", "C")
	if runtime.GOOS != "android" && !mygo.App.RequestSingleInstanceLock() {
		return
	}

	userDir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || userDir == "" {
		cfgDir, _ := os.UserConfigDir()
		userDir = filepath.Join(cfgDir, "Ploration")
	}
	dbPath := filepath.Join(userDir, "ploration.db")

	app, err := newApp(dbPath)
	if err != nil {
		log.Fatal(err)
	}

	mygo.Theme.SetSource(mygo.ThemeSource(app.cfg.Appearance))
	mygo.App.SetMenu(app.appMenu())

	var pendingOpen string
	if len(os.Args) > 1 {
		pendingOpen = os.Args[1]
	}

	mygo.App.OnOpenFile(func(path string) {
		if app.win != nil {
			app.runOnUI(func() {
				_ = app.OpenPath(path)
				app.win.Focus()
			})
		} else {
			pendingOpen = path
		}
	})

	mygo.App.OnSecondInstance(func(args []string, _ string) {
		app.runOnUI(func() {
			if len(args) > 1 {
				_ = app.OpenPath(args[1])
			}
			if app.win != nil {
				app.win.Show()
				app.win.Focus()
			}
		})
	})

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		app.Close()
	})

	mygo.App.WhenReady(func() {
		opts := mygo.WindowOptions{
			Title:     "Ploration",
			Width:     1180,
			Height:    760,
			MinWidth:  360,
			MinHeight: 480,
			StateKey:  "main",
			Content:   ui.View(app.view),
		}
		if runtime.GOOS == "darwin" {
			opts.TitleBarStyle = mygo.TitleBarHiddenInset
			opts.TitleBarHeight = topBarH
			opts.TrafficLightPosition = &mygo.Point{X: 16, Y: barMid - 7}
		} else {
			opts.TitleBarStyle = mygo.TitleBarHidden
			opts.HideWindowButtons = true
			opts.AutoHideMenuBar = true
		}
		app.win = mygo.NewWindow(opts)
		if pendingOpen != "" {
			_ = app.OpenPath(pendingOpen)
			pendingOpen = ""
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
