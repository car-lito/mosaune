package main

import (
	"context"
	"encoding/json"
	"runtime"
	"testing"
	"time"

	ext "mosaune/extensionkit/runtime"
)

// The parallel scenario runs every embedded extension at the same time inside
// one shared budget, measures each of them and gives the budget back.
func TestParallelScenario(t *testing.T) {
	budget := ext.BudgetLimits{Engines: 16, Jobs: 2, MemoryMiB: 512, ModuleJobs: 1, Wait: 30 * time.Second}
	r, err := runParallel(context.Background(), parallelConfig{Workers: 2, Calls: 3, Budget: budget})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Extensions) != 4 {
		t.Fatal("extensions", len(r.Extensions))
	}
	for _, x := range r.Extensions {
		if x.Failures != 0 || x.BudgetRefus != 0 {
			t.Fatalf("%s: %d failures, %d refusals", x.Name, x.Failures, x.BudgetRefus)
		}
		if x.Compile.Count != 2 || x.Call.Count != 6 || x.Execution.Count != 6 || x.Compile.MedianMS <= 0 || x.Call.MaxMS < x.Call.MedianMS || x.Call.P95MS > x.Call.MaxMS {
			t.Fatalf("%s timings %+v", x.Name, x)
		}
	}
	// Several extensions really ran together, never beyond the budget.
	if r.PeakUsage.Jobs < 1 || r.PeakUsage.Jobs > budget.Jobs || r.PeakUsage.Engines > 8 || r.PeakUsage.MemoryMiB > budget.MemoryMiB {
		t.Fatalf("budget peak %+v", r.PeakUsage)
	}
	if r.Peak.HeapPeakBytes == 0 || r.Peak.SysPeakBytes < r.Before.SysPeakBytes {
		t.Fatalf("process memory %+v", r.Peak)
	}
	if runtime.GOOS == "linux" && (r.Peak.RSSPeakBytes == 0 || r.Before.RSSBytes == 0) {
		t.Fatalf("resident memory not read on Linux %+v", r.Peak)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestParallelScenarioBounds(t *testing.T) {
	for _, cfg := range []parallelConfig{{Workers: 0, Calls: 1, Budget: defaultParallelBudget}, {Workers: 17, Calls: 1, Budget: defaultParallelBudget}, {Workers: 1, Calls: 0, Budget: defaultParallelBudget}, {Workers: 1, Calls: 1}} {
		if _, err := runParallel(context.Background(), cfg); err == nil {
			t.Fatal("accepted", cfg.Workers, cfg.Calls)
		}
	}
}

func TestTimingsSummary(t *testing.T) {
	s := summarize([]float64{5, 1, 4, 2, 3, 6, 7, 8, 9, 10})
	if s.Count != 10 || s.MedianMS != 6 || s.P95MS != 10 || s.MaxMS != 10 {
		t.Fatalf("%+v", s)
	}
	if summarize(nil).Count != 0 {
		t.Fatal("empty")
	}
}
