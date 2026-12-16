// Command fakes3 serves an in-memory S3 bucket for the end-to-end tests (web/playwright.config.ts). It is never
// built into the release and the server has no code path for it: the e2e run only points FOTOGRAFIA_B2_ENDPOINT here.
package main

import (
	"fmt"
	"os"
	"os/signal"

	"fotografia/internal/storage/fakes3"
)

func main() {
	addr := "127.0.0.1:18081"
	if len(os.Args) > 1 {
		addr = os.Args[1]
	}
	s, err := fakes3.Start("e2e-bucket", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakes3:", err)
		os.Exit(1)
	}
	fmt.Println("fake bucket e2e-bucket at", s.URL)
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	<-c
}
