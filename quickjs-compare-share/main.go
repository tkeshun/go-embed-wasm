package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"sort"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

//go:embed qjs-wasi.wasm
var wasm []byte

type Result struct {
	ID      int
	Stdout  string
	Stderr  string
	Exit    int
	RunErr  error
	Elapsed time.Duration
}

// 共有する wazero ランタイム/コンパイル済みモジュール
type wasmEnv struct {
	rt wazero.Runtime
	cm wazero.CompiledModule
}

func newWasmEnv(ctx context.Context) (*wasmEnv, error) {
	rt := wazero.NewRuntime(ctx)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return nil, fmt.Errorf("instantiate wasi: %w", err)
	}
	cm, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return nil, fmt.Errorf("compile: %w", err)
	}
	return &wasmEnv{rt: rt, cm: cm}, nil
}

// 共有 Runtime/CompiledModule を使う 1 実行
func runWithEnv(ctx context.Context, env *wasmEnv, jsCode string) (stdout, stderr string, exitCode int, err error) {
	var outBuf, errBuf bytes.Buffer
	cfg := wazero.NewModuleConfig().
		WithStartFunctions().
		WithArgs("qjs", "-m", "-e", jsCode).
		WithStdout(&outBuf).
		WithStderr(&errBuf)

	mod, err := env.rt.InstantiateModule(ctx, env.cm, cfg)
	if err != nil {
		return "", "", -1, fmt.Errorf("instantiate: %w", err)
	}
	defer mod.Close(ctx)

	start := mod.ExportedFunction("_start")
	if start == nil {
		return "", "", -1, errors.New("no _start export in qjs.wasm")
	}

	_, callErr := start.Call(ctx)

	code := 0
	var ee *sys.ExitError
	if errors.As(callErr, &ee) {
		code = int(ee.ExitCode())
		callErr = nil
	}
	return outBuf.String(), errBuf.String(), code, callErr
}

type summary struct {
	runs       int
	successes  int
	failures   int
	total      time.Duration
	avg        time.Duration
	p50, p95   time.Duration
	throughput float64 // runs/sec
}

func calcSummary(results []Result, total time.Duration) summary {
	durs := make([]time.Duration, 0, len(results))
	success := 0
	for _, r := range results {
		if r.RunErr == nil {
			success++
			durs = append(durs, r.Elapsed)
		}
	}
	fail := len(results) - success
	var avg, p50, p95 time.Duration
	if len(durs) > 0 {
		var sum time.Duration
		for _, d := range durs {
			sum += d
		}
		avg = sum / time.Duration(len(durs))
		sort.Slice(durs, func(i, j int) bool { return durs[i] < durs[j] })
		p50 = durs[len(durs)/2]
		idx95 := int(float64(len(durs)-1) * 0.95)
		if idx95 < 0 {
			idx95 = 0
		}
		p95 = durs[idx95]
	}
	tput := 0.0
	if total > 0 {
		tput = float64(len(results)) / total.Seconds()
	}
	return summary{
		runs: len(results), successes: success, failures: fail,
		total: total, avg: avg, p50: p50, p95: p95, throughput: tput,
	}
}

func printSummary(s summary) {
	fmt.Printf("\n=== PARALLEL (shared runtime) SUMMARY ===\n")
	fmt.Printf("Runs:        %d (ok=%d, fail=%d)\n", s.runs, s.successes, s.failures)
	fmt.Printf("Total time:  %s\n", s.total)
	if s.successes > 0 {
		fmt.Printf("Avg (ok):    %s\n", s.avg)
		fmt.Printf("p50 (ok):    %s\n", s.p50)
		fmt.Printf("p95 (ok):    %s\n", s.p95)
	}
	fmt.Printf("Throughput:  %.2f runs/sec\n", s.throughput)
}

// 取消し伝播しない並列実行（公平計測用）
func runParallelNoCancel(allCtx context.Context, env *wasmEnv, jsCode string, runs, parallelism int, timeoutEach time.Duration) ([]Result, time.Duration) {
	results := make([]Result, runs)
	startAll := time.Now()

	var g errgroup.Group
	sem := make(chan struct{}, parallelism)

	for i := 0; i < runs; i++ {
		i := i
		sem <- struct{}{}
		g.Go(func() error {
			defer func() { <-sem }()
			taskCtx, cancel := context.WithTimeout(allCtx, timeoutEach)
			defer cancel()

			start := time.Now()
			stdout, stderr, code, runErr := runWithEnv(taskCtx, env, jsCode)
			results[i] = Result{
				ID:      i,
				Stdout:  stdout,
				Stderr:  stderr,
				Exit:    code,
				RunErr:  runErr,
				Elapsed: time.Since(start),
			}
			// ここで nil を返すのがポイント：全体キャンセルを発生させない
			return nil
		})
	}
	_ = g.Wait()
	return results, time.Since(startAll)
}

func main() {
	var (
		runs        int
		parallelism int
		jsPath      string
		timeoutAll  time.Duration
		timeoutEach time.Duration
		warmup      int
		showEach    bool
	)

	flag.IntVar(&runs, "runs", 20, "number of runs")
	flag.IntVar(&parallelism, "p", 4, "parallelism")
	flag.StringVar(&jsPath, "js", "test.js", "path to JS file")
	flag.DurationVar(&timeoutAll, "timeout-all", 15*time.Second, "overall timeout")
	flag.DurationVar(&timeoutEach, "timeout-each", 5*time.Second, "per-run timeout")
	flag.IntVar(&warmup, "warmup", 1, "warmup runs (not counted)")
	flag.BoolVar(&showEach, "detail", false, "print each run detail")
	flag.Parse()

	if parallelism <= 0 {
		parallelism = runtime.NumCPU()
	}

	jsBytes, err := os.ReadFile(jsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read js error:", err)
		os.Exit(1)
	}
	jsCode := string(jsBytes)

	fmt.Printf("Mode=parallel(shared) Runs=%d Parallelism=%d JS=%s Warmup=%d\n",
		runs, parallelism, jsPath, warmup)

	// 共有 runtime / compiled module を初期化
	baseCtx := context.Background()
	env, err := newWasmEnv(baseCtx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "env init error:", err)
		os.Exit(1)
	}
	defer env.rt.Close(baseCtx)

	if warmup > 0 {
		wctx, cancel := context.WithTimeout(baseCtx, timeoutEach)
		for i := 0; i < warmup; i++ {
			_, _, _, _ = runWithEnv(wctx, env, jsCode)
		}
		cancel()
	}

	allCtx, cancel := context.WithTimeout(baseCtx, timeoutAll)
	results, total := runParallelNoCancel(allCtx, env, jsCode, runs, parallelism, timeoutEach)
	cancel()

	printSummary(calcSummary(results, total))

	if showEach {
		for _, r := range results {
			fmt.Printf("\n===== RUN #%d (elapsed: %s) =====\n", r.ID, r.Elapsed)
			if r.RunErr != nil {
				fmt.Printf("ERROR: %v\n", r.RunErr)
			}
			fmt.Println("=== STDOUT ===")
			fmt.Print(r.Stdout)
			fmt.Println("=== STDERR ===")
			fmt.Print(r.Stderr)
			fmt.Println("=== EXIT ===", r.Exit)
		}
	}
}
