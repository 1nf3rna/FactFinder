package main

import (
	linuxmem "FactFinder/emulator/linux"
	"FactFinder/emulator/nwa"
	"FactFinder/emulator/qusb2snes"
	"FactFinder/emulator/retroarch"
	"FactFinder/logger"
	"FactFinder/processing"
	"FactFinder/repo"
	"embed"
	"os"
	"os/exec"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	paths, err := repo.SetupPaths()
	if err != nil {
		panic(err)
	}

	logFile, err := logger.Init(paths.LogDir)
	if err != nil {
		log.Warn("file logging unavailable: %v", err)
	} else {
		defer logFile.Close()
	}

	_, err = repo.ScanReadPlans(paths.ProviderDir)
	if err != nil {
		panic(err)
	}

	raClient := retroarch.NewClient("localhost", "55355")
	nwaClient := nwa.NewClient("localhost", "48879")
	qUSB2SNESClient := qusb2snes.NewClient("localhost", "23074")
	linuxProcessClient := linuxmem.NewClient()
	engine, osConnCh := processing.NewEngine()

	app := NewApp(
		paths.ProviderDir,
		raClient,
		nwaClient,
		qUSB2SNESClient,
		linuxProcessClient,
		engine,
		osConnCh,
	)

	var gameDone <-chan struct{}
	// Steam launch option: /path/to/FactFinder --launch %command%
	// Keep the game a descendant on Linux hosts with restricted ptrace.
	if runtime.GOOS == "linux" && len(os.Args) > 1 && os.Args[1] == "--launch" {
		if len(os.Args) < 3 {
			log.Error("--launch requires a command")
			return
		}
		game := exec.Command(os.Args[2], os.Args[3:]...)
		game.Stdin, game.Stdout, game.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := game.Start(); err != nil {
			log.Error("starting game: %v", err)
			return
		}
		os.Args = os.Args[:1]
		// Steam tracks the wrapper. Close it with the game, but let the game
		// finish normally if the user closes FactFinder first.
		done := make(chan struct{})
		go func() {
			defer close(done)
			if err := game.Wait(); err != nil {
				log.Error("game exited: %v", err)
			}
		}()
		gameDone = done
		defer func() { <-done }()
	}

	application.RegisterEvent[ConnectionState]("opensplit:connection")
	application.RegisterEvent[ConnectionState]("emulator:connection")
	application.RegisterEvent[[][]string]("emulator:state")
	application.RegisterEvent[[][]string]("emulator:values")

	desktop := application.New(application.Options{
		Name:     "FactFinder",
		Assets:   application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Services: []application.Service{application.NewService(app)},
		Mac:      application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	window := desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "FactFinder",
		Width:            400,
		Height:           450,
		BackgroundColour: application.NewRGB(27, 38, 54),
		URL:              "/",
	})
	if gameDone != nil {
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(_ *application.WindowEvent) {
			select {
			case <-gameDone:
				desktop.Quit()
			case <-desktop.Context().Done():
			}
		})
	}

	if err := desktop.Run(); err != nil {
		println("Error:", err.Error())
	}
}
