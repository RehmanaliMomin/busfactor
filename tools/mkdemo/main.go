// Command mkdemo creates the fictional "acme-payments" repository used for the
// README demo, the VHS tape and the end-to-end tests.
//
//	go run ./tools/mkdemo [-end YYYY-MM-DD] /tmp/acme-payments
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/RehmanaliMomin/busfactor/internal/synth"
)

func main() {
	end := flag.String("end", "", "date of the last commit (YYYY-MM-DD, default today)")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: mkdemo [-end YYYY-MM-DD] DIR")
		os.Exit(2)
	}
	endT := time.Now()
	if *end != "" {
		var err error
		if endT, err = time.Parse("2006-01-02", *end); err != nil {
			fmt.Fprintln(os.Stderr, "mkdemo: -end:", err)
			os.Exit(2)
		}
	}
	dir := flag.Arg(0)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		fmt.Fprintf(os.Stderr, "mkdemo: %s already contains a git repository\n", dir)
		os.Exit(1)
	}
	if err := synth.Build(dir, synth.Demo(endT)); err != nil {
		fmt.Fprintln(os.Stderr, "mkdemo:", err)
		os.Exit(1)
	}
	fmt.Println("demo repository created in", dir)
}
