package main

import (
	"crypto/sha256"
	"fmt"
	"os"
)

func main() {
	const path = "./hello.txt"

	// ファイルサイズ（メタデータ）
	st, err := os.Stat(path)
	if err != nil {
		panic(err)
	}

	// 実際の読み込みサイズ
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)

	fmt.Printf("[OPEN]\n")
	fmt.Printf("Stat size   : %d\n", st.Size())
	fmt.Printf("Bytes (len) : %d\n", len(b))
	fmt.Printf("SHA-256     : %x\n", sum)
}
