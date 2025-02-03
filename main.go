// Gravity prototype entry point (the operator).
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("Gravity 0.1.0-proto")
		return
	}
	fmt.Println("Gravity: prototype ready")
}
