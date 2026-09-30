package linuxmem

import (
	"FactFinder/logger"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var moduleLog = logger.Module("emulator/linux/linuxmem").SetLevel(logger.DebugLevel)

type MemoryMap struct {
	Start uint64
	End   uint64
	Perms string
	Path  string
}

func findGamePID(name string) (*int, error) {
	moduleLog.Debug(
		"searching for process %q",
		name,
	)
	if pid, err := findPIDByName(name); err == nil {
		moduleLog.Info(
			"found native process %q pid=%d",
			name,
			*pid,
		)
		return pid, nil
	}

	pid, err := findWinePID(name)
	if err != nil {
		return nil, err
	}

	moduleLog.Info(
		"attached to pid=%d process=%q",
		pid,
		name,
	)
	// return findWinePID(name)
	return pid, nil
}

func findPIDByName(name string) (*int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}

	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}

		comm, err := os.ReadFile(
			filepath.Join("/proc", e.Name(), "comm"),
		)
		if err != nil {
			continue
		}

		if strings.EqualFold(
			strings.TrimSpace(string(comm)),
			name,
		) {
			return &pid, nil
		}
	}

	return nil, fmt.Errorf(
		"process %q not found",
		name,
	)
}

func findWinePID(exe string) (*int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}

	var bestPID int

	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}

		data, err := os.ReadFile(
			filepath.Join("/proc", e.Name(), "cmdline"),
		)
		if err != nil {
			continue
		}

		cmdline := strings.ReplaceAll(
			string(data),
			"\x00",
			" ",
		)

		lower := strings.ToLower(cmdline)
		target := strings.ToLower(exe)

		if !strings.Contains(lower, target) {
			continue
		}

		// Prefer actual Wine executable processes:
		// Z:\foo\bar.exe
		// C:\foo\bar.exe
		// S:\foo\bar.exe
		if strings.HasPrefix(cmdline, "Z:\\") ||
			strings.HasPrefix(cmdline, "C:\\") ||
			strings.HasPrefix(cmdline, "S:\\") {

			moduleLog.Info(
				"selected wine game process pid=%d cmdline=%q",
				pid,
				cmdline,
			)

			return &pid, nil
		}

		bestPID = pid
	}

	if bestPID != 0 {
		return &bestPID, nil
	}

	return nil, fmt.Errorf(
		"wine process %q not found",
		exe,
	)
}

type patternByte struct {
	value byte
	mask  bool
}

func parsePattern(
	s string,
) ([]patternByte, error) {

	fields := strings.Fields(s)

	out := make(
		[]patternByte,
		0,
		len(fields),
	)

	for _, f := range fields {

		if f == "?" || f == "??" {
			out = append(out,
				patternByte{},
			)
			continue
		}

		v, err := strconv.ParseUint(
			f,
			16,
			8,
		)
		if err != nil {
			return nil, err
		}

		out = append(out, patternByte{
			value: byte(v),
			mask:  true,
		})
	}

	return out, nil
}
