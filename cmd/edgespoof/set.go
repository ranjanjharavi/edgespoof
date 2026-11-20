package main

import (
	"context"
	"fmt"

	"github.com/ranjanjharavi/edgespoof/internal/hosts"
	"github.com/ranjanjharavi/edgespoof/internal/resolver"
)

// Resolve and print. Shared by resolve and set
func resolveDomain(cmd command) (*resolver.Result, error) {
	res, err := resolver.Resolve(context.Background(), cmd.domain, cmd.staging, cmd.v4Only)
	if err != nil {
		return nil, err
	}

	printResolution(res)
	if res.Warning != nil {
		printLookupWarning(res.Warning)
	}
	return res, nil
}

func runSet(cmd command, mgr *hosts.Manager) error {
	if cmd.ips.isSet() {
		return runManualSet(cmd, mgr)
	}

	res, err := resolveDomain(cmd)
	if err != nil {
		return err
	}

	if err := mgr.Upsert(entryFromResult(res, cmd.v4Only)); err != nil {
		return fmt.Errorf("failed to update hosts file: %w", err)
	}

	reportHostsUpdate(mgr, "Updated hosts file")
	reportUnmanaged(mgr, res.Domain)
	return nil
}

// Shared by set and refresh
func entryFromResult(res *resolver.Result, v4Only bool) hosts.Entry {
	mode := hosts.ModeEdge
	if res.StagingMode {
		mode = hosts.ModeStaging
	}

	return hosts.Entry{
		Domain:      res.Domain,
		IPv4:        res.IPv4,
		IPv6:        res.IPv6,
		TargetCNAME: res.TargetCNAME,
		Mode:        mode,
		V4Only:      v4Only,
	}
}
