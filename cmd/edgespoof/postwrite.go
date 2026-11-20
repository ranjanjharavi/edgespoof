package main

import (
	"github.com/ranjanjharavi/edgespoof/internal/hosts"
	"github.com/ranjanjharavi/edgespoof/internal/system"
)

// Custom hosts files skip the OS DNS cache flush
func reportHostsUpdate(mgr *hosts.Manager, message string) {
	printSuccess(message)
	if !mgr.IsSystem() {
		return
	}

	if err := system.FlushDNSCache(); err != nil {
		printFlushWarning(err)
		return
	}

	printSuccess("Flushed OS DNS cache")
}

// Runs after the write. Line numbers match the saved file
func reportUnmanaged(mgr *hosts.Manager, domain string) {
	lines, err := mgr.Unmanaged(domain)
	if err != nil {
		printOverrideCheckWarning(err)
		return
	}
	if len(lines) > 0 {
		printOverrideWarning(domain, lines)
	}
}
