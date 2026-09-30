package linuxmem

import (
	"FactFinder/emulator"
	"FactFinder/logger"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"
)

const chunkSize = 0x1000

var clientLogger = logger.Module("emulator/linux/client").SetLevel(logger.DebugLevel)

type Client struct {
	m sync.RWMutex

	readplan *emulator.ReadPlan

	pid         int
	mem         *os.File
	gameBase    uint64
	modules     []MemoryMap
	pointerSize int

	emulatorConnected emulator.ConnectionStatus
	gameConnected     bool
}

func NewClient() *Client {
	return &Client{}
}

func (c *Client) SetReadPlan(plan *emulator.ReadPlan) {
	c.m.Lock()
	defer c.m.Unlock()

	c.readplan = plan
}

func (c *Client) Close() error {
	clientLogger.Info("closing linux client")

	c.m.Lock()
	defer c.m.Unlock()

	c.emulatorConnected = emulator.Disconnected
	c.gameConnected = false

	if c.mem == nil {
		clientLogger.Debug("close skipped: no process connected")
		return nil
	}

	err := c.mem.Close()
	if err != nil {
		clientLogger.Warn("Process close failed: %v", err)
		c.mem = nil
		return err
	}

	clientLogger.Info("process closed")

	return nil
}

func (c *Client) ConnectEmulator() emulator.ConnectionStatus {
	c.m.RLock()
	plan := c.readplan
	c.m.RUnlock()

	if plan == nil {
		clientLogger.Error("readplan is nil")
		return emulator.Disconnected
	}
	clientLogger.Info("connecting to process %q", plan.ProcessName)

	pid, err := findGamePID(plan.ProcessName)
	if err != nil {
		clientLogger.Error("failed to find process: %v", err)
		return emulator.Disconnected
	}

	clientLogger.Info("found process pid=%d", *pid)

	// c.pid = *pid

	mem, err := os.Open(
		fmt.Sprintf("/proc/%d/mem", *pid),
	)
	if err != nil {
		clientLogger.Error("failed to open process memory: %v", err)
		return emulator.Disconnected
	}

	clientLogger.Debug("opened process memory")

	c.m.Lock()
	c.pid = *pid
	c.mem = mem
	c.m.Unlock()

	if err := c.detectPointerSize(pid); err != nil {
		clientLogger.Error("pointer size detection failed: %v", err)
		return emulator.Disconnected
	}

	clientLogger.Info("pointer size=%d", c.pointerSize)

	if err := c.loadModules(pid); err != nil {
		clientLogger.Error("module load failed: %v", err)
		return emulator.Disconnected
	}

	clientLogger.Info("loaded %d modules", len(c.modules))

	// main := c.mainModule()

	// if main == nil {
	// 	clientLogger.Error("unable to locate main module")
	// 	return emulator.Disconnected
	// }

	// clientLogger.Info(
	// 	"main module=%s start=0x%X end=0x%X",
	// 	main.Path,
	// 	main.Start,
	// 	main.End,
	// )

	clientLogger.Info("before scan")
	var sig uint64
	// rxCount := 0

	for _, m := range c.modules {
		if !strings.Contains(m.Perms, "x") {
			continue
		}

		// if strings.Contains(
		// 	strings.ToLower(m.Path),
		// 	"hammerwatch",
		// ) {
		// 	clientLogger.Info(
		// 		"HAMMERWATCH MAP %s %s %016X-%016X",
		// 		m.Path,
		// 		m.Perms,
		// 		m.Start,
		// 		m.End,
		// 	)
		// }

		// if len(m.Perms) > 0 && m.Perms[0] == 'r' {
		// if !strings.Contains(m.Perms, "r") {
		// if !strings.Contains(m.Perms, "r") || m.Path == "" {
		// continue
		// }
		// if len(m.Perms) < 3 ||
		// 	m.Perms[0] != 'r' ||
		// 	m.Perms[2] != 'x' {
		// 	continue
		// }

		// clientLogger.Info("found %d executable mappings", rxCount)

		clientLogger.Info(
			"scanning %016X-%016X %s %s",
			m.Start,
			m.End,
			m.Perms,
			m.Path,
		)

		matches, _ := c.scanAllPatterns(
			m,
			"8B 46 3C 89 45 ?? 8D 45 ?? 89 04 24",
		)

		for _, m := range matches {
			clientLogger.Info(
				"pattern match at 0x%X",
				m,
			)
		}

		clientLogger.Info(
			"found %d matches",
			len(matches),
		)

		sig, err = c.scanPattern(
			m,
			plan.ProcessSignature.Pattern,
		)

		if err == nil {
			clientLogger.Info(
				"signature found in %s at 0x%X",
				m.Path,
				sig,
			)
			break
		}
	}
	llvm := c.findModule("libLLVM.so.22.1")

	// base := llvm.Start + 0x685C08

	// p0, _ := c.readPtr(base)
	// // p1, _ := c.readPtr(p0 + 0x7BD)
	// // p2, _ := c.readPtr(p1 + 0x788)
	// player, _ := c.readPtr(p0 + 0x2a1)

	// hp, _ := c.readU32(player + 0x3C)
	base := llvm.Start + 0x25FC908
	clientLogger.Info(
		"LLVM base: 0x%X",
		llvm.Start,
	)
	p0, _ := c.readPtr(base)
	clientLogger.Info(
		"P0: 0x%X",
		p0,
	)
	p1, _ := c.readPtr(p0 + 0x291)
	clientLogger.Info(
		"P1: 0x%X",
		p1,
	)
	p2, _ := c.readPtr(p1 + 0x28)
	clientLogger.Info(
		"P2: 0x%X",
		p2,
	)
	player, _ := c.readPtr(p2 + 0x0)

	for _, field := range []uint64{
		0x0, 0x8, 0x10, 0x18, 0x20,
		0x28, 0x30, 0x38, 0x3C,
	} {
		hp, _ := c.readU32(player + field)
		clientLogger.Info(
			"player=0x%X PlayerCount=%d",
			player,
			hp,
		)
	}
	// llvm := c.findModule("libLLVM.so.22.1")
	if llvm == nil {
		clientLogger.Error("libLLVM.so.22.1 not found")
		return emulator.Disconnected
	}

	c.DumpPointerChain(
		llvm.Start+0x25FC908,
		[]uint64{
			0x291,
			0x28,
			0x18,
		},
	)

	if sig == 0 {
		clientLogger.Error("signature not found")
		return emulator.Disconnected
	}

	// sig, err := c.scanPattern(
	// 	*main,
	// 	plan.ProcessSignature.Pattern,
	// )
	clientLogger.Info("after scan")
	if err != nil {
		clientLogger.Error("signature scan failed: %v", err)
		return emulator.Disconnected
	}

	clientLogger.Info("signature found at 0x%X", sig)

	ptr := sig +
		uint64(plan.ProcessSignature.ScanOffset)

	clientLogger.Debug(
		"scan offset=%d resulting ptr=0x%X",
		plan.ProcessSignature.ScanOffset,
		ptr,
	)

	if plan.ProcessSignature.Deref {

		clientLogger.Debug("dereferencing pointer at 0x%X", ptr)

		ptr, err = c.readPtr(ptr)
		if err != nil {
			clientLogger.Error("pointer dereference failed: %v", err)
			return emulator.Disconnected
		}

		clientLogger.Debug("dereferenced value=0x%X", ptr)
	}

	ptr += uint64(
		plan.ProcessSignature.ResultOffset,
	)

	// c.gameBase = ptr

	clientLogger.Info("game base=0x%X", ptr)

	// c.gameConnected = true
	// c.emulatorConnected = emulator.Connected
	c.m.Lock()

	c.gameBase = ptr

	c.gameConnected = true
	c.emulatorConnected = emulator.Connected

	c.m.Unlock()

	return emulator.Connected
}

func (c *Client) EmulatorConnected() emulator.ConnectionStatus {
	c.m.RLock()
	defer c.m.RUnlock()

	return c.emulatorConnected
}

func (c *Client) GameConnected() bool {
	c.m.RLock()
	defer c.m.RUnlock()

	return c.gameConnected
}

func (c *Client) CompileReadPlan(
	plan *emulator.ReadPlan,
) *emulator.CompiledReadPlan {

	c.m.Lock()
	c.readplan = plan
	c.m.Unlock()

	return emulator.CompileReadPlan(
		plan,
		emulator.ResolveAddress,
		nil,
	)
}

func (c *Client) GetValues(
	plan *emulator.CompiledReadPlan,
) ([]emulator.Value, error) {
	c.m.RLock()
	base := c.gameBase
	c.m.RUnlock()

	values := make(
		[]emulator.Value,
		0,
		len(plan.PointerWatches),
	)

	for _, spec := range plan.PointerWatches {

		clientLogger.Debug(
			"reading watch=%s offsets=%v",
			spec.Name,
			spec.Offsets,
		)

		addr, err := c.resolvePointer(
			base,
			spec.Address,
			spec.Offsets,
		)

		if err != nil {
			clientLogger.Warn(
				"failed to resolve watch %s: %v",
				spec.Name,
				err,
			)
			continue
		}

		clientLogger.Debug(
			"resolved watch=%s addr=0x%X",
			spec.Name,
			addr,
		)

		switch spec.Type {

		case emulator.U32:
			v, err := c.readU32(addr)
			clientLogger.Debug(
				"%s = %d",
				spec.Name,
				v,
			)
			if err != nil {
				continue
			}

			values = append(values, emulator.Value{
				Name:     spec.Name,
				Type:     spec.Type,
				Unsigned: uint64(v),
			})

		case emulator.F32:
			v, err := c.readF32(addr)
			clientLogger.Debug(
				"%s = %f",
				spec.Name,
				v,
			)
			if err != nil {
				continue
			}

			values = append(values, emulator.Value{
				Name:    spec.Name,
				Type:    spec.Type,
				Float32: v,
			})

		case emulator.String:
			v, err := c.readMonoString(addr)
			clientLogger.Debug(
				"%s = %q",
				spec.Name,
				v,
			)
			if err != nil {
				continue
			}

			values = append(values, emulator.Value{
				Name:   spec.Name,
				Type:   spec.Type,
				String: v,
			})
		}
	}

	return values, nil
}

func (c *Client) findModule(name string) *MemoryMap {
	name = strings.ToLower(name)

	var best *MemoryMap

	for i := range c.modules {
		m := &c.modules[i]

		if m.Path == "" {
			continue
		}

		path := strings.ToLower(m.Path)
		base := strings.ToLower(filepath.Base(m.Path))

		if strings.Contains(path, name) ||
			strings.Contains(base, name) {

			if best == nil || m.Start < best.Start {
				best = m
			}
		}
	}

	return best
}

func (c *Client) DumpPointerChain(addr uint64, offsets []uint64) {
	cur, _ := c.readPtr(addr)

	clientLogger.Info("[0] = 0x%X", cur)

	for i, off := range offsets {
		for _, field := range []uint64{
			0x0, 0x8, 0x10, 0x18, 0x20,
			0x28, 0x30, 0x38, 0x3C,
		} {
			v, _ := c.readU32(cur + field)

			clientLogger.Info(
				"[%d] +0x%X = 0x%X (%d)",
				i,
				field,
				v,
				v,
			)
		}

		next, _ := c.readPtr(cur + off)

		clientLogger.Info(
			"[%d] *(0x%X + 0x%X) = 0x%X",
			i+1,
			cur,
			off,
			next,
		)

		cur = next
	}
}

func (c *Client) readMemory(
	addr uint64,
	buf []byte,
) error {

	c.m.RLock()
	mem := c.mem
	c.m.RUnlock()

	if mem == nil {
		return fmt.Errorf("process memory not open")
	}

	_, err := mem.ReadAt(
		buf,
		int64(addr),
	)

	return err
}

func (c *Client) resolvePointer(
	base uint64,
	address emulator.HexInt,
	offsets []emulator.HexInt,
) (uint64, error) {

	addr := base + uint64(address)

	clientLogger.Debug(
		"pointer resolve start base=0x%X address=0x%X -> 0x%X",
		base,
		address,
		addr,
	)

	if len(offsets) == 0 {
		return addr, nil
	}

	for i := 0; i < len(offsets)-1; i++ {

		readAddr := addr + uint64(offsets[i])

		ptr, err := c.readPtr(readAddr)
		if err != nil {

			clientLogger.Warn(
				"pointer read failed step=%d addr=0x%X: %v",
				i,
				readAddr,
				err,
			)

			return 0, err
		}

		clientLogger.Debug(
			"step=%d read [0x%X] -> 0x%X",
			i,
			readAddr,
			ptr,
		)

		addr = ptr
	}

	addr += uint64(offsets[len(offsets)-1])

	clientLogger.Debug(
		"final resolved address=0x%X",
		addr,
	)

	return addr, nil
}

func (c *Client) readMonoString(
	addr uint64,
) (string, error) {
	clientLogger.Debug(
		"reading mono string at 0x%X",
		addr,
	)
	length, err := c.readU32(addr + 0x10)
	clientLogger.Debug(
		"mono string length=%d",
		length,
	)
	if err != nil {
		return "", err
	}

	if length > 512 {
		length = 512
	}

	buf := make([]byte, length*2)

	err = c.readMemory(
		addr+0x14,
		buf,
	)

	if err != nil {
		return "", err
	}
	s := string(
		utf16.Decode(
			unsafe.Slice(
				(*uint16)(unsafe.Pointer(&buf[0])),
				length,
			),
		),
	)

	clientLogger.Debug(
		"mono string value=%q",
		s,
	)

	return s, nil
}

func (c *Client) loadModules(pid *int) error {
	clientLogger.Debug(
		"loading modules from pid=%d",
		*pid,
	)
	var modules []MemoryMap

	data, err := os.ReadFile(
		fmt.Sprintf("/proc/%d/maps", *pid),
	)
	if err != nil {
		return err
	}

	for _, line := range strings.Split(
		string(data),
		"\n",
	) {

		fields := strings.Fields(line)

		if len(fields) < 5 {
			continue
		}

		path := ""
		if len(fields) >= 6 {
			path = fields[5]
		}

		r := strings.Split(fields[0], "-")

		start, err := strconv.ParseUint(
			r[0],
			16,
			64,
		)
		if err != nil {
			continue
		}

		end, err := strconv.ParseUint(
			r[1],
			16,
			64,
		)
		if err != nil {
			continue
		}
		perms := fields[1]
		// path := fields[5]
		// modules[path] = Module{
		// Start: start,
		// End:   end,
		// Path:  path,
		// }
		modules = append(modules, MemoryMap{
			Start: start,
			End:   end,
			Perms: perms,
			Path:  path,
		})
		// clientLogger.Info(
		// 	"module %s %s [0x%X-0x%X] size=%d",
		// 	path,
		// 	perms,
		// 	start,
		// 	end,
		// 	end-start,
		// )
	}
	c.m.Lock()
	c.modules = modules
	c.m.Unlock()
	for _, m := range modules {
		clientLogger.Info(
			"%016X-%016X %8d %s",
			m.Start,
			m.End,
			m.End-m.Start,
			m.Path,
		)
	}
	clientLogger.Info(
		"loaded %d modules",
		len(c.modules),
	)
	return nil
}

func (c *Client) mainModules() []MemoryMap {
	c.m.RLock()
	defer c.m.RUnlock()

	var result []MemoryMap

	for _, m := range c.modules {
		if strings.Contains(
			strings.ToLower(m.Path),
			strings.ToLower(c.readplan.ProcessName),
		) {
			clientLogger.Info(
				"HAMMERWATCH MAP %s %s %016X-%016X",
				m.Path,
				m.Perms,
				m.Start,
				m.End,
			)
			result = append(result, m)
		}
	}

	return result
}

// func (c *Client) mainModule() *Module {
// 	var best *Module
// 	c.m.RLock()
// 	plan := c.readplan

// 	modules := make(
// 		map[string]Module,
// 		len(c.modules),
// 	)

// 	for k, v := range c.modules {
// 		modules[k] = v
// 	}

// 	c.m.RUnlock()

// 	for _, m := range modules {

// 		if !strings.Contains(
// 			strings.ToLower(m.Path),
// 			strings.ToLower(
// 				plan.ProcessName,
// 			),
// 		) {
// 			continue
// 		}

// 		copy := m
// 		best = &copy
// 		break
// 	}

// 	if best != nil {
// 		return best
// 	}

// 	for _, m := range modules {
// 		copy := m
// 		return &copy
// 	}

// 	return nil
// }

func (c *Client) detectPointerSize(pid *int) error {
	exe := fmt.Sprintf("/proc/%d/exe", *pid)

	f, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer f.Close()

	hdr := make([]byte, 5)

	_, err = io.ReadFull(f, hdr)
	if err != nil {
		return err
	}

	if hdr[0] != 0x7f ||
		hdr[1] != 'E' ||
		hdr[2] != 'L' ||
		hdr[3] != 'F' {
		return fmt.Errorf("not an ELF executable")
	}

	switch hdr[4] {
	case 1:
		c.pointerSize = 4
	case 2:
		c.pointerSize = 8
	default:
		return fmt.Errorf("unknown ELF class")
	}

	return nil
}

// func (c *Client) detectPointerSize(pid *int) error {

// 	exe := fmt.Sprintf(
// 		"/proc/%d/exe",
// 		*pid,
// 	)

// 	target, err := os.Readlink(exe)
// 	clientLogger.Debug(
// 		"detecting pointer size from %s",
// 		target,
// 	)
// 	if err != nil {
// 		return err
// 	}

// 	f, err := os.Open(target)
// 	if err != nil {
// 		return err
// 	}
// 	defer f.Close()

// 	hdr := make([]byte, 5)

// 	_, err = io.ReadFull(f, hdr)
// 	if err != nil {
// 		return err
// 	}

// 	if hdr[4] == 1 {
// 		c.pointerSize = 4
// 	} else {
// 		c.pointerSize = 8
// 	}
// 	clientLogger.Info(
// 		"detected %d-bit process",
// 		c.pointerSize*8,
// 	)
// 	return nil
// }

func (c *Client) readU32(addr uint64) (uint32, error) {
	var buf [4]byte

	if err := c.readMemory(addr, buf[:]); err != nil {
		return 0, err
	}

	return binary.LittleEndian.Uint32(buf[:]), nil
}

func (c *Client) readU64(addr uint64) (uint64, error) {
	var buf [8]byte

	if err := c.readMemory(addr, buf[:]); err != nil {
		return 0, err
	}

	return binary.LittleEndian.Uint64(buf[:]), nil
}

func (c *Client) readF32(addr uint64) (float32, error) {
	v, err := c.readU32(addr)
	if err != nil {
		return 0, err
	}

	return math.Float32frombits(v), nil
}

func (c *Client) readF64(addr uint64) (float64, error) {
	v, err := c.readU64(addr)
	if err != nil {
		return 0, err
	}

	return math.Float64frombits(v), nil
}

func (c *Client) readPtr(
	addr uint64,
) (uint64, error) {

	if c.pointerSize == 4 {

		v, err := c.readU32(addr)
		if err != nil {
			return 0, err
		}

		return uint64(v), nil
	}

	return c.readU64(addr)
}

func (c *Client) scanAllPatterns(
	m MemoryMap,
	pattern string,
) ([]uint64, error) {

	pat, err := parsePattern(pattern)
	if err != nil {
		return nil, err
	}

	var matches []uint64

	for addr := m.Start; addr < m.End; addr += chunkSize {

		readSize := min(
			chunkSize+uint64(len(pat)-1),
			m.End-addr,
		)

		buf := make([]byte, readSize)

		if err := c.readMemory(addr, buf); err != nil {
			continue
		}

		for i := 0; i <= len(buf)-len(pat); i++ {

			match := true

			for j, p := range pat {

				if !p.mask {
					continue
				}

				if buf[i+j] != p.value {
					match = false
					break
				}
			}

			if match {
				matches = append(
					matches,
					addr+uint64(i),
				)
			}
		}
	}

	return matches, nil
}

func (c *Client) scanPattern(
	m MemoryMap,
	pattern string,
) (uint64, error) {
	clientLogger.Info(
		"scanning module %s for pattern %q",
		m.Path,
		pattern,
	)
	pat, err := parsePattern(pattern)
	if err != nil {
		return 0, err
	}

	for addr := m.Start; addr < m.End; addr += chunkSize {

		readSize := min(
			chunkSize+uint64(len(pat)-1),
			m.End-addr,
		)

		buf := make([]byte, readSize)

		if err := c.readMemory(addr, buf); err != nil {
			continue
		}

		// for addr := m.Start; addr < m.End; addr += chunkSize {

		// 	// size := m.End - m.Start
		// 	// size := min(chunkSize, m.End-addr)

		// 	// clientLogger.Debug(
		// 	// 	"scan range 0x%X-0x%X (%d bytes)",
		// 	// 	m.Start,
		// 	// 	m.End,
		// 	// 	size,
		// 	// )
		// 	if len(pat) == 0 {
		// 		return 0, fmt.Errorf("empty pattern")
		// 	}
		// 	overlap := uint64(len(pat) - 1)

		// 	readSize := min(
		// 		chunkSize+overlap,
		// 		m.End-addr,
		// 	)

		// 	buf := make([]byte, readSize)

		// 	for addr := m.Start; addr < m.End; addr += chunkSize {
		// 		readSize := min(
		// 			uint64(len(buf)),
		// 			m.End-addr,
		// 		)
		// 		clientLogger.Debug(
		// 			"page 0x%X-0x%X (%d bytes)",
		// 			addr,
		// 			addr+readSize,
		// 			readSize,
		// 		)
		// 		err := c.readMemory(
		// 			addr,
		// 			buf[:readSize],
		// 		)
		// 		if err != nil {
		// 			continue
		// 		}
		// 	}

		// 	// err = c.readMemory(m.Start, buf)
		// 	// err := c.readMemory(addr, buf)
		// 	// if err != nil {
		// 	// continue
		// 	// }
		// 	// if err != nil {
		// 	// 	return 0, err
		// 	// }

		for i := 0; i <= len(buf)-len(pat); i++ {

			match := true

			for j, p := range pat {

				if !p.mask {
					continue
				}

				if buf[i+j] != p.value {
					match = false
					break
				}
			}

			if match {
				matchAddr := addr + uint64(i)

				clientLogger.Info(
					"pattern match at 0x%X",
					matchAddr,
				)

				return matchAddr, nil
			}
		}
	}
	clientLogger.Warn(
		"pattern not found: %q",
		pattern,
	)
	return 0,
		fmt.Errorf(
			"signature not found",
		)
}
