package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Machine is the state of the machine at one moment of a bench run: what can move a time
// without a change to the programs. It reads only CPU, power, thermal and load files. It never
// records the host name, user names, paths or environment values, because results files are
// committed (privateStrings checks this).
type Machine struct {
	Time string `json:"time"`
	// Governors counts the CPUs per cpufreq governor, for example {"performance": 16}.
	Governors map[string]int `json:"governors,omitempty"`
	// FreqMHz is the min, median and max of the current frequency of the CPUs.
	FreqMHz []int `json:"freq_mhz,omitempty"`
	// Boost is "on" or "off" when the kernel reports turbo or boost, else "".
	Boost string `json:"boost,omitempty"`
	// SMT is the SMT control of the kernel: on, off, forceoff or notsupported.
	SMT string `json:"smt,omitempty"`
	// Power is "ac", "battery" or "" (no power supply information).
	Power string `json:"power,omitempty"`
	// ThermalMaxC is the hottest thermal zone in degrees Celsius.
	ThermalMaxC float64 `json:"thermal_max_c,omitempty"`
	// Load is the 1, 5 and 15 minute load average.
	Load []float64 `json:"load,omitempty"`
	// MemAvailable is MemAvailable of /proc/meminfo in bytes.
	MemAvailable int64 `json:"mem_available_bytes,omitempty"`
	// Cmdline holds the kernel parameters that change timing (cmdlineKeys). Other parameters,
	// such as the boot image path or the root device, are not kept.
	Cmdline map[string]string `json:"cmdline,omitempty"`
}

// cmdlineKeys are the kernel parameters a results file keeps.
var cmdlineKeys = []string{
	"mitigations", "isolcpus", "nohz_full", "rcu_nocbs", "nosmt", "preempt", "idle",
	"intel_pstate", "amd_pstate", "processor.max_cstate", "intel_idle.max_cstate",
	"transparent_hugepage", "threadirqs", "cpufreq.default_governor",
}

// cmdlineValue is a value that can only be a setting: no slashes, no spaces.
var cmdlineValue = regexp.MustCompile(`^[A-Za-z0-9,._:=+-]*$`)

// readMachine reads the machine state under sys ("/" on a real machine, a test directory with
// the same layout in tests). Missing files leave their fields empty.
func readMachine(sys string) Machine {
	m := Machine{Time: time.Now().UTC().Format(time.RFC3339)}
	rd := func(p string) string {
		b, err := os.ReadFile(filepath.Join(sys, p))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	cpus, _ := filepath.Glob(filepath.Join(sys, "sys/devices/system/cpu/cpu[0-9]*"))
	var freqs []int
	for _, c := range cpus {
		rel, _ := filepath.Rel(sys, c)
		if g := rd(filepath.Join(rel, "cpufreq/scaling_governor")); g != "" {
			if m.Governors == nil {
				m.Governors = map[string]int{}
			}
			m.Governors[g]++
		}
		if f, err := strconv.Atoi(rd(filepath.Join(rel, "cpufreq/scaling_cur_freq"))); err == nil {
			freqs = append(freqs, f/1000)
		}
	}
	if len(freqs) > 0 {
		sort.Ints(freqs)
		m.FreqMHz = []int{freqs[0], freqs[len(freqs)/2], freqs[len(freqs)-1]}
	}
	switch {
	case rd("sys/devices/system/cpu/intel_pstate/no_turbo") == "1":
		m.Boost = "off"
	case rd("sys/devices/system/cpu/intel_pstate/no_turbo") == "0":
		m.Boost = "on"
	case rd("sys/devices/system/cpu/cpufreq/boost") == "1":
		m.Boost = "on"
	case rd("sys/devices/system/cpu/cpufreq/boost") == "0":
		m.Boost = "off"
	}
	m.SMT = rd("sys/devices/system/cpu/smt/control")
	supplies, _ := filepath.Glob(filepath.Join(sys, "sys/class/power_supply/*"))
	for _, s := range supplies {
		rel, _ := filepath.Rel(sys, s)
		if rd(filepath.Join(rel, "type")) != "Mains" {
			continue
		}
		if rd(filepath.Join(rel, "online")) == "1" {
			m.Power = "ac"
			break
		}
		m.Power = "battery"
	}
	zones, _ := filepath.Glob(filepath.Join(sys, "sys/class/thermal/thermal_zone*"))
	for _, z := range zones {
		rel, _ := filepath.Rel(sys, z)
		if t, err := strconv.Atoi(rd(filepath.Join(rel, "temp"))); err == nil && float64(t)/1000 > m.ThermalMaxC {
			m.ThermalMaxC = float64(t) / 1000
		}
	}
	if f := strings.Fields(rd("proc/loadavg")); len(f) >= 3 {
		for _, s := range f[:3] {
			v, _ := strconv.ParseFloat(s, 64)
			m.Load = append(m.Load, v)
		}
	}
	for _, l := range strings.Split(rd("proc/meminfo"), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "MemAvailable:" {
			kb, _ := strconv.ParseInt(f[1], 10, 64)
			m.MemAvailable = kb * 1024
		}
	}
	for _, p := range strings.Fields(rd("proc/cmdline")) {
		k, v, _ := strings.Cut(p, "=")
		if slices.Contains(cmdlineKeys, k) && cmdlineValue.MatchString(v) {
			if m.Cmdline == nil {
				m.Cmdline = map[string]string{}
			}
			m.Cmdline[k] = v
		}
	}
	return m
}

// privateStrings returns an error when data holds a home path, the host name or the user name.
// A run file is committed, so it must not name the machine or its users.
func privateStrings(data []byte, host, user string) error {
	for _, s := range []string{"/home/", "/Users/", "/root/"} {
		if bytes.Contains(data, []byte(s)) {
			return fmt.Errorf("the results file has a home path (%s)", s)
		}
	}
	if host = strings.TrimSpace(host); len(host) >= 3 && bytes.Contains(bytes.ToLower(data), []byte(strings.ToLower(host))) {
		return fmt.Errorf("the results file has the host name")
	}
	if user = strings.TrimSpace(user); len(user) >= 3 && bytes.Contains(bytes.ToLower(data), []byte(strings.ToLower(user))) {
		return fmt.Errorf("the results file has the user name")
	}
	return nil
}
