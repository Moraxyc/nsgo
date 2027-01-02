package main

import (
	"flag"
	"fmt"
	"strings"
)

// parseCommand keeps flag.Parse's flags-before-path convention, but never silently discards what it leaves after the path. A negative paths count lets test forward go test arguments instead.
func parseCommand(fs *flag.FlagSet, args []string, paths int) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if paths < 0 {
		patterns, rest := splitTestArgs(fs.Args())
		if err := misplacedFlags(fs, patterns, rest, goTestOwnFlags); err != nil {
			return err
		}
		return pathError(fs.Name(), rest)
	}
	if fs.NArg() <= paths {
		return nil
	}
	if paths > 0 {
		// The positional arguments are those before the first flag left after them, up to paths of them.
		n := 0
		for n < paths && !strings.HasPrefix(fs.Arg(n), "-") {
			n++
		}
		if err := misplacedFlags(fs, fs.Args()[:n], fs.Args()[n:], nil); err != nil {
			return err
		}
		if paths == 1 {
			return fmt.Errorf("%s: takes one path, not %q as well", fs.Name(), fs.Arg(paths))
		}
		return fmt.Errorf("%s: takes at most %d arguments, not %q as well", fs.Name(), paths, fs.Arg(paths))
	}
	return fmt.Errorf("%s: takes no positional arguments, got %q", fs.Name(), fs.Arg(0))
}

// pathError refuses arguments after the paths a command takes: paths go before the first flag. check forwards no flags, so it refuses any remaining argument, flag or not.
func pathError(command string, args []string) error {
	if command == "check" {
		if len(args) > 0 {
			return fmt.Errorf("check: takes paths before its flags, not %q after them", args[0])
		}
		return nil
	}
	if packages := packageArgs(args); len(packages) > 0 {
		return fmt.Errorf("%s: takes package patterns before its flags, not %q after them", command, packages[0])
	}
	return nil
}

// parseCheckPaths parses check's flags and returns the paths before any flags, refusing arguments or flags after them, including a trailing --.
func parseCheckPaths(fs *flag.FlagSet, args []string) ([]string, error) {
	if err := parseCommand(fs, args, -1); err != nil {
		return nil, err
	}
	paths, _ := splitTestArgs(fs.Args())
	if len(paths) != len(fs.Args()) {
		return nil, fmt.Errorf("%s: takes paths before its flags, not %q after them", fs.Name(), "--")
	}
	return paths, nil
}

// testPathError refuses a package among the flags a run forwards: patterns go before the first flag, as go test's do.
func testPathError(args []string) error {
	return pathError("test", args)
}

// goTestOwnFlags are test's flags that go test defines too. After the directory they are go test's: headless runs forward them, and a target run handles or refuses them in parseTargetTestFlags.
var goTestOwnFlags = map[string]bool{"run": true, "timeout": true, "bench": true, "failfast": true, "trace": true, "ldflags": true, "v": true, "tags": true, "race": true, "count": true, "cover": true}

// misplacedFlags refuses one of the command's own flags written after its path or patterns, unless forwarded names it as an argument the command hands on.
func misplacedFlags(fs *flag.FlagSet, paths, args []string, forwarded map[string]bool) error {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-args" || a == "--args" || a == "--" {
			break // The headless test binary's own arguments.
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-"), "=")
		name = strings.TrimPrefix(name, "test.")
		if f := fs.Lookup(name); f != nil && !forwarded[name] {
			option := "-" + name
			if hasValue {
				option += "=" + value
			} else if b, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !b.IsBoolFlag() {
				if i+1 < len(args) {
					option += " " + fmt.Sprintf("%q", args[i+1])
				}
			}
			if len(paths) == 0 {
				paths = []string{"."}
			}
			quoted := make([]string, len(paths))
			for j, p := range paths {
				quoted[j] = fmt.Sprintf("%q", p)
			}
			return fmt.Errorf("%s: flags go before the directory: %s %s %s %s", fs.Name(), nsgoCommand(), fs.Name(), option, strings.Join(quoted, " "))
		}
		if !hasValue && !goTestBoolFlags[name] && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			i++
		}
	}
	return nil
}
