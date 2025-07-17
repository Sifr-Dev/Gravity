// Gravity prototype entry point (the operator).
// prototype entry point for Gravity
package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Println("Gravity: prototype ready")
		return
	}
	switch args[0] {
	case "--version":
		fmt.Println("Gravity 0.1.0-proto")
	case "words":
		fmt.Println(countWords(strings.Join(args[1:], " ")))
	default:
		fmt.Println("hello, " + args[0])
	}
}
