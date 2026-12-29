package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMinute(t *testing.T) {
	m := newMinute(time.Now())
	m.add(figures{"cpu": 10, "speed": 100})
	m.add(figures{"cpu": 30, "speed": 60})
	m.add(figures{"cpu": 20})
	all := slices.Concat(statusColumns, serverColumns)
	want := map[string]any{"cpu": 20.0, "cpu_max": 30.0, "speed": 80.0, "speed_min": 60.0, "npcs": nil, "swap": nil}
	for i, x := range m.row(all) {
		if w, ok := want[all[i]]; ok && w != x {
			t.Errorf("%s = %v, want %v", all[i], x, w)
		}
	}
}

func TestStatusTable(t *testing.T) {
	all := ""
	for _, m := range migrations {
		all += strings.Join(m, "\n")
	}
	for _, c := range slices.Concat(statusColumns, serverColumns) {
		if !strings.Contains(all, "\t"+c+" FLOAT NULL") && !strings.Contains(all, "\t"+c+" DOUBLE NULL") {
			t.Errorf("no column %s", c)
		}
	}
}

func TestReadProcess(t *testing.T) {
	p, ok := readProcess(os.Getpid())
	if !ok || p.memory < 1<<20 || p.threads < 1 {
		t.Fatal(p, ok)
	}
	if c, boot := readCPU(); len(c) < 2 || c[0].total <= 0 || boot == 0 {
		t.Fatal(c, boot)
	}
}
