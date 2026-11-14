package main

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/ranjanjharavi/edgespoof/internal/hosts"
	"github.com/ranjanjharavi/edgespoof/internal/resolver"
)

// Re-resolve every DNS pin with its stored mode. Failed domains keep their pin
func runRefresh(mgr *hosts.Manager, customHosts bool) error {
	all, err := mgr.List()
	if err != nil {
		return fmt.Errorf("failed to read hosts file: %w", err)
	}

	// Manual pins have no DNS source
	var entries []hosts.Entry
	for _, entry := range all {
		if entry.Mode != hosts.ModeManual {
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		printNothingToRefresh()
		return nil
	}

	fresh, errs := refreshAll(entries)

	var changed []hosts.Entry
	failed := 0
	for i, entry := range entries {
		if errs[i] != nil {
			printRefreshFailure(entry.Domain, errs[i])
			failed++
			continue
		}

		changes := describeChanges(entry, fresh[i])
		printRefreshed(entry.Domain, changes)
		if len(changes) > 0 {
			changed = append(changed, fresh[i])
		}
	}

	if len(changed) > 0 {
		if err := mgr.Upsert(changed...); err != nil {
			return fmt.Errorf("failed to update hosts file: %w", err)
		}
		reportHostsUpdate("Updated hosts file", customHosts)
	}

	if failed > 0 {
		return fmt.Errorf("refresh failed for %d of %d domains. Their pins stay unchanged", failed, len(entries))
	}
	if len(changed) == 0 {
		printSuccess("All pins up to date. Hosts file unchanged")
	}
	return nil
}

// Lookups run in parallel. Results keep entry order
func refreshAll(entries []hosts.Entry) ([]hosts.Entry, []error) {
	fresh := make([]hosts.Entry, len(entries))
	errs := make([]error, len(entries))

	var wg sync.WaitGroup
	for i, entry := range entries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fresh[i], errs[i] = refreshEntry(entry)
		}()
	}
	wg.Wait()

	return fresh, errs
}

// A partial lookup counts as a failure. Dropping one address family would mix pinned and live IPs
func refreshEntry(entry hosts.Entry) (hosts.Entry, error) {
	staging := entry.Mode == hosts.ModeStaging
	res, err := resolver.Resolve(context.Background(), entry.Domain, staging, entry.V4Only)
	if err != nil {
		return entry, err
	}
	if res.Warning != nil {
		return entry, fmt.Errorf("partial DNS lookup: %w", res.Warning)
	}

	// DNS often rotates answer order. A pin still in the answer set stays
	fresh := entryFromResult(res, entry.V4Only)
	if slices.Contains(res.IPv4Addrs, entry.IPv4) {
		fresh.IPv4 = entry.IPv4
	}
	if slices.Contains(res.IPv6Addrs, entry.IPv6) {
		fresh.IPv6 = entry.IPv6
	}
	return fresh, nil
}

func describeChanges(old, fresh hosts.Entry) []string {
	var changes []string
	if old.IPv4 != fresh.IPv4 {
		changes = append(changes, fmt.Sprintf("IPv4 %s -> %s", orDash(old.IPv4), orDash(fresh.IPv4)))
	}
	if old.IPv6 != fresh.IPv6 {
		changes = append(changes, fmt.Sprintf("IPv6 %s -> %s", orDash(old.IPv6), orDash(fresh.IPv6)))
	}
	if old.TargetCNAME != fresh.TargetCNAME {
		changes = append(changes, fmt.Sprintf("target %s -> %s", orDash(old.TargetCNAME), orDash(fresh.TargetCNAME)))
	}
	return changes
}
