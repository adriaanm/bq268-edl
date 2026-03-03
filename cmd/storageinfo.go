package cmd

import (
	"flag"
	"fmt"
	"log"
)

// StorageInfo prints eMMC storage information from the device.
func StorageInfo(args []string, loader *string, verbose *bool, showLogs *bool) {
	fs := flag.NewFlagSet("storageinfo", flag.ExitOnError)
	fs.Parse(args)

	requireLoader(*loader)

	dev, sess := mustConnect(*loader, *verbose, *showLogs)
	defer dev.Close()

	logs, err := sess.GetStorageInfo()
	if err != nil {
		log.Fatalf("storageinfo: %v", err)
	}
	for _, l := range logs {
		fmt.Println(l)
	}
}
