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