// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Command f5 is a unified front-end for the F5 JPEG steganography toolkit. With
// no arguments on a terminal it launches an interactive Bubble Tea UI; with a
// subcommand it runs non-interactively (see `f5 help`), so the same binary
// serves both interactive use and scripting.
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
)

func main() {
	args := os.Args[1:]
	wantTUI := len(args) == 0 || (len(args) == 1 && args[0] == "tui")

	if wantTUI {
		if !term.IsTerminal(os.Stdout.Fd()) {
			if len(args) == 1 { // "tui" explicitly requested off a terminal
				fmt.Fprintln(os.Stderr, "error: stdout is not a terminal; cannot start the interactive UI")
				os.Exit(1)
			}
			fmt.Fprint(os.Stdout, usage)
			return
		}
		if _, err := tea.NewProgram(newModel()).Run(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}

	os.Exit(runCLI(args, os.Stdout, os.Stderr))
}
