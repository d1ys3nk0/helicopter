package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/d1ys3nk0/helicopter/model"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Usage: hlcr validate --mp MODEL --ap ANNOTATIONS")
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, "Usage: hlcr validate --mp MODEL --ap ANNOTATIONS")
		return 0
	case "validate":
		return validate(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "hlcr: unknown command %q\n", args[0])
		return 2
	}
}

func validate(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("hlcr validate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	modelPath := flags.String("mp", "", "model facts YAML file")
	annotationsPath := flags.String("ap", "", "annotations YAML file")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: hlcr validate --mp MODEL --ap ANNOTATIONS")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *modelPath == "" || *annotationsPath == "" || flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	if _, err := model.Load(*modelPath, *annotationsPath); err != nil {
		fmt.Fprintf(stderr, "hlcr: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Model and annotations are valid.")
	return 0
}
