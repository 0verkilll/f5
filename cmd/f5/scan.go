// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0verkilll/f5/detect"
	"github.com/0verkilll/f5/gate"
)

// scanRow is one image's batch result. The per-signal fields are included so the
// whole corpus can be used to fine-tune the scoring.
type scanRow struct {
	Path        string  `json:"path"`
	Verdict     string  `json:"verdict"`
	Score       float64 `json:"score"`
	NeuralP     float64 `json:"neural_p"`
	BetaConf    float64 `json:"beta_conf"`
	StructScore float64 `json:"struct_score"`
	GateScore   float64 `json:"gate_score"`
	Gated       bool    `json:"gated"`
}

// cliScan walks a directory and scans every JPEG through the full pipeline in
// parallel (one bundle per worker, loaded once), writing CSV or JSONL results.
func cliScan(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	tier := fs.String("tier", "v10", "neural tier: v10 (all 33), 2, 1, fast (student+gate), or 'none'")
	workers := fs.Int("workers", runtime.NumCPU(), "parallel workers (each loads its own model copy)")
	out := fs.String("o", "", "output file (default stdout)")
	format := fs.String("format", "csv", "output format: csv | jsonl")
	f5Only := fs.Bool("f5-only", false, "only output F5_DETECTED rows")
	beta := fs.Bool("beta", false, "also run the Fridrich β attack (7-quality calibration — ~5× slower)")
	quiet := fs.Bool("quiet", false, "suppress the progress line on stderr")
	list := fs.String("list", "", "scan the newline-delimited image paths in this file instead of walking a directory")

	// Accept an optional leading positional (the input directory) before flags,
	// mirroring parseInput, but allow it to be absent when -list is given.
	pos, rest := "", args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		pos, rest = args[0], args[1:]
	}
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if pos == "" && fs.NArg() >= 1 {
		pos = fs.Arg(0)
	}

	var paths []string
	switch {
	case *list != "":
		var lerr error
		paths, lerr = readPathList(*list)
		if lerr != nil {
			return fail(stderr, lerr)
		}
		if len(paths) == 0 {
			fmt.Fprintln(stderr, "no paths in list file", *list)
			return 1
		}
	case pos == "":
		fmt.Fprintln(stderr, "error: missing input directory argument (or pass -list FILE)")
		return 2
	default:
		var werr error
		paths, werr = walkImages(pos)
		if werr != nil {
			return fail(stderr, werr)
		}
		if len(paths) == 0 {
			fmt.Fprintln(stderr, "no .jpg/.jpeg files found under", pos)
			return 1
		}
	}

	sink := stdout
	if *out != "" {
		f, ferr := os.Create(*out) //nolint:gosec // user-named output path
		if ferr != nil {
			return fail(stderr, ferr)
		}
		defer func() {
			if cerr := f.Close(); cerr != nil {
				fmt.Fprintln(stderr, "close:", cerr)
			}
		}()
		sink = f
	}

	if code := runScan(paths, *tier, *workers, *format, *f5Only, *beta, *quiet, sink, stderr); code != 0 {
		return code
	}
	return 0
}

// runScan drives the worker pool and the result writer.
func runScan(paths []string, tier string, workers int, format string, f5Only, runBeta, quiet bool, sink, stderr io.Writer) int {
	ctor, err := embeddedTierCtor(tier)
	useNeural := tier != "none" && tier != "off" && tier != "0"
	if useNeural && err != nil {
		return fail(stderr, err)
	}
	if workers < 1 {
		workers = 1
	}

	pathCh := make(chan string, workers*4)
	rowCh := make(chan scanRow, workers*4)
	var done, f5 int64

	// Result writer.
	writerDone := make(chan struct{})
	bw := bufio.NewWriter(sink)
	go func() {
		defer close(writerDone)
		writeRows(bw, rowCh, format, f5Only, &f5)
		if ferr := bw.Flush(); ferr != nil {
			fmt.Fprintln(stderr, "flush:", ferr)
		}
	}()

	// Build one bundle per worker up front (the Detectors are not concurrent-safe,
	// so each worker owns its own). Constructing here rather than inside the worker
	// goroutines means a model-load failure aborts the scan cleanly with an error —
	// instead of every worker silently dying and the producer below blocking forever
	// on a channel no one is draining.
	bundles := make([]*gate.Bundle, workers)
	if useNeural {
		for i := 0; i < workers; i++ {
			bb, berr := ctor()
			if berr != nil {
				for _, b := range bundles[:i] {
					if cerr := b.Close(); cerr != nil {
						fmt.Fprintln(stderr, "bundle close:", cerr)
					}
				}
				return fail(stderr, berr)
			}
			bundles[i] = bb
		}
		defer func() {
			for _, b := range bundles {
				if b != nil {
					if cerr := b.Close(); cerr != nil {
						fmt.Fprintln(stderr, "bundle close:", cerr)
					}
				}
			}
		}()
	}

	t0 := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(b *gate.Bundle) {
			defer wg.Done()
			for p := range pathCh {
				row := scanOne(p, b, runBeta)
				rowCh <- row
				atomic.AddInt64(&done, 1)
			}
		}(bundles[i])
	}

	// Progress ticker. progDone is closed by the ticker when it returns, so the
	// final summary below never interleaves with an in-flight progress line on
	// stderr (two goroutines writing the same Writer).
	stopProg := make(chan struct{})
	progDone := make(chan struct{})
	if !quiet {
		go func() {
			defer close(progDone)
			progressTicker(t0, &done, len(paths), stderr, stopProg)
		}()
	} else {
		close(progDone)
	}

	for _, p := range paths {
		pathCh <- p
	}
	close(pathCh)
	wg.Wait()
	close(rowCh)
	<-writerDone
	close(stopProg)
	<-progDone

	el := time.Since(t0).Seconds()
	n := atomic.LoadInt64(&done)
	rate := float64(n) / el
	fmt.Fprintf(stderr, "\rscanned %d images in %.1fs — %.1f img/s · %d F5_DETECTED · %d workers\n",
		n, el, rate, atomic.LoadInt64(&f5), workers)
	return 0
}

// scanOne runs the pipeline on one file. The cheap structural signature is parsed
// first: f5.jar and PixelKnot re-encode every cover at 4:2:0, so a frame whose
// chroma is determinately NOT 4:2:0 cannot be their output and is short-circuited
// to CLEAN here — skipping both the Fridrich β attack (a 7-quality re-encode) and
// the neural ensemble (~30 model runs), which would only burn time and, for 4:2:2,
// trip an out-of-distribution false positive. Otherwise the β attack runs only
// when runBeta is set, and the neural bundle is nil for -tier none.
func scanOne(path string, b *gate.Bundle, runBeta bool) scanRow {
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied corpus dir
	if err != nil {
		return scanRow{Path: path, Verdict: "ERROR"}
	}

	var res DetectResult
	if runBeta {
		res, err = opDetect(data, 0) // Analyze attaches res.Signatures (no second pass needed)
		if err != nil {
			return scanRow{Path: path, Verdict: "SKIP"}
		}
	} else {
		sigs, e := detect.Signatures(data)
		if e != nil {
			return scanRow{Path: path, Verdict: "SKIP"}
		}
		res.Signatures = sigs
	}
	var neural *neuralJSON
	if b != nil {
		sr, serr := b.Scan(data)
		if serr != nil {
			return scanRow{Path: path, Verdict: "SKIP"}
		}
		neural = scanToNeural(sr, b, "")
	}
	c := combineScore(&res, neural)
	row := scanRow{
		Path: path, Verdict: c.Verdict, Score: c.Score,
		NeuralP: c.NeuralP, BetaConf: c.BetaConf, StructScore: c.StructScore,
	}
	if neural != nil {
		row.GateScore = neural.GateScore
		row.Gated = c.Verdict == string(gate.VerdictArtifact)
	}
	return row
}

// writeRows consumes results and writes them in the chosen format.
func writeRows(w io.Writer, rowCh <-chan scanRow, format string, f5Only bool, f5 *int64) {
	jsonl := format == "jsonl"
	if !jsonl {
		fmt.Fprintln(w, "path,verdict,score,neural_p,beta_conf,struct_score,gate_score,gated")
	}
	for r := range rowCh {
		if r.Verdict == string(gate.VerdictF5Detected) {
			atomic.AddInt64(f5, 1)
		}
		if f5Only && r.Verdict != string(gate.VerdictF5Detected) {
			continue
		}
		if jsonl {
			if b, jerr := json.Marshal(r); jerr == nil {
				fmt.Fprintf(w, "%s\n", b)
			}
			continue
		}
		fmt.Fprintf(w, "%s,%s,%.3f,%.3f,%.3f,%.3f,%.3f,%t\n",
			r.Path, r.Verdict, r.Score, r.NeuralP, r.BetaConf, r.StructScore, r.GateScore, r.Gated)
	}
}

// progressTicker prints throughput to stderr until stopped.
func progressTicker(t0 time.Time, done *int64, total int, stderr io.Writer, stop <-chan struct{}) {
	tk := time.NewTicker(time.Second)
	defer tk.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tk.C:
			n := atomic.LoadInt64(done)
			el := time.Since(t0).Seconds()
			rate := float64(n) / el
			eta := "—"
			if rate > 0 {
				eta = (time.Duration(float64(total-int(n))/rate) * time.Second).Round(time.Second).String()
			}
			fmt.Fprintf(stderr, "\r  %d/%d  %.0f img/s  ETA %s    ", n, total, rate, eta)
		}
	}
}

// readPathList reads a newline-delimited list of image paths, skipping blank
// lines and '#' comments. It lets the scanner run over an explicit labeled set
// (e.g. a stratified eval sample) rather than a whole directory tree.
func readPathList(file string) ([]string, error) {
	data, err := os.ReadFile(file) //nolint:gosec // operator-supplied path-list file
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, ln := range strings.Split(string(data), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		paths = append(paths, ln)
	}
	return paths, nil
}

// walkImages returns every .jpg/.jpeg path under dir (recursive).
func walkImages(dir string) ([]string, error) {
	var paths []string
	//nolint:gosec // walking an operator-supplied corpus directory is the intended behavior
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".jpg", ".jpeg":
			paths = append(paths, p)
		}
		return nil
	})
	return paths, err
}
