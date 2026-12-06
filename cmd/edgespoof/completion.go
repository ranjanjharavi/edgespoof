package main

import (
	_ "embed"
	"fmt"
	"io"

	"github.com/ranjanjharavi/edgespoof/internal/hosts"
)

//go:embed completion.zsh
var zshCompletion string

// Backs the hidden __domains command. The completion script reads one domain per line
func printPinnedDomains(w io.Writer, mgr *hosts.Manager) error {
	entries, err := mgr.List()
	if err != nil {
		return err
	}

	for _, e := range entries {
		fmt.Fprintln(w, e.Domain)
	}
	return nil
}
