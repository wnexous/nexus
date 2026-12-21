package ssh

import (
	"testing"
)

func TestParseUsage(t *testing.T) {
	u, err := ParseUsage(`== host
box
== kernel
6.8.0
== system
Ubuntu 24.04.1 LTS
== stat
cpu  100 0 100 800 0 0 0 0 50 0
cpu  150 0 125 1100 25 0 0 0 90 0
== cpus
8
== load
0.52 0.40 0.31 2/900 12345
== uptime
3600.55 28000.10
== memory
MemTotal:       16000 kB
MemFree:         1000 kB
MemAvailable:    6000 kB
SwapTotal:       2000 kB
SwapFree:        1500 kB
== disks
/dev/sda1 1000 600 300 67% /
/dev/sda1 1000 600 300 67% /
/dev/sdb1 5000 100 4900 2% /home/my files
== processes
4000 3 node
100 1 Web Content
`)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "box" || u.System != "Ubuntu 24.04.1 LTS" || u.CPUs != 8 || u.Uptime != 3600 || len(u.Load) != 3 || u.Load[0] != 0.52 {
		t.Errorf("the machine: %+v", u)
	}
	if u.CPU != 18.75 { // 75 busy of 400
		t.Errorf("cpu: %v", u.CPU)
	}
	if u.Memory != 10000<<10 || u.MemoryOf != 16000<<10 || u.Swap != 500<<10 || u.SwapOf != 2000<<10 {
		t.Errorf("memory: %+v", u)
	}
	// The home is told only when it is on a disk of its own.
	if len(u.Disks) != 2 || u.Disks[0] != (Disk{"/", 600 << 10, 900 << 10}) || u.Disks[1].Mount != "/home/my files" {
		t.Errorf("disks: %+v", u.Disks)
	}
	if len(u.Processes) != 2 || u.Processes[0] != (Process{"node", 3, 4000 << 10}) || u.Processes[1].Name != "Web Content" {
		t.Errorf("processes: %+v", u.Processes)
	}
	if _, err := ParseUsage("sh: head: not found\n"); err == nil {
		t.Error("what is no Linux gave no error")
	}
}

// The command, in a real shell of this Linux.
func TestUsageCommand(t *testing.T) {
	u, err := ParseUsage(sh(t, t.TempDir(), UsageCommand(), ""))
	if err != nil {
		t.Fatal(err)
	}
	if u.Host == "" || u.CPUs == 0 || u.Uptime == 0 || u.Memory <= 0 || u.Memory > u.MemoryOf || len(u.Disks) == 0 || len(u.Load) != 3 {
		t.Errorf("usage: %+v", u)
	}
}
