package main

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const clockTicks = 100.0

type procInfo struct {
	PID         int
	PPID        int
	Args        []string
	CmdLine     string
	TTY         string
	Cwd         string
	StartedAt   time.Time
	UptimeSec   float64
	State       string
	CPUPercent  float64
	RSSBytes    uint64
	Threads     int
	IORead      uint64
	IOWrite     uint64
	IOReadRate  float64
	IOWriteRate float64
	Connections int
	Established int
	Remotes     []string
}

type procSample struct {
	ticks uint64
	at    time.Time
}

type ioSample struct {
	read  uint64
	write uint64
	at    time.Time
}

func findKaeProcesses() []*procInfo {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var procs []*procInfo
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		cmdline, err := os.ReadFile("/proc/" + entry.Name() + "/cmdline")
		if err != nil || len(cmdline) == 0 {
			continue
		}
		args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
		if len(args) == 0 || !isKaeBinary(args[0]) {
			continue
		}
		state, utime, stime, threads, startTicks, rss, err := readProcStat(pid)
		if err != nil {
			continue
		}
		_ = utime
		_ = stime
		started := bootTime().Add(time.Duration(float64(startTicks) / clockTicks * float64(time.Second)))
		ppid := readPPID(pid)
		procs = append(procs, &procInfo{
			PID:       pid,
			PPID:      ppid,
			Args:      args,
			CmdLine:   strings.Join(args, " "),
			TTY:       readLink("/proc/" + entry.Name() + "/fd/0"),
			Cwd:       readLink("/proc/" + entry.Name() + "/cwd"),
			StartedAt: started,
			UptimeSec: time.Since(started).Seconds(),
			State:     state,
			RSSBytes:  uint64(rss) * uint64(os.Getpagesize()),
			Threads:   int(threads),
		})
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].StartedAt.After(procs[j].StartedAt) })
	return procs
}

func isKaeBinary(path string) bool {
	base := filepath.Base(path)
	if base == "kae-dash" || strings.HasPrefix(base, "kae-analyzer") || strings.HasPrefix(base, "kae-forensics") {
		return false
	}
	return base == "kae"
}

func readPPID(pid int) int {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	s := string(raw)
	idx := strings.LastIndexByte(s, ')')
	if idx < 0 || idx+2 >= len(s) {
		return 0
	}
	fields := strings.Fields(s[idx+2:])
	if len(fields) < 2 {
		return 0
	}
	ppid, _ := strconv.Atoi(fields[1])
	return ppid
}

func readProcStat(pid int) (state string, utime, stime, threads, startTicks uint64, rss int64, err error) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return
	}
	s := string(raw)
	idx := strings.LastIndexByte(s, ')')
	if idx < 0 || idx+2 >= len(s) {
		err = os.ErrInvalid
		return
	}
	state = string(s[idx+2])
	fields := strings.Fields(s[idx+2:])
	if len(fields) < 22 {
		err = os.ErrInvalid
		return
	}
	utime, _ = strconv.ParseUint(fields[11], 10, 64)
	stime, _ = strconv.ParseUint(fields[12], 10, 64)
	threads, _ = strconv.ParseUint(fields[17], 10, 64)
	startTicks, _ = strconv.ParseUint(fields[19], 10, 64)
	rss, _ = strconv.ParseInt(fields[21], 10, 64)
	return
}

var cachedBootTime time.Time

func bootTime() time.Time {
	if !cachedBootTime.IsZero() {
		return cachedBootTime
	}
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		cachedBootTime = time.Now()
		return cachedBootTime
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "btime ") {
			sec, _ := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 10, 64)
			cachedBootTime = time.Unix(sec, 0)
			return cachedBootTime
		}
	}
	cachedBootTime = time.Now()
	return cachedBootTime
}

func readLink(path string) string {
	target, err := os.Readlink(path)
	if err != nil {
		return ""
	}
	return target
}

func readIOStats(pid int) (read, write uint64) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/io")
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(line, "rchar:"):
			read, _ = strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(line, "rchar:")), 10, 64)
		case strings.HasPrefix(line, "wchar:"):
			write, _ = strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(line, "wchar:")), 10, 64)
		}
	}
	return
}

func readTCPTable() map[string]tcpConn {
	out := make(map[string]tcpConn)
	for _, file := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		lines := strings.Split(string(raw), "\n")
		for i, line := range lines {
			if i == 0 || strings.TrimSpace(line) == "" {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 10 {
				continue
			}
			local := decodeProcAddr(fields[1])
			remote := decodeProcAddr(fields[2])
			state := fields[3]
			inode := fields[9]
			out[inode] = tcpConn{local: local, remote: remote, state: state}
		}
	}
	return out
}

type tcpConn struct {
	local  string
	remote string
	state  string
}

func decodeProcAddr(s string) string {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return s
	}
	ipHex, portHex := parts[0], parts[1]
	port, _ := strconv.ParseUint(portHex, 16, 32)
	ip := decodeIP(ipHex)
	if ip == "" {
		return s
	}
	return ip + ":" + strconv.FormatUint(port, 10)
}

func decodeIP(s string) string {
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw) != 4 && len(raw) != 16 {
		return ""
	}
	if len(raw) == 4 {
		return strconv.Itoa(int(raw[3])) + "." + strconv.Itoa(int(raw[2])) + "." +
			strconv.Itoa(int(raw[1])) + "." + strconv.Itoa(int(raw[0]))
	}
	// tcp6 addresses are four little-endian 32-bit words.
	out := make([]byte, 16)
	for w := 0; w < 4; w++ {
		for b := 0; b < 4; b++ {
			out[w*4+b] = raw[w*4+(3-b)]
		}
	}
	groups := make([]string, 8)
	for i := 0; i < 8; i++ {
		groups[i] = strconv.FormatUint(uint64(out[i*2])<<8|uint64(out[i*2+1]), 16)
	}
	return strings.Join(groups, ":")
}

func readSocketInodes(pid int) map[string]bool {
	dir := "/proc/" + strconv.Itoa(pid) + "/fd"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make(map[string]bool)
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		if strings.HasPrefix(target, "socket:[") && strings.HasSuffix(target, "]") {
			inode := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
			out[inode] = true
		}
	}
	return out
}

func collectProcesses(prev map[int]procSample, prevIO map[int]ioSample) []*procInfo {
	procs := findKaeProcesses()
	if len(procs) == 0 {
		return nil
	}
	tcp := readTCPTable()
	now := time.Now()
	for _, p := range procs {
		_, utime, stime, threads, _, _, err := readProcStat(p.PID)
		if err == nil {
			ticks := utime + stime
			if old, ok := prev[p.PID]; ok {
				dt := now.Sub(old.at).Seconds()
				if dt > 0 {
					p.CPUPercent = float64(ticks-old.ticks) / clockTicks / dt * 100
				}
			}
			prev[p.PID] = procSample{ticks: ticks, at: now}
			p.Threads = int(threads)
		}
		read, write := readIOStats(p.PID)
		p.IORead, p.IOWrite = read, write
		if old, ok := prevIO[p.PID]; ok {
			dt := now.Sub(old.at).Seconds()
			if dt > 0 {
				p.IOReadRate = float64(read-old.read) / dt
				p.IOWriteRate = float64(write-old.write) / dt
			}
		}
		prevIO[p.PID] = ioSample{read: read, write: write, at: now}

		inodes := readSocketInodes(p.PID)
		remotes := make(map[string]bool)
		for inode := range inodes {
			conn, ok := tcp[inode]
			if !ok {
				continue
			}
			p.Connections++
			if conn.state == "01" {
				p.Established++
				if conn.remote != "" && !strings.HasPrefix(conn.remote, "0.0.0.0") {
					remotes[conn.remote] = true
				}
			}
		}
		for remote := range remotes {
			p.Remotes = append(p.Remotes, remote)
		}
		sort.Strings(p.Remotes)
		if len(p.Remotes) > 10 {
			p.Remotes = p.Remotes[:10]
		}
	}
	return procs
}

func procFlag(args []string, name string) string {
	for i, arg := range args {
		if arg == name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(arg, name+"=") {
			return strings.TrimPrefix(arg, name+"=")
		}
	}
	return ""
}
