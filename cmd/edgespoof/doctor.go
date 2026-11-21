package main

import (
	"fmt"

	"github.com/ranjanjharavi/edgespoof/internal/doctor"
	"github.com/ranjanjharavi/edgespoof/internal/hosts"
)

// One line per finding. Errors fail the run, warnings do not
func runDoctor(mgr *hosts.Manager) error {
	findings, err := doctor.Check(mgr)
	if err != nil {
		return fmt.Errorf("failed to check hosts file: %w", err)
	}
	if len(findings) == 0 {
		printSuccess("No problems found in " + mgr.Path)
		return nil
	}

	errorCount := 0
	for _, f := range findings {
		printFinding(f)
		if f.Severity == doctor.SeverityError {
			errorCount++
		}
	}

	if errorCount > 0 {
		return fmt.Errorf("%s failed checks. Errors: %d. Warnings: %d", mgr.Path, errorCount, len(findings)-errorCount)
	}
	return nil
}
