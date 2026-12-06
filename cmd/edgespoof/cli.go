package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/ranjanjharavi/edgespoof/internal/hostname"
	"github.com/ranjanjharavi/edgespoof/internal/hosts"
)

// Public commands. A new name here needs a line in printUsage, completion.zsh, and README.
// TestCompletionListsAllCommands checks completion.zsh
var commands = []string{
	"resolve", "set", "unset", "refresh", "list", "status", "clear",
	"doctor", "completion", "help", "version",
}

// Hidden. Used by the completion script
const domainsCommand = "__domains"

type command struct {
	name    string
	domain  string
	staging bool
	v4Only  bool
	ips     manualIPs
}

func parseCommand(args []string) (command, error) {
	if len(args) == 0 {
		return command{name: "help"}, nil
	}

	cmd := command{name: strings.ToLower(args[0])}
	switch cmd.name {
	case "rm":
		cmd.name = "unset"
	case "ls":
		cmd.name = "list"
	case "-h", "--help":
		cmd.name = "help"
	case "--version":
		cmd.name = "version"
	case domainsCommand:
	default:
		if !slices.Contains(commands, cmd.name) {
			return command{}, fmt.Errorf("unknown command %q. Run 'edgespoof help' for usage", args[0])
		}
	}

	var local bool
	fs := flag.NewFlagSet(cmd.name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if cmd.name == "resolve" || cmd.name == "set" {
		fs.BoolVar(&cmd.staging, "staging", false, "Use the staging network")
		fs.BoolVar(&cmd.staging, "s", false, "Use the staging network")
		fs.BoolVar(&cmd.v4Only, "v4-only", false, "Resolve IPv4 only")
	}
	if cmd.name == "set" {
		fs.Var(&cmd.ips, "ip", "Pin to this address. No DNS lookup")
		fs.BoolVar(&local, "local", false, "Pin to 127.0.0.1 and ::1")
	}

	flagArgs, positional := splitArguments(fs, args[1:])
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return command{name: "help"}, nil
		}

		return command{}, fmt.Errorf("%s: %w", cmd.name, err)
	}
	if err := applyManualFlags(&cmd, local); err != nil {
		return command{}, err
	}

	switch cmd.name {
	case "resolve", "set", "unset":
		if len(positional) == 0 {
			return command{}, fmt.Errorf("missing domain argument. Usage: edgespoof %s <domain>", cmd.name)
		}
		if len(positional) > 1 {
			return command{}, fmt.Errorf("%s accepts exactly one domain, unexpected argument %q", cmd.name, positional[1])
		}

		name, err := hostname.Normalize(positional[0])
		if err != nil {
			return command{}, err
		}
		cmd.domain = name
	case "completion":
		if len(positional) != 1 {
			return command{}, errors.New("completion needs one shell. Usage: edgespoof completion zsh")
		}
		if positional[0] != "zsh" {
			return command{}, fmt.Errorf("unsupported shell %q. Supported: zsh", positional[0])
		}
	default:
		if len(positional) > 0 {
			return command{}, fmt.Errorf("%s accepts no arguments, unexpected argument %q", cmd.name, positional[0])
		}
	}

	return cmd, nil
}

// Flags may come before or after the domain. A value flag keeps its next argument
func splitArguments(fs *flag.FlagSet, args []string) (flags, positional []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positional = append(positional, arg)
			continue
		}

		flags = append(flags, arg)
		if takesValue(fs, arg) && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}

	return flags, positional
}

// Bool flags and -name=value forms stand alone
func takesValue(fs *flag.FlagSet, arg string) bool {
	name := strings.TrimLeft(arg, "-")
	if strings.Contains(name, "=") {
		return false
	}

	f := fs.Lookup(name)
	if f == nil {
		return false
	}

	boolFlag, ok := f.Value.(interface{ IsBoolFlag() bool })
	if ok && boolFlag.IsBoolFlag() {
		return false
	}
	return true
}

func run(args []string) error {
	cmd, err := parseCommand(args)
	if err != nil {
		return err
	}

	mgr := hosts.NewManager(os.Getenv("EDGESPOOF_HOSTS_PATH"))

	switch cmd.name {
	case "set", "unset", "refresh", "clear":
		if mgr.IsSystem() && os.Geteuid() != 0 {
			return errors.New("modifying /etc/hosts requires root privileges. Re-run with sudo")
		}
	}

	switch cmd.name {
	case "resolve":
		_, err := resolveDomain(cmd)
		return err

	case "set":
		return runSet(cmd, mgr)

	case "unset":
		removed, err := mgr.Remove(cmd.domain)
		if err != nil {
			return fmt.Errorf("failed to update hosts file: %w", err)
		}
		if !removed {
			printDomainNotFound(cmd.domain)
			return nil
		}
		message := fmt.Sprintf("Removed %s from hosts file", cmd.domain)
		reportHostsUpdate(mgr, message)

	case "refresh":
		return runRefresh(mgr)

	case "list":
		entries, err := mgr.List()
		if err != nil {
			return fmt.Errorf("failed to read hosts file: %w", err)
		}
		printEntries(entries)

	case "status":
		entries, err := mgr.List()
		if err != nil || len(entries) == 0 {
			return nil
		}
		printStatus(len(entries))

	case "clear":
		if err := mgr.Clear(); err != nil {
			return fmt.Errorf("failed to clear hosts block: %w", err)
		}
		reportHostsUpdate(mgr, "Cleared all edgespoof entries")

	case "doctor":
		return runDoctor(mgr)

	case "completion":
		fmt.Print(zshCompletion)

	case domainsCommand:
		return printPinnedDomains(os.Stdout, mgr)

	case "help":
		printUsage()

	case "version":
		printVersion()
	}

	return nil
}
