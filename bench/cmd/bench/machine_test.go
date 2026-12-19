package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, s := range files {
		f := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestReadMachine reads a fake sysfs and procfs. The kernel command line and the other files
// hold a home path, a user name and the host name: none of them may reach the record.
func TestReadMachine(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"sys/devices/system/cpu/cpu0/cpufreq/scaling_governor": "performance\n",
		"sys/devices/system/cpu/cpu1/cpufreq/scaling_governor": "performance\n",
		"sys/devices/system/cpu/cpu2/cpufreq/scaling_governor": "powersave\n",
		"sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq": "4200000\n",
		"sys/devices/system/cpu/cpu1/cpufreq/scaling_cur_freq": "3000000\n",
		"sys/devices/system/cpu/cpu2/cpufreq/scaling_cur_freq": "800000\n",
		"sys/devices/system/cpu/cpufreq/boost":                 "1\n",
		"sys/devices/system/cpu/smt/control":                   "on\n",
		"sys/class/power_supply/AC0/type":                      "Mains\n",
		"sys/class/power_supply/AC0/online":                    "1\n",
		"sys/class/power_supply/BAT0/type":                     "Battery\n",
		"sys/class/thermal/thermal_zone0/temp":                 "45000\n",
		"sys/class/thermal/thermal_zone1/temp":                 "61500\n",
		"proc/loadavg":                                         "1.50 0.75 0.25 2/900 12345\n",
		"proc/meminfo":                                         "MemTotal: 32000000 kB\nMemAvailable: 20000000 kB\n",
		"proc/cmdline":                                         "BOOT_IMAGE=/home/alice/vmlinuz root=UUID=1234 init=/Users/alice/init mitigations=off isolcpus=2,3 hostname=benchhost quiet nohz_full=/home/alice\n",
		"etc/hostname":                                         "benchhost\n",
	})
	m := readMachine(root)
	if m.Governors["performance"] != 2 || m.Governors["powersave"] != 1 {
		t.Errorf("Governors = %v", m.Governors)
	}
	if len(m.FreqMHz) != 3 || m.FreqMHz[0] != 800 || m.FreqMHz[1] != 3000 || m.FreqMHz[2] != 4200 {
		t.Errorf("FreqMHz = %v", m.FreqMHz)
	}
	if m.Boost != "on" || m.SMT != "on" || m.Power != "ac" || m.ThermalMaxC != 61.5 {
		t.Errorf("Boost %q SMT %q Power %q ThermalMaxC %v", m.Boost, m.SMT, m.Power, m.ThermalMaxC)
	}
	if len(m.Load) != 3 || m.Load[0] != 1.5 || m.MemAvailable != 20000000*1024 {
		t.Errorf("Load %v MemAvailable %d", m.Load, m.MemAvailable)
	}
	want := map[string]string{"mitigations": "off", "isolcpus": "2,3"}
	if len(m.Cmdline) != len(want) || m.Cmdline["mitigations"] != "off" || m.Cmdline["isolcpus"] != "2,3" {
		t.Errorf("Cmdline = %v, want %v", m.Cmdline, want)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := privateStrings(data, "benchhost", "alice"); err != nil {
		t.Errorf("%v: %s", err, data)
	}
	for _, s := range []string{"alice", "BOOT_IMAGE", "UUID"} {
		if strings.Contains(string(data), s) {
			t.Errorf("the record has %q: %s", s, data)
		}
	}
}

// TestPrivateStrings: the check finds home paths, the host name and the user name, in any case.
func TestPrivateStrings(t *testing.T) {
	for _, c := range []struct {
		data string
		bad  bool
	}{
		{`{"cpu": "AMD Ryzen 7"}`, false},
		{`{"notes": "/home/alice/x"}`, true},
		{`{"notes": "/Users/alice/x"}`, true},
		{`{"notes": "/root/go"}`, true},
		{`{"notes": "built on BenchHost"}`, true},
		{`{"notes": "run by Alice"}`, true},
	} {
		if err := privateStrings([]byte(c.data), "benchhost", "alice"); (err != nil) != c.bad {
			t.Errorf("%s: err %v, want bad %v", c.data, err, c.bad)
		}
	}
}
