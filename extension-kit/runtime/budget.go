package runtime

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrBudget reports that the host-wide budget shared by every extension engine
// stayed full for the whole bounded wait. The work is refused, never queued
// without limit and never run outside the budget.
var ErrBudget = errors.New("host extension budget reached; retry later")

// BudgetLimits are host choices, never read from a guest. Per-engine Limits
// still bound each module; a budget bounds what all engines do together.
type BudgetLimits struct {
	// Engines bounds live engines (each one owns a compiler and module code).
	Engines int
	// Jobs bounds simultaneous compilations and invocations, all engines together.
	Jobs int
	// MemoryMiB bounds the sum of the linear-memory ceilings of running jobs.
	// Each job reserves its engine's whole ceiling, not what it happens to use.
	MemoryMiB uint32
	// ModuleJobs bounds simultaneous jobs of one module ID across engines, so a
	// busy extension leaves room for the others.
	ModuleJobs int
	// Wait bounds how long work waits for room before ErrBudget.
	Wait time.Duration
}

func (l BudgetLimits) validate() error {
	if l.Engines < 1 || l.Engines > 256 || l.Jobs < 1 || l.Jobs > 64 || l.MemoryMiB < 16 || l.MemoryMiB > 16384 || l.ModuleJobs < 1 || l.ModuleJobs > l.Jobs || l.Wait < 0 || l.Wait > time.Minute {
		return errors.New("invalid host budget")
	}
	return nil
}

// Budget is shared by the engines of one host process.
type Budget struct {
	mu      sync.Mutex
	limits  BudgetLimits
	engines int
	jobs    int
	memory  uint32
	modules map[string]int
	wake    chan struct{}
}

// BudgetUsage is a snapshot for diagnostics and tests.
type BudgetUsage struct {
	Engines, Jobs int
	MemoryMiB     uint32
	Modules       map[string]int
}

func NewBudget(l BudgetLimits) (*Budget, error) {
	if err := l.validate(); err != nil {
		return nil, err
	}
	return &Budget{limits: l, modules: map[string]int{}, wake: make(chan struct{})}, nil
}

func (b *Budget) Limits() BudgetLimits { return b.limits }

func (b *Budget) Usage() BudgetUsage {
	b.mu.Lock()
	defer b.mu.Unlock()
	modules := make(map[string]int, len(b.modules))
	for id, n := range b.modules {
		modules[id] = n
	}
	return BudgetUsage{Engines: b.engines, Jobs: b.jobs, MemoryMiB: b.memory, Modules: modules}
}

// wait blocks until fits reports room (and reserves it), the bounded wait
// ends (ErrBudget) or ctx ends. fits runs with b.mu held.
func (b *Budget) wait(ctx context.Context, fits func() bool) error {
	var timer <-chan time.Time
	for {
		b.mu.Lock()
		if fits() {
			b.mu.Unlock()
			return nil
		}
		wake := b.wake
		b.mu.Unlock()
		if timer == nil {
			if b.limits.Wait == 0 {
				return ErrBudget
			}
			t := time.NewTimer(b.limits.Wait)
			defer t.Stop()
			timer = t.C
		}
		select {
		case <-wake:
		case <-timer:
			return ErrBudget
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// signal wakes every waiter; it runs with b.mu held.
func (b *Budget) signal() {
	close(b.wake)
	b.wake = make(chan struct{})
}

func (b *Budget) acquireEngine(ctx context.Context) error {
	return b.wait(ctx, func() bool {
		if b.engines >= b.limits.Engines {
			return false
		}
		b.engines++
		return true
	})
}

func (b *Budget) releaseEngine() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.engines--
	b.signal()
}

func (b *Budget) acquireJob(ctx context.Context, module string, memory uint32) error {
	if memory > b.limits.MemoryMiB {
		// Can never fit: refuse at once instead of waiting.
		return ErrBudget
	}
	return b.wait(ctx, func() bool {
		if b.jobs >= b.limits.Jobs || b.memory+memory > b.limits.MemoryMiB || b.modules[module] >= b.limits.ModuleJobs {
			return false
		}
		b.jobs++
		b.memory += memory
		b.modules[module]++
		return true
	})
}

func (b *Budget) releaseJob(module string, memory uint32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.jobs--
	b.memory -= memory
	if b.modules[module]--; b.modules[module] == 0 {
		delete(b.modules, module)
	}
	b.signal()
}
