// Command operator runs the Gravity controller manager from the container
// image. The root command runs the same manager for `go install`.
package main

import "github.com/Sifr-Dev/Gravity/internal/operator"

func main() {
	operator.Main()
}
