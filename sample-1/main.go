// ビルドするコマンド：go build -o wasm-embed-sample .
package main

import (
	"context"
	_ "embed"
	"fmt"
	"log"

	"github.com/tetratelabs/wazero"
	wasi "github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

//go:embed wasm/add.wasm
var addWasm []byte

func main() {
	ctx := context.Background()

	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)

	if _, err := wasi.Instantiate(ctx, rt); err != nil {
		log.Fatal(err)
	}

	compiled, err := rt.CompileModule(ctx, addWasm)
	if err != nil {
		log.Fatalf("compile: %v", err)
	}

	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithStartFunctions())
	if err != nil {
		log.Fatalf("instantiate: %v", err)
	}
	defer mod.Close(ctx)

	add := mod.ExportedFunction("add")
	if add == nil {
		log.Fatal("exported function 'add' not found")
	}
	out, err := add.Call(ctx, 1, 1)
	if err != nil {
		log.Fatalf("call: %v", err)
	}
	fmt.Println("1 + 1 =", out[0])
}
