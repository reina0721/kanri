package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// SubprocessOutcome records orthogonal facts about a child gate process so
// timeout/interruption can never be masked by a trapped signal exiting zero.
type SubprocessOutcome struct {
	TimedOut    bool
	Interrupted bool
	ExitCode    int
	WaitErr     error
}

// Failed reports whether any independent termination or exit condition failed.
func (o SubprocessOutcome) Failed() bool {
	return o.TimedOut || o.Interrupted || o.ExitCode != 0 || o.WaitErr != nil
}

// FormatFacts renders every non-nominal fact independently without nesting one inside another.
func (o SubprocessOutcome) FormatFacts() string {
	var facts []string
	if o.TimedOut {
		facts = append(facts, "timedOut=true")
	}
	if o.Interrupted {
		facts = append(facts, "interrupted=true")
	}
	if o.ExitCode != 0 || o.TimedOut || o.Interrupted {
		facts = append(facts, fmt.Sprintf("exitCode=%d", o.ExitCode))
	}
	if o.WaitErr != nil && o.ExitCode == 0 {
		facts = append(facts, fmt.Sprintf("waitErr=%v", o.WaitErr))
	}
	return strings.Join(facts, ", ")
}

var pidPpidLine = regexp.MustCompile(`^(\d+)\s+(\d+)$`)

// ParsePidPpidLines parses lines containing "<pid> <ppid>" pairs.
func ParsePidPpidLines(output string) [][2]int {
	var rows [][2]int
	for line := range strings.SplitSeq(output, "\n") {
		m := pidPpidLine.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) != 3 {
			continue
		}
		pid, err1 := strconv.Atoi(m[1])
		ppid, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil {
			rows = append(rows, [2]int{pid, ppid})
		}
	}
	return rows
}

// CollectDescendants walks a (pid, ppid) snapshot in cycle-safe breadth-first order.
func CollectDescendants(rootPID int, rows [][2]int) []int {
	byParent := map[int][]int{}
	for _, pair := range rows {
		pid, ppid := pair[0], pair[1]
		byParent[ppid] = append(byParent[ppid], pid)
	}
	seen := map[int]bool{rootPID: true}
	queue := []int{rootPID}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for _, child := range byParent[parent] {
			if !seen[child] {
				seen[child] = true
				queue = append(queue, child)
			}
		}
	}
	var out []int
	// Re-walk in deterministic breadth-first discovery order.
	seen = map[int]bool{rootPID: true}
	queue = []int{rootPID}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for _, child := range byParent[parent] {
			if !seen[child] {
				seen[child] = true
				out = append(out, child)
				queue = append(queue, child)
			}
		}
	}
	return out
}

// TaskkillArgLists builds ordered taskkill invocations for rootPID followed by each captured descendant,
// ensuring surviving grandchildren are reaped even if an intermediate process already exited.
func TaskkillArgLists(rootPID int, descendants []int) [][]string {
	targets := append([]int{rootPID}, descendants...)
	out := make([][]string, 0, len(targets))
	for _, pid := range targets {
		out = append(out, []string{"/PID", strconv.Itoa(pid), "/T", "/F"})
	}
	return out
}

func terminateProcessTree(proc *os.Process) {
	if proc == nil || proc.Pid <= 0 {
		return
	}
	if runtime.GOOS == "windows" {
		// Snapshot process table via PowerShell CIM so descendants survive parent exit inspection.
		psCmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			"Get-CimInstance Win32_Process | ForEach-Object { \"$($_.ProcessId) $($_.ParentProcessId)\" }")
		var descendants []int
		if out, err := psCmd.Output(); err == nil {
			descendants = CollectDescendants(proc.Pid, ParsePidPpidLines(string(out)))
		}
		for _, args := range TaskkillArgLists(proc.Pid, descendants) {
			_ = exec.Command("taskkill.exe", args...).Run() // Process may have exited between snapshot and kill; ESRCH-equivalent is expected.
		}
		return
	}
	_ = proc.Kill() // Fallback termination when child process already exited or OS rejects signal.
}
