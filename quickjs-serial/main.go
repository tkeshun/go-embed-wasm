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

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

//go:embed qjs-wasi.wasm
var wasm []byte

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
		jsPath     string
		timeout    time.Duration
		showStderr bool
		runs       int
	)
	flag.StringVar(&jsPath, "js", "test.js", "path to JS file")
	flag.DurationVar(&timeout, "timeout", 10*time.Second, "execution timeout")
	flag.BoolVar(&showStderr, "show-stderr", true, "print stderr to standard error")
	flag.IntVar(&runs, "runs", 10, "number of times to execute")
	flag.Parse()

	jsBytes, err := os.ReadFile(jsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read js error:", err)
		os.Exit(1)
	}
	jsCode := string(jsBytes)

	finalExit := 0
	for i := 1; i <= runs; i++ {
		// 区切りはstderrにだけ出す
		fmt.Fprintf(os.Stderr, "[run %d/%d]\n", i, runs)

		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		stdout, stderr, code, runErr := runSandboxedJSModule(ctx, jsCode)
		cancel()

		if stdout != "" {
			fmt.Fprint(os.Stdout, stdout)
		}
		if showStderr && stderr != "" {
			fmt.Fprint(os.Stderr, stderr)
		}
		if runErr != nil {
			fmt.Fprintln(os.Stderr, "run error:", runErr)
			finalExit = 1 // どれか失敗したら最終終了コードは1
		} else if code != 0 {
			finalExit = code // JS側の非0終了があればそれを反映
		}
	}

	os.Exit(finalExit)
}
