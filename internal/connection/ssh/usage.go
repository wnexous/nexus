package ssh

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Usage is what a server uses of itself at a moment. Sizes are in bytes.
type Usage struct {
	Host      string    `json:"host"`
	System    string    `json:"system"` // like "Ubuntu 24.04.1 LTS"
	Kernel    string    `json:"kernel"`
	Uptime    int64     `json:"uptime"` // seconds
	CPUs      int       `json:"cpus"`
	CPU       float64   `json:"cpu"`  // percent of all of them, over a second
	Load      []float64 `json:"load"` // of the last 1, 5 and 15 minutes
	Memory    int64     `json:"memory"`
	MemoryOf  int64     `json:"memory_of"`
	Swap      int64     `json:"swap"`
	SwapOf    int64     `json:"swap_of"`
	Disks     []Disk    `json:"disks"`
	Processes []Process `json:"processes"` // the programs that take the most memory, the largest first
}

// Disk is a file system: the server's root, and the home of the user if it
// is on another one.
type Disk struct {
	Mount string `json:"mount"`
	Used  int64  `json:"used"`
	Of    int64  `json:"of"`
}

// Process is a program, with all its processes together.
type Process struct {
	Name   string `json:"name"`
	Count  int    `json:"count"`
	Memory int64  `json:"memory"`
}

// UsageCommand is the command that prints what ParseUsage reads: each part
// after a line with its name. It only reads, from /proc, and asks for
// nothing that a small Linux lacks.
func UsageCommand() string {
	return `echo '== host'; uname -n
echo '== kernel'; uname -r
echo '== system'; ( . /etc/os-release 2>/dev/null; echo "$PRETTY_NAME" )
echo '== stat'; head -n 1 /proc/stat; sleep 1; head -n 1 /proc/stat
echo '== cpus'; grep -c '^processor' /proc/cpuinfo
echo '== load'; cat /proc/loadavg
echo '== uptime'; cat /proc/uptime
echo '== memory'; cat /proc/meminfo
echo '== disks'; df -Pk / 2>/dev/null | tail -n 1; df -Pk "$HOME" 2>/dev/null | tail -n 1
echo '== processes'
ps -eo rss=,comm= 2>/dev/null | awk '{ m = $1; $1 = ""; sub(/^ +/, ""); r[$0] += m; n[$0]++ } END { for (k in r) if (r[k] > 0) print r[k], n[k], k }' | sort -rn | head -n 8`
}

// ParseUsage reads what UsageCommand printed. What the server didn't tell
// stays zero; without its memory it is no Linux, and an error.
func ParseUsage(out string) (Usage, error) {
	u := Usage{Load: []float64{}, Disks: []Disk{}, Processes: []Process{}}
	parts := map[string][]string{}
	part := ""
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(line, "== "); ok {
			part = name
		} else if line != "" {
			parts[part] = append(parts[part], line)
		}
	}
	first := func(name string) string {
		if len(parts[name]) == 0 {
			return ""
		}
		return parts[name][0]
	}
	u.Host, u.Kernel, u.System = first("host"), first("kernel"), first("system")
	u.CPUs, _ = strconv.Atoi(first("cpus"))
	if f := strings.Fields(first("uptime")); len(f) > 0 {
		seconds, _ := strconv.ParseFloat(f[0], 64)
		u.Uptime = int64(seconds)
	}
	for i, f := range strings.Fields(first("load")) {
		if i == 3 {
			break
		}
		n, _ := strconv.ParseFloat(f, 64)
		u.Load = append(u.Load, n)
	}
	if stat := parts["stat"]; len(stat) == 2 {
		busy, all := cpuTimes(stat[0])
		busyThen, allThen := cpuTimes(stat[1])
		if allThen > all {
			u.CPU = min(100, max(0, float64(busyThen-busy)/float64(allThen-all)*100))
		}
	}
	memory := map[string]int64{}
	for _, line := range parts["memory"] {
		if name, value, ok := strings.Cut(line, ":"); ok {
			if f := strings.Fields(value); len(f) > 0 {
				n, _ := strconv.ParseInt(f[0], 10, 64)
				memory[name] = n << 10
			}
		}
	}
	u.MemoryOf, u.SwapOf = memory["MemTotal"], memory["SwapTotal"]
	if u.MemoryOf == 0 {
		return u, errors.New("this server didn't tell its memory: only a Linux, with /proc, tells what it uses")
	}
	u.Memory, u.Swap = u.MemoryOf-memory["MemAvailable"], u.SwapOf-memory["SwapFree"]
	for _, line := range parts["disks"] {
		// The file system, its blocks, used, free, percent and mount.
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		used, _ := strconv.ParseInt(f[2], 10, 64)
		free, _ := strconv.ParseInt(f[3], 10, 64)
		disk := Disk{Mount: strings.Join(f[5:], " "), Used: used << 10, Of: (used + free) << 10}
		if disk.Of > 0 && !slices.ContainsFunc(u.Disks, func(d Disk) bool { return d.Mount == disk.Mount }) {
			u.Disks = append(u.Disks, disk)
		}
	}
	for _, line := range parts["processes"] {
		f := strings.SplitN(line, " ", 3)
		if len(f) < 3 {
			continue
		}
		kb, _ := strconv.ParseInt(f[0], 10, 64)
		count, _ := strconv.Atoi(f[1])
		u.Processes = append(u.Processes, Process{Name: f[2], Count: count, Memory: kb << 10})
	}
	return u, nil
}

// cpuTimes are the time the processors were busy and all their time, of the
// first line of /proc/stat: user, nice, system, idle, iowait, irq, softirq
// and steal. What follows, of guests, is already in user and nice.
func cpuTimes(line string) (busy, all int64) {
	for i, f := range strings.Fields(line) {
		if i == 0 || i > 8 {
			continue
		}
		n, _ := strconv.ParseInt(f, 10, 64)
		all += n
		if i != 4 && i != 5 {
			busy += n
		}
	}
	return busy, all
}
