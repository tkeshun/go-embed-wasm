package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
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

	// WASI の exit を取得
	code := 0
	var ee *sys.ExitError
	if errors.As(callErr, &ee) {
		code = int(ee.ExitCode())
		callErr = nil
	}

	return outBuf.String(), errBuf.String(), code, callErr
}

func main() {
	jsFile := "test.js"
	jsBytes, err := os.ReadFile(jsFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read js error:", err)
		os.Exit(1)
	}
	jsCode := string(jsBytes)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stdout, stderr, code, err := runSandboxedJSModule(ctx, jsCode)
	if err != nil {
		fmt.Fprintln(os.Stderr, "run error:", err)
		os.Exit(1)
	}

	fmt.Println("=== STDOUT ===")
	fmt.Print(stdout)
	fmt.Println("=== STDERR ===")
	fmt.Print(stderr)
	fmt.Println("=== EXIT ===", code)
}
