// Command root prepares the pinned runner using the same transformations as PR previews.
package main

import (
	"log"
	"os"

	"github.com/pvarki/golang-hayfield/internal/tfroot"
)

func main() {
	files, err := tfroot.Read(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	if err = files.Write("build/root"); err != nil {
		log.Fatal(err)
	}
}
