package cmd

import (
	"flag"
	"fmt"
	"log"
)

// Reset reboots the device.
func Reset(args []string, loader *string, verbose *bool) {
	fs := flag.NewFlagSet("reset", flag.ExitOnError)
	fs.Parse(args)

	requireLoader(*loader)

	dev, sess := mustConnect(*loader, *verbose)
	defer dev.Close()

	fmt.Println("Sending power reset...")
	if err := sess.Reset(); err != nil {
		log.Fatalf("reset: %v", err)
	}
	fmt.Println("Reset sent. Device is rebooting.")
}
