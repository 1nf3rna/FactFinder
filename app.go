package main

import (
	"FactFinder/emulator"
	linuxmem "FactFinder/emulator/linux"
	"FactFinder/emulator/nwa"
	"FactFinder/emulator/qusb2snes"
	"FactFinder/emulator/retroarch"
	"FactFinder/logger"
	"FactFinder/processing"
	"FactFinder/repo"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var log = logger.Module("app").SetLevel(logger.DebugLevel)

type ConnectionState struct {
	ConnectionStatus emulator.ConnectionStatus `json:"connection_status"`
	Message          string                    `json:"message"`
}

// App struct
type App struct {
	switchMu   sync.Mutex
	m          sync.RWMutex
	emulatorWG sync.WaitGroup

	ctx            context.Context
	emulatorCancel context.CancelFunc

	Ready            bool
	factFinderFolder string
	state            [][]string
	osConnectionCh   chan bool

	readPlan     *emulator.ReadPlan
	memoryReader emulator.MemoryReader
	values       []emulator.Value

	processingEngine *processing.Engine

	retroarch          *retroarch.Client
	nwa                *nwa.Client
	qusb2snes          *qusb2snes.Client
	linuxProcessClient *linuxmem.Client
}

// NewApp creates a new App application struct
func NewApp(
	factFinderFolder string,
	retroarchClient *retroarch.Client,
	nwaClient *nwa.Client,
	qusb2snesClient *qusb2snes.Client,
	linuxProcessClient *linuxmem.Client,
	processingEngine *processing.Engine,
	osConnectionCh chan bool,
) *App {

	return &App{
		factFinderFolder:   factFinderFolder,
		retroarch:          retroarchClient,
		nwa:                nwaClient,
		qusb2snes:          qusb2snesClient,
		linuxProcessClient: linuxProcessClient,

		// default client
		memoryReader: retroarchClient,

		processingEngine: processingEngine,
		osConnectionCh:   osConnectionCh,
	}
}

func (a *App) SetEmulatorClient(client string) error {
	log.Info("switching emulator -> %s", client)

	var reader emulator.MemoryReader
	switch client {
	case "retroarch":
		reader = a.retroarch
	case "nwa":
		reader = a.nwa
	case "qusb2snes":
		reader = a.qusb2snes
	case "linuxmem":
		reader = a.linuxProcessClient
	default:
		return fmt.Errorf("unknown emulator client: %s", client)
	}

	a.switchMu.Lock()
	defer a.switchMu.Unlock()
	a.stopWorker()
	a.memoryReader = reader
	a.startWorker()

	log.Info("switched emulator client to %s", client)

	return nil
}

// startup is called when the app starts. The context is saved
// so we can call the runtime methods
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go func() {
		s := ConnectionState{}
		for {
			status, ok := <-a.osConnectionCh
			if !ok {
				return
			}

			s.ConnectionStatus = emulator.Disconnected
			s.Message = "OpenSplit Not Found"
			if status {
				s.ConnectionStatus = emulator.Connected
				s.Message = "OpenSplit Connected"
			}

			runtime.EventsEmit(a.ctx, "opensplit:connection", s)
		}
	}()

	a.switchMu.Lock()
	defer a.switchMu.Unlock()
	a.startWorker()
}

func (a *App) shutdown(context.Context) {
	a.switchMu.Lock()
	defer a.switchMu.Unlock()
	a.stopWorker()
}

func (a *App) stopWorker() {
	if a.emulatorCancel != nil {
		a.emulatorCancel()
	}
	a.emulatorWG.Wait()
	if a.memoryReader != nil {
		_ = a.memoryReader.Close()
	}
}

func (a *App) startWorker() {
	ctx, cancel := context.WithCancel(context.Background())
	a.emulatorCancel = cancel
	reader := a.memoryReader
	a.emulatorWG.Add(1)
	go func() {
		defer a.emulatorWG.Done()
		a.poll(ctx, reader)
	}()
}

func (a *App) GetFactProviders() ([]repo.Provider, error) {
	plans, err := repo.ScanReadPlans(a.factFinderFolder)
	if err != nil {
		return nil, err
	}

	return plans, nil
}

func (a *App) OpenFactProviderFolder() error {
	switch goruntime.GOOS {
	case "windows":
		return exec.Command("explorer", a.factFinderFolder).Start()

	case "darwin":
		return exec.Command("open", a.factFinderFolder).Start()

	default: // linux
		return exec.Command("xdg-open", a.factFinderFolder).Start()
	}
}

func (a *App) SetReadPlan(path string) error {
	f, err := os.Open(filepath.Join(path, "readplan.yml"))
	if err != nil {
		return err
	}
	defer func(f *os.File) {
		_ = f.Close()
	}(f)

	log.Info("loaded read plan from %s", path)

	rp, err := emulator.NewReadPlan(f)
	if err != nil {
		return err
	}
	if rp.ReadInterval <= 0 {
		return fmt.Errorf("ReadInterval must be positive")
	}

	a.m.Lock()
	defer a.m.Unlock()
	luaFile := filepath.Join(path, "factbuilder.lua")
	if err := a.processingEngine.LoadFile(luaFile, rp); err != nil {
		return err
	}
	a.readPlan = rp

	log.Info("loaded lua factbuilder: %s", luaFile)

	return nil
}

func (a *App) sendState() {
	runtime.EventsEmit(a.ctx, "emulator:state", a.state)
}

func (a *App) sendValues(base int) {
	out := make([][]string, len(a.values))
	for i, v := range a.values {
		stringKey := v.Name
		stringVal := ""
		switch v.Type {
		case emulator.U8, emulator.U16, emulator.U32, emulator.U64:
			stringVal = strconv.FormatUint(v.Unsigned, base)
		case emulator.I8, emulator.I16, emulator.I32, emulator.I64:
			stringVal = strconv.FormatInt(v.Signed, base)
		case emulator.F32:
			stringVal = strconv.FormatFloat(float64(v.Float32), 'f', -1, 32)
		case emulator.F64:
			stringVal = strconv.FormatFloat(float64(v.Float64), 'f', -1, 64)
		case emulator.String:
			stringVal = v.String
		case emulator.Bool:
			stringVal = strconv.FormatBool(v.Bool)
		case emulator.FlagCount:
			stringVal = strconv.FormatInt(int64(v.FlagCount), 10)
		}
		out[i] = []string{
			stringKey,
			stringVal,
		}
	}

	runtime.EventsEmit(a.ctx, "emulator:values", out)
}

func (a *App) poll(ctx context.Context, reader emulator.MemoryReader) {
	var active *emulator.ReadPlan
	var compiled *emulator.CompiledReadPlan
	linux, isProcess := reader.(*linuxmem.Client)
	base := 16
	if isProcess {
		base = 10
	}
	var last ConnectionState
	report := func(status emulator.ConnectionStatus, message string) {
		state := ConnectionState{ConnectionStatus: status, Message: message}
		if state != last {
			runtime.EventsEmit(a.ctx, "emulator:connection", state)
			last = state
		}
	}

	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		a.m.RLock()
		plan := a.readPlan
		a.m.RUnlock()
		if plan != active {
			// Process discovery needs the plan before the first connection.
			compiled = reader.CompileReadPlan(plan)
			active = plan
		}

		if plan != nil && (plan.ProcessName != "") != isProcess {
			report(emulator.WaitingForGame, "Select a matching reader and fact provider")
			timer.Reset(250 * time.Millisecond)
			continue
		}
		if reader.EmulatorConnected() != emulator.Connected && reader.ConnectEmulator() != emulator.Connected {
			message := "Looking for emulator"
			if isProcess {
				message = linux.StatusMessage()
			}
			report(emulator.Reconnecting, message)
			timer.Reset(time.Second)
			continue
		}
		if plan == nil {
			report(emulator.WaitingForGame, "Select a Fact Provider")
			timer.Reset(250 * time.Millisecond)
			continue
		}
		timer.Reset(time.Duration(plan.ReadInterval) * time.Millisecond)
		values, err := reader.GetValues(compiled)
		if err != nil {
			if errors.Is(err, emulator.ErrGameNotLoaded) {
				report(emulator.WaitingForGame, "Game not loaded")
			} else {
				report(emulator.WaitingForGame, err.Error())
			}
			continue
		}

		// A new provider may have been selected while the read was in flight.
		a.m.Lock()
		if a.readPlan != active {
			a.m.Unlock()
			continue
		}
		err = a.processingEngine.ProcessValues(values)
		if err == nil {
			a.state = a.processingEngine.GetState()
			a.values = values
		}
		a.m.Unlock()
		if err != nil {
			log.Error("processing engine error: %v", err)
			continue
		}
		if isProcess {
			report(emulator.Connected, "Connected to "+plan.ProcessName)
		} else {
			report(emulator.Connected, "Emulator connected")
		}
		a.sendState()
		a.sendValues(base)
	}
}
