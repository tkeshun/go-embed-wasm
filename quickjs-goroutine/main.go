package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

//go:embed qjs-wasi.wasm
var wasm []byte

type Result struct {
	ID     int
	Stdout string
	Stderr string
	Exit   int
	RunErr error
}

func runSandboxedJSModule(ctx context.Context, jsCode string) (stdout, stderr string, exitCode int, err error) {
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)

	if _, err = wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return "", "", -1, fmt.Errorf("instantiate wasi: %w", err)
	}

	cm, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return "", "", -1, fmt.Errorf("compile: %w", err)
	}

	var outBuf, errBuf bytes.Buffer
	cfg := wazero.NewModuleConfig().
		WithStartFunctions().
		WithArgs("qjs", "-m", "-e", jsCode).
		WithStdout(&outBuf).
		WithStderr(&errBuf)

	mod, err := rt.InstantiateModule(ctx, cm, cfg)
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

func main() {
	var (
		jsPath      string
		runs        int
		parallelism int
		timeoutAll  time.Duration
		timeoutEach time.Duration
		showStderr  bool
	)
	flag.StringVar(&jsPath, "js", "test.js", "path to JS file")
	flag.IntVar(&runs, "runs", 10, "number of runs")
	flag.IntVar(&parallelism, "p", 4, "parallelism")
	flag.DurationVar(&timeoutAll, "timeout-all", 15*time.Second, "overall timeout")
	flag.DurationVar(&timeoutEach, "timeout-each", 5*time.Second, "per-run timeout")
	flag.BoolVar(&showStderr, "show-stderr", true, "print stderr to standard error")
	flag.Parse()

	jsBytes, err := os.ReadFile(jsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read js error:", err)
		os.Exit(1)
	}
	jsCode := string(jsBytes)

	allCtx, allCancel := context.WithTimeout(context.Background(), timeoutAll)
	defer allCancel()

	results := make([]Result, runs)

	g, ctx := errgroup.WithContext(allCtx)
	g.SetLimit(parallelism)

	for i := 0; i < runs; i++ {
		i := i
		g.Go(func() error {
			taskCtx, cancel := context.WithTimeout(ctx, timeoutEach)
			defer cancel()
			stdout, stderr, code, runErr := runSandboxedJSModule(taskCtx, jsCode)
			results[i] = Result{
				ID:     i + 1, // 1-origin 表示に合わせる
				Stdout: stdout,
				Stderr: stderr,
				Exit:   code,
				RunErr: runErr,
			}
			// 並行実行を継続させるため errgroup には常に nil を返す
			return nil
		})
	}

	_ = g.Wait()

	// === ここから「シリアル版」と同じ出力形式で整形 ===
	finalExit := 0
	for i := 0; i < runs; i++ {
		r := results[i]
		// 区切りは stderr のみ
		fmt.Fprintf(os.Stderr, "[run %d/%d]\n", r.ID, runs)

		// 標準出力/エラーはそのまま流す（見出し・計測なし）
		if r.Stdout != "" {
			fmt.Fprint(os.Stdout, r.Stdout)
		}
		if showStderr && r.Stderr != "" {
			fmt.Fprint(os.Stderr, r.Stderr)
		}
		if r.RunErr != nil {
			fmt.Fprintln(os.Stderr, "run error:", r.RunErr)
			finalExit = 1
		} else if r.Exit != 0 {
			finalExit = r.Exit
		}
	}

	os.Exit(finalExit)
}
