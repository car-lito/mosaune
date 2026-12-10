package main

import (
	"context"
	"errors"
	runtime "mosaune/extensionkit/runtime"
	"net/http"
	"time"
)

// errExtensionsBusy is the visible form of runtime.ErrBudget: nothing is wrong
// with the package, every extension slot was taken for the whole bounded wait.
var errExtensionsBusy = errors.New("Les extensions sont très sollicitées en ce moment. Réessayez dans quelques instants ; aucun paquet n’est en cause.")

// extensionFailure keeps the cause of a failed extension start or call: the
// request's own cancellation, a temporary saturation of the shared budget,
// otherwise fallback (a real package or module defect).
func extensionFailure(ctx context.Context, err, fallback error) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	if errors.Is(err, runtime.ErrBudget) || errors.Is(err, errExtensionsBusy) {
		return errExtensionsBusy
	}
	return fallback
}

// providerProblem answers a failed provider request: a saturation is a
// temporary 503 with Retry-After, anything else stays a 502.
func providerProblem(w http.ResponseWriter, err error) {
	extensionProblem(w, err, 502)
}

// extensionProblem answers with status, except for a full extension budget:
// a temporary 503 with Retry-After, whatever the operation (a search, or the
// installation or restoration of a package, whose real version conflicts
// keep their 409).
func extensionProblem(w http.ResponseWriter, err error, status int) {
	if errors.Is(err, errExtensionsBusy) {
		w.Header().Set("Retry-After", "5")
		status = 503
	}
	problem(w, status, err.Error())
}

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
