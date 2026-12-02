package server

import (
	"strings"
	"testing"
)

// Python cells: saved with the SQL cell they read; a chart may draw one;
// they cannot read a chart or text cell; the browser is told where Python
// comes from, and the worker's script may reach only that.
func TestPythonCells(t *testing.T) {
	h := newHarness(t)
	h.person(ana)
	cells := func(input, chartOf string) map[string]any {
		return map[string]any{"title": "Py", "cells": []map[string]any{
			{"id": "q1", "type": "sql", "source": "SELECT 1 AS x"},
			{"id": "t1", "type": "text", "source": "hello"},
			{"id": "p1", "type": "python", "source": "df.describe()", "input": input},
			{"id": "c1", "type": "chart", "source": "", "chart": map[string]any{"cell": chartOf, "kind": "bar"}},
		}}
	}
	code, nb := h.do(ana, "POST", "/api/v1/notebooks", cells("q1", "p1"))
	if code != 201 && code != 200 {
		t.Fatalf("a Python cell reading a SQL cell, drawn by a chart: %d %v", code, nb)
	}
	got := nb["cells"].([]any)[2].(map[string]any)
	if got["type"] != "python" || got["input"] != "q1" {
		t.Fatalf("saved as %v", got)
	}
	if code, out := h.do(ana, "POST", "/api/v1/notebooks", cells("t1", "")); code != 400 || !strings.Contains(out["error"].(string), "Python cell") {
		t.Fatalf("a Python cell reading a text cell: %d %v", code, out)
	}
	if code, _ := h.do(ana, "POST", "/api/v1/notebooks", cells("", "t1")); code != 400 {
		t.Fatalf("a chart of a text cell: %d", code)
	}
	if !strings.Contains(h.s.pythonWorkerCSP(), "connect-src 'self' https://cdn.jsdelivr.net") || !strings.Contains(h.s.pythonWorkerCSP(), "default-src 'none'") {
		t.Fatalf("worker policy: %s", h.s.pythonWorkerCSP())
	}
	h.s.cfg.PythonURL = "off"
	if info := h.s.pythonInfo(); info["url"] != "" {
		t.Fatalf("off: %v", info)
	}
}
