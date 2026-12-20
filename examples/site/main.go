// Command site runs Micro with documentation enabled on the host's listeners.
package main

import (
	"log"

	microdocs "github.com/qubeekio/micro-docs"
	"github.com/qubeekio/micro/core"
)

func main() {
	cfg, err := core.Load()
	if err != nil {
		log.Fatal("invalid Micro configuration")
	}
	if err := core.RunWith(cfg, microdocs.Extension()); err != nil {
		log.Fatal("Micro stopped with an error; verify configuration, database and listener addresses")
	}
}
