package main

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
)

//go:embed hello.txt
var hello []byte // バイト列で埋め込む（byte数を正しく測るため）

func main() {
	sum := sha256.Sum256(hello)
	fmt.Printf("[EMBED]\n")
	fmt.Printf("Bytes (len): %d\n", len(hello))
	fmt.Printf("SHA-256     : %x\n", sum)
}
