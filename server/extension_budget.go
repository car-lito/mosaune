package main

import (
	runtime "mosaune/extensionkit/runtime"
	"time"
)

// extensionBudget is shared by every WASI engine of the server (E3 lot 5).
// Per-engine limits still bound each module; this budget bounds what all
// extensions do together: live engines, simultaneous jobs, the sum of their
// memory ceilings and the share of a single module. Work that finds no room
// within Wait is refused with runtime.ErrBudget.
//
// PROVISIONAL values: they only keep today's workloads running. The final
// thresholds come from the ARM64 measurements planned in E3-AUDIT (lot 5).
var extensionBudget = mustExtensionBudget(runtime.BudgetLimits{
	Engines:    32,
	Jobs:       8,
	MemoryMiB:  768,
	ModuleJobs: 4,
	Wait:       10 * time.Second,
})

func mustExtensionBudget(l runtime.BudgetLimits) *runtime.Budget {
	b, err := runtime.NewBudget(l)
	if err != nil {
		panic(err)
	}
	return b
}

// extensionLimits is the only source of engine limits in the server: callers
// adjust per-engine bounds but keep the shared budget.
func extensionLimits() runtime.Limits {
	l := runtime.DefaultLimits()
	l.Budget = extensionBudget
	return l
}
