package runtime

import (
	"context"
	"errors"
	"mosaune/extensionkit/examples/demo"
	"testing"
	"time"
)

func budget(t *testing.T, l BudgetLimits) *Budget {
	t.Helper()
	b, err := NewBudget(l)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func budgeted(t *testing.T, b *Budget) Limits {
	l := DefaultLimits()
	l.Modules = 1
	l.Timeout = 10 * time.Second
	l.Budget = b
	return l
}

func demoEngine(t *testing.T, l Limits) *Engine {
	t.Helper()
	e := engine(t, l)
	d := demo.Descriptor()
	if err := e.Load(context.Background(), d, demo.Code); err != nil {
		t.Fatal(err)
	}
	if err := e.Enable(d.ID); err != nil {
		t.Fatal(err)
	}
	return e
}

func search(e *Engine) error {
	_, err := e.Call(context.Background(), demo.Descriptor().ID, request("metadata.search.v1", "search", `{"kind":"films","title":"Voyage"}`))
	return err
}

// hold keeps one job of e running until the returned stop is called.
func hold(t *testing.T, e *Engine, b *Budget) func() error {
	t.Helper()
	before := b.Usage().Jobs
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := e.Call(ctx, "test.probe", request("test.probe.v1", "loop", `{}`))
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for b.Usage().Jobs == before && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if b.Usage().Jobs == before {
		cancel()
		t.Fatal("held job never started")
	}
	stopped := false
	stop := func() error {
		if stopped {
			return nil
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			return errors.New("held job did not stop")
		}
	}
	t.Cleanup(func() { _ = stop() })
	return stop
}

func idle(t *testing.T, b *Budget, engines int) {
	t.Helper()
	u := b.Usage()
	if u.Engines != engines || u.Jobs != 0 || u.MemoryMiB != 0 || len(u.Modules) != 0 {
		t.Fatalf("budget not returned: %+v", u)
	}
}

func TestBudgetValidation(t *testing.T) {
	good := BudgetLimits{Engines: 4, Jobs: 2, MemoryMiB: 256, ModuleJobs: 1, Wait: time.Second}
	if _, err := NewBudget(good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*BudgetLimits){
		"no engine":           func(l *BudgetLimits) { l.Engines = 0 },
		"no job":              func(l *BudgetLimits) { l.Jobs = 0 },
		"tiny memory":         func(l *BudgetLimits) { l.MemoryMiB = 8 },
		"module above global": func(l *BudgetLimits) { l.ModuleJobs = 3 },
		"negative wait":       func(l *BudgetLimits) { l.Wait = -time.Second },
		"endless wait":        func(l *BudgetLimits) { l.Wait = time.Hour },
	} {
		l := good
		change(&l)
		if _, err := NewBudget(l); err == nil {
			t.Fatal(name, "accepted")
		}
	}
}

func TestBudgetSharedByExtensionsRunningTogether(t *testing.T) {
	b := budget(t, BudgetLimits{Engines: 8, Jobs: 2, MemoryMiB: 1024, ModuleJobs: 2, Wait: 100 * time.Millisecond})
	probeEngine := engine(t, budgeted(t, b))
	probe(t, probeEngine)
	other := demoEngine(t, budgeted(t, b))

	t.Run("two extensions at once fit", func(t *testing.T) {
		stop := hold(t, probeEngine, b)
		if err := search(other); err != nil {
			t.Fatal("second extension refused", err)
		}
		if err := stop(); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		idle(t, b, 2)
	})

	t.Run("full budget refuses explicitly after the bounded wait", func(t *testing.T) {
		stopProbe := hold(t, probeEngine, b)
		// Keep the demo busy with a second probe engine instead: the demo
		// answers too fast to hold a job.
		second := engine(t, budgeted(t, b))
		probe(t, second)
		stopSecond := hold(t, second, b)
		start := time.Now()
		err := search(other)
		if !errors.Is(err, ErrBudget) || errors.Is(err, ErrBusy) {
			t.Fatal("full budget", err)
		}
		if waited := time.Since(start); waited < 90*time.Millisecond || waited > 2*time.Second {
			t.Fatal("bounded wait not applied", waited)
		}
		_ = stopProbe()
		if err := search(other); err != nil {
			t.Fatal("room given back", err)
		}
		_ = stopSecond()
		idle(t, b, 3)
		_ = second.Close()
		idle(t, b, 2)
	})

	t.Run("a waiting job starts as soon as room is given back", func(t *testing.T) {
		slow := budget(t, BudgetLimits{Engines: 4, Jobs: 1, MemoryMiB: 1024, ModuleJobs: 1, Wait: 5 * time.Second})
		a := engine(t, budgeted(t, slow))
		probe(t, a)
		c := demoEngine(t, budgeted(t, slow))
		stop := hold(t, a, slow)
		result := make(chan error, 1)
		go func() { result <- search(c) }()
		time.Sleep(50 * time.Millisecond)
		select {
		case err := <-result:
			t.Fatal("ran outside the budget", err)
		default:
		}
		_ = stop()
		select {
		case err := <-result:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("waiting job not woken")
		}
		idle(t, slow, 2)
	})
}

func TestBudgetKeepsRoomForOtherExtensions(t *testing.T) {
	b := budget(t, BudgetLimits{Engines: 8, Jobs: 3, MemoryMiB: 1024, ModuleJobs: 1, Wait: 50 * time.Millisecond})
	first := engine(t, budgeted(t, b))
	probe(t, first)
	same := engine(t, budgeted(t, b))
	probe(t, same)
	other := demoEngine(t, budgeted(t, b))
	stop := hold(t, first, b)
	if _, err := same.Call(context.Background(), "test.probe", request("test.probe.v1", "count", `{}`)); !errors.Is(err, ErrBudget) {
		t.Fatal("one extension took a second job", err)
	}
	if err := search(other); err != nil {
		t.Fatal("other extension starved", err)
	}
	_ = stop()
	if _, err := same.Call(context.Background(), "test.probe", request("test.probe.v1", "count", `{}`)); err != nil {
		t.Fatal(err)
	}
	idle(t, b, 3)
}

func TestBudgetCumulativeMemory(t *testing.T) {
	b := budget(t, BudgetLimits{Engines: 8, Jobs: 8, MemoryMiB: 128, ModuleJobs: 8, Wait: 50 * time.Millisecond})
	a := engine(t, budgeted(t, b))
	probe(t, a)
	c := engine(t, budgeted(t, b))
	probe(t, c)
	other := demoEngine(t, budgeted(t, b))
	stopA, stopC := hold(t, a, b), hold(t, c, b)
	if u := b.Usage(); u.MemoryMiB != 128 || u.Modules["test.probe"] != 2 {
		t.Fatalf("reserved memory %+v", u)
	}
	if err := search(other); !errors.Is(err, ErrBudget) {
		t.Fatal("memory ceiling exceeded", err)
	}
	_ = stopA()
	if err := search(other); err != nil {
		t.Fatal(err)
	}
	_ = stopC()

	large := budgeted(t, b)
	large.MemoryMiB = 256
	big := engine(t, large)
	start := time.Now()
	if err := big.Load(context.Background(), demo.Descriptor(), demo.Code); !errors.Is(err, ErrBudget) || time.Since(start) > 40*time.Millisecond {
		t.Fatal("job larger than the whole budget must be refused at once", err, time.Since(start))
	}
	idle(t, b, 4)
}

func TestBudgetLiveEngines(t *testing.T) {
	b := budget(t, BudgetLimits{Engines: 2, Jobs: 2, MemoryMiB: 512, ModuleJobs: 2, Wait: 50 * time.Millisecond})
	a := engine(t, budgeted(t, b))
	engine(t, budgeted(t, b))
	if _, err := New(context.Background(), budgeted(t, b)); !errors.Is(err, ErrBudget) {
		t.Fatal("engine ceiling exceeded", err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	_ = a.Close() // a second Close must not give the slot back twice
	idle(t, b, 1)
	engine(t, budgeted(t, b))
	if _, err := New(context.Background(), budgeted(t, b)); !errors.Is(err, ErrBudget) {
		t.Fatal("slot given back twice", err)
	}
	bad := budgeted(t, b)
	bad.MemoryMiB = 1
	if _, err := New(context.Background(), bad); err == nil || errors.Is(err, ErrBudget) {
		t.Fatal("invalid limits must fail before the budget", err)
	}
	idle(t, b, 2)
}

func TestBudgetWaitEndsWithCallerOrEngine(t *testing.T) {
	b := budget(t, BudgetLimits{Engines: 4, Jobs: 1, MemoryMiB: 512, ModuleJobs: 1, Wait: 10 * time.Second})
	a := engine(t, budgeted(t, b))
	probe(t, a)
	waiting := demoEngine(t, budgeted(t, b))
	stop := hold(t, a, b)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := waiting.Call(ctx, demo.Descriptor().ID, request("metadata.search.v1", "search", `{"kind":"films","title":"Voyage"}`)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("caller deadline ignored", err)
	}

	result := make(chan error, 1)
	go func() { result <- search(waiting) }()
	time.Sleep(50 * time.Millisecond)
	if err := waiting.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, ErrUnavailable) {
			t.Fatal("closed engine", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("closing the engine did not end the wait")
	}
	_ = stop()
	idle(t, b, 1)
}

// #28: a call waiting for the shared budget is bound to the module generation
// it was admitted for. Disable or Unload ends the wait at once; enabling the
// module again does not revive the old call, while a new call succeeds as
// soon as room is given back.
func TestBudgetWaitEndsWithModuleGeneration(t *testing.T) {
	b := budget(t, BudgetLimits{Engines: 4, Jobs: 1, MemoryMiB: 512, ModuleJobs: 1, Wait: 10 * time.Second})
	a := engine(t, budgeted(t, b))
	probe(t, a)
	waiting := demoEngine(t, budgeted(t, b))
	id := demo.Descriptor().ID
	started := func(t *testing.T) chan error {
		result := make(chan error, 1)
		go func() { result <- search(waiting) }()
		time.Sleep(50 * time.Millisecond)
		select {
		case err := <-result:
			t.Fatal("ran outside the budget", err)
		default:
		}
		return result
	}
	ended := func(t *testing.T, result chan error, what string) error {
		t.Helper()
		select {
		case err := <-result:
			return err
		case <-time.After(time.Second):
			t.Fatal(what, "did not end the wait")
			return nil
		}
	}
	stop := hold(t, a, b)

	t.Run("disable then enable again", func(t *testing.T) {
		old := started(t)
		if err := waiting.Disable(id); err != nil {
			t.Fatal(err)
		}
		if err := waiting.Enable(id); err != nil {
			t.Fatal(err)
		}
		if err := ended(t, old, "disable"); !errors.Is(err, ErrUnavailable) {
			t.Fatal("old call revived by the new generation", err)
		}
		fresh := started(t)
		if err := stop(); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if err := ended(t, fresh, "freed room"); err != nil {
			t.Fatal("new call after re-enabling", err)
		}
		idle(t, b, 2)
	})

	t.Run("unload", func(t *testing.T) {
		stop := hold(t, a, b)
		old := started(t)
		unloaded := make(chan error, 1)
		go func() { unloaded <- waiting.Unload(id) }()
		if err := ended(t, old, "unload"); !errors.Is(err, ErrUnavailable) {
			t.Fatal("unloaded module", err)
		}
		select {
		case err := <-unloaded:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("unload waited for the budget")
		}
		_ = stop()
		idle(t, b, 2)
	})
}

// #29: admission waits only as long as the request; once started, the engine
// keeps its own lifetime after the request ends.
func TestBudgetAdmissionFollowsTheRequest(t *testing.T) {
	b := budget(t, BudgetLimits{Engines: 1, Jobs: 2, MemoryMiB: 512, ModuleJobs: 2, Wait: 10 * time.Second})
	first := engine(t, budgeted(t, b))
	request, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := NewWithLifetime(request, context.Background(), budgeted(t, b)); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > time.Second {
		t.Fatal("admission ignored the request deadline", err, time.Since(start))
	}
	idle(t, b, 1)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	request, cancel = context.WithCancel(context.Background())
	e, err := NewWithLifetime(request, context.Background(), budgeted(t, b))
	if err != nil {
		t.Fatal("room given back", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	cancel()
	d := demo.Descriptor()
	if err := e.Load(context.Background(), d, demo.Code); err != nil {
		t.Fatal("engine ended with the request", err)
	}
	if err := e.Enable(d.ID); err != nil {
		t.Fatal(err)
	}
	if err := search(e); err != nil {
		t.Fatal(err)
	}
}
