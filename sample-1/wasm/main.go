// ビルド方法：tinygo build -o wasm/add.wasm -target=wasi wasm/main.go
package main

//export add
func add(x, y uint32) uint32 {
	return x + y
}

func main() {}
