package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	a "mosaune/extensionkit/capabilities/acquisition/v1"
	"mosaune/extensionkit/modules"
)

// Every engine the server creates takes its limits from extensionLimits, so
// none escapes the shared budget.
func TestEveryServerEngineUsesTheSharedBudget(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "extension_budget.go" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		source := string(data)
		if strings.Contains(source, "DefaultLimits()") || strings.Contains(source, "Budget:") || strings.Contains(source, ".Budget =") {
			t.Fatal("engine limits outside extensionLimits in", name)
		}
		if strings.Contains(source, "runtime.New(") && !strings.Contains(source, "extensionLimits()") {
			t.Fatal("engine created without the shared budget in", name)
		}
	}
}

// Two different extensions run at the same time inside the shared budget,
// and everything they reserved is given back.
func TestExtensionsShareTheServerBudget(t *testing.T) {
	ctx := context.Background()
	before := extensionBudget.Usage()
	recognizer, err := newMediaRecognizer(ctx, "films")
	if err != nil {
		t.Fatal(err)
	}
	desc, code, err := modules.Lookup("acquisition")
	if err != nil {
		t.Fatal(err)
	}
	requests, err := loadFactProjector(ctx, desc, code, a.Capability)
	if err != nil {
		t.Fatal(err)
	}
	if u := extensionBudget.Usage(); u.Engines != before.Engines+2 || u.Jobs != before.Jobs {
		t.Fatalf("engines not counted: %+v", u)
	}
	var wg sync.WaitGroup
	failures := make(chan error, 8)
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := recognizer.recognize(ctx, []string{"Film (2001).mkv"}); err != nil {
				failures <- err
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := readAcquisitionConnectors(ctx, requests, connectorsCore, true); err != nil {
				failures <- err
			}
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		// The same engine refuses a second simultaneous call (ErrBusy); that
		// per-engine rule predates the budget. The budget must never refuse here.
		if strings.Contains(err.Error(), "budget") {
			t.Fatal("budget refused ordinary concurrent work", err)
		}
	}
	recognizer.close()
	_ = requests.engine.Close()
	if u := extensionBudget.Usage(); u.Engines != before.Engines || u.Jobs != before.Jobs || u.MemoryMiB != before.MemoryMiB {
		t.Fatalf("budget not given back: %+v, before %+v", u, before)
	}
}
