package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"mosaune/extensionkit/examples/demo"
	"mosaune/extensionkit/modules"
	"mosaune/extensionkit/protocol"
	ext "mosaune/extensionkit/runtime"
)

// Parallel scenario (E3 lot 5b): several embedded extensions run at the same
// time, each in several engines, inside one shared budget, as in the server.
// It measures the process memory and the compilation and call times; it
// fixes no threshold (lot 5c measures on ARM64). Only modules built from this
// repository run: the demo and the official recognizers, on synthetic names.

type parallelConfig struct {
	Workers, Calls int
	Budget         ext.BudgetLimits
}

// defaultParallelBudget mirrors the server's PROVISIONAL budget.
var defaultParallelBudget = ext.BudgetLimits{Engines: 32, Jobs: 8, MemoryMiB: 768, ModuleJobs: 4, Wait: 10 * time.Second}

type labExtension struct {
	Name        string
	Interpreter bool
	load        func() (protocol.Descriptor, []byte, error)
	request     func(protocol.Descriptor) protocol.Request
}

func labExtensions() []labExtension {
	recognizer := func(kind string, path string) labExtension {
		return labExtension{
			Name:        kind,
			Interpreter: true, // as the server runs recognizers
			load:        func() (protocol.Descriptor, []byte, error) { return modules.Lookup(kind) },
			request: func(d protocol.Descriptor) protocol.Request {
				payload, _ := json.Marshal(map[string][]string{"paths": {path}})
				return protocol.Request{Protocol: protocol.Version, ID: "lab-recognize", Capability: d.Capabilities[0], Operation: "recognize", Payload: payload}
			},
		}
	}
	return []labExtension{
		{
			Name: "demo",
			load: func() (protocol.Descriptor, []byte, error) { return demo.Descriptor(), demo.Code, nil },
			request: func(protocol.Descriptor) protocol.Request {
				return protocol.Request{Protocol: 1, ID: "lab-search", Capability: "metadata.search.v1", Operation: "search", Payload: json.RawMessage(`{"kind":"films","title":"Voyage"}`)}
			},
		},
		recognizer("films", "Film Fictif (2001).mkv"),
		recognizer("series", "Serie Fictive S01E02.mkv"),
		recognizer("music", "Artiste Fictif/Album Fictif/01 Titre.flac"),
	}
}

type timings struct {
	Count    int     `json:"count"`
	MedianMS float64 `json:"medianMs"`
	P95MS    float64 `json:"p95Ms"`
	MaxMS    float64 `json:"maxMs"`
}

func summarize(samples []float64) timings {
	if len(samples) == 0 {
		return timings{}
	}
	s := slices.Clone(samples)
	slices.Sort(s)
	return timings{Count: len(s), MedianMS: s[len(s)/2], P95MS: s[(len(s)*95+99)/100-1], MaxMS: s[len(s)-1]}
}

type extensionReport struct {
	Name        string  `json:"name"`
	Mode        string  `json:"mode"`
	Engines     int     `json:"engines"`
	Compile     timings `json:"compile"`
	Call        timings `json:"call"`
	Execution   timings `json:"execution"`
	BudgetRefus int     `json:"budgetRefusals"`
	Failures    int     `json:"failures"`
}

type processMemory struct {
	// Go runtime figures, available everywhere.
	HeapPeakBytes uint64 `json:"goHeapPeakBytes"`
	SysPeakBytes  uint64 `json:"goReservedPeakBytes"`
	// Operating-system figures (Linux /proc/self/status); 0 when unavailable.
	RSSBytes     uint64 `json:"rssBytes"`
	RSSPeakBytes uint64 `json:"rssPeakBytes"`
}

type parallelReport struct {
	Platform   string            `json:"platform"`
	GoVersion  string            `json:"goVersion"`
	CPUs       int               `json:"cpus"`
	Workers    int               `json:"enginesPerExtension"`
	Calls      int               `json:"callsPerEngine"`
	Budget     ext.BudgetLimits  `json:"budget"`
	WallMS     float64           `json:"wallMs"`
	PeakUsage  ext.BudgetUsage   `json:"budgetPeak"`
	Before     processMemory     `json:"memoryBefore"`
	Peak       processMemory     `json:"memoryPeak"`
	AfterClose processMemory     `json:"memoryAfterClose"`
	Extensions []extensionReport `json:"extensions"`
}

// osMemory reads the resident size and its peak where the system offers them.
func osMemory() (rss, peak uint64) {
	f, err := os.Open("/proc/self/status")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) < 2 {
			continue
		}
		kib, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "VmRSS:":
			rss = kib << 10
		case "VmHWM:":
			peak = kib << 10
		}
	}
	return rss, peak
}

func sampleMemory(gc bool) processMemory {
	if gc {
		runtime.GC()
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	rss, peak := osMemory()
	return processMemory{HeapPeakBytes: m.HeapAlloc, SysPeakBytes: m.Sys, RSSBytes: rss, RSSPeakBytes: peak}
}

func runParallel(ctx context.Context, cfg parallelConfig) (parallelReport, error) {
	r := parallelReport{Platform: runtime.GOOS + "/" + runtime.GOARCH, GoVersion: runtime.Version(), CPUs: runtime.NumCPU(), Workers: cfg.Workers, Calls: cfg.Calls, Budget: cfg.Budget}
	if cfg.Workers < 1 || cfg.Workers > 16 || cfg.Calls < 1 || cfg.Calls > 1000 {
		return r, errors.New("de 1 à 16 moteurs par extension et de 1 à 1000 appels par moteur")
	}
	budget, err := ext.NewBudget(cfg.Budget)
	if err != nil {
		return r, err
	}
	extensions := labExtensions()
	type loaded struct {
		d    protocol.Descriptor
		code []byte
	}
	codes := make([]loaded, len(extensions))
	for i, x := range extensions {
		d, code, err := x.load()
		if err != nil {
			return r, fmt.Errorf("%s : %w", x.Name, err)
		}
		codes[i] = loaded{d, code}
	}
	r.Before = sampleMemory(true)

	// Peak sampler: Go figures every 5 ms, budget usage alongside.
	stop := make(chan struct{})
	sampled := make(chan struct{})
	var peakMu sync.Mutex
	peak := r.Before
	var peakUsage ext.BudgetUsage
	go func() {
		defer close(sampled)
		tick := time.NewTicker(5 * time.Millisecond)
		defer tick.Stop()
		for {
			m := sampleMemory(false)
			u := budget.Usage()
			peakMu.Lock()
			peak.HeapPeakBytes = max(peak.HeapPeakBytes, m.HeapPeakBytes)
			peak.SysPeakBytes = max(peak.SysPeakBytes, m.SysPeakBytes)
			peak.RSSBytes = max(peak.RSSBytes, m.RSSBytes)
			peakUsage.Engines = max(peakUsage.Engines, u.Engines)
			peakUsage.Jobs = max(peakUsage.Jobs, u.Jobs)
			peakUsage.MemoryMiB = max(peakUsage.MemoryMiB, u.MemoryMiB)
			peakMu.Unlock()
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()

	reports := make([]extensionReport, len(extensions))
	var mu sync.Mutex
	var wg sync.WaitGroup
	var engines []*ext.Engine
	compile := make([][]float64, len(extensions))
	calls := make([][]float64, len(extensions))
	execution := make([][]float64, len(extensions))
	start := time.Now()
	for i, x := range extensions {
		mode := "compilateur"
		if x.Interpreter {
			mode = "interpréteur"
		}
		reports[i] = extensionReport{Name: x.Name, Mode: mode, Engines: cfg.Workers}
		for w := 0; w < cfg.Workers; w++ {
			wg.Add(1)
			go func(i int, x labExtension) {
				defer wg.Done()
				fail := func(err error) {
					mu.Lock()
					defer mu.Unlock()
					if errors.Is(err, ext.ErrBudget) {
						reports[i].BudgetRefus++
					} else {
						reports[i].Failures++
					}
				}
				l := ext.DefaultLimits()
				l.Modules = 1
				l.Interpreter = x.Interpreter
				l.Budget = budget
				e, err := ext.New(ctx, l)
				if err != nil {
					fail(err)
					return
				}
				mu.Lock()
				engines = append(engines, e)
				mu.Unlock()
				d := codes[i].d
				began := time.Now()
				if err = e.Load(ctx, d, codes[i].code); err != nil {
					fail(err)
					return
				}
				loadMS := ms(time.Since(began))
				if err = e.Enable(d.ID); err != nil {
					fail(err)
					return
				}
				mu.Lock()
				compile[i] = append(compile[i], loadMS)
				mu.Unlock()
				q := x.request(d)
				for c := 0; c < cfg.Calls; c++ {
					began = time.Now()
					out, err := e.Call(ctx, d.ID, q)
					wall := ms(time.Since(began))
					if err == nil && out.Response.Error != nil {
						err = errors.New(out.Response.Error.Message)
					}
					if err != nil {
						fail(err)
						continue
					}
					mu.Lock()
					calls[i] = append(calls[i], wall)
					execution[i] = append(execution[i], out.Metrics.ElapsedMS)
					mu.Unlock()
				}
			}(i, x)
		}
	}
	wg.Wait()
	r.WallMS = ms(time.Since(start))
	close(stop)
	<-sampled
	peakMu.Lock()
	r.Peak, r.PeakUsage = peak, peakUsage
	peakMu.Unlock()
	_, r.Peak.RSSPeakBytes = osMemory()
	for _, e := range engines {
		_ = e.Close()
	}
	r.AfterClose = sampleMemory(true)
	for i := range reports {
		reports[i].Compile = summarize(compile[i])
		reports[i].Call = summarize(calls[i])
		reports[i].Execution = summarize(execution[i])
	}
	r.Extensions = reports
	if u := budget.Usage(); u.Engines != 0 || u.Jobs != 0 || u.MemoryMiB != 0 {
		return r, fmt.Errorf("budget non rendu : %+v", u)
	}
	return r, nil
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func mib(b uint64) string {
	if b == 0 {
		return "indisponible"
	}
	return fmt.Sprintf("%.1f Mio", float64(b)/(1<<20))
}

func printParallel(r parallelReport) {
	fmt.Println("Mosaune — laboratoire : extensions en parallèle (mesure, sans seuil)")
	fmt.Printf("%s, %s, %d processeurs. %d moteurs par extension, %d appels par moteur.\n", r.Platform, r.GoVersion, r.CPUs, r.Workers, r.Calls)
	fmt.Printf("Budget commun : %d moteurs, %d travaux, %d Mio réservables, %d travaux par module, attente %s.\n\n", r.Budget.Engines, r.Budget.Jobs, r.Budget.MemoryMiB, r.Budget.ModuleJobs, r.Budget.Wait)
	for _, x := range r.Extensions {
		fmt.Printf("%-7s (%s) · compilation médiane %.0f ms (max %.0f) · appel médian %.1f ms, p95 %.1f, max %.1f · exécution médiane %.1f ms",
			x.Name, x.Mode, x.Compile.MedianMS, x.Compile.MaxMS, x.Call.MedianMS, x.Call.P95MS, x.Call.MaxMS, x.Execution.MedianMS)
		if x.BudgetRefus > 0 || x.Failures > 0 {
			fmt.Printf(" · refus du budget %d, échecs %d", x.BudgetRefus, x.Failures)
		}
		fmt.Println()
	}
	fmt.Printf("\nDurée totale : %.0f ms. Pic du budget : %d moteurs, %d travaux, %d Mio réservés.\n", r.WallMS, r.PeakUsage.Engines, r.PeakUsage.Jobs, r.PeakUsage.MemoryMiB)
	fmt.Printf("Mémoire du processus : résidente au pic %s (avant %s, après fermeture %s).\n", mib(r.Peak.RSSPeakBytes), mib(r.Before.RSSBytes), mib(r.AfterClose.RSSBytes))
	fmt.Printf("Go : tas au pic %s, réservé au pic %s.\n", mib(r.Peak.HeapPeakBytes), mib(r.Peak.SysPeakBytes))
	fmt.Println("Un appel inclut l’attente d’une place ; l’exécution est le temps passé dans le module.")
	fmt.Println("Ces chiffres servent aux mesures du lot 5c ; aucun seuil n’est fixé ici.")
}
