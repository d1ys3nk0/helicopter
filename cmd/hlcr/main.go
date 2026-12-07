package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/d1ys3nk0/helicopter/model"
	"github.com/d1ys3nk0/helicopter/render"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

const usage = `Usage: hlcr <command>
  validate --mp MODEL --ap ANNOTATIONS
  validate-model --mp MODEL --schema SCHEMA
  validate-annotations --mp MODEL --ap ANNOTATIONS
  generate --mp MODEL --ap ANNOTATIONS -o HTML`

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, usage)
		return 0
	case "validate":
		return validate(args[1:], stdout, stderr)
	case "validate-model":
		return focusedCheck{
			command:     "validate-model",
			flag:        "schema",
			placeholder: "SCHEMA",
			description: "JSON Schema file",
			success:     "Model is valid against the supplied schema.",
			check:       model.VerifyModel,
		}.run(args[1:], stdout, stderr)
	case "validate-annotations":
		return focusedCheck{
			command:     "validate-annotations",
			flag:        "ap",
			placeholder: "ANNOTATIONS",
			description: "annotations YAML file",
			success:     "Annotations are valid and all required descriptions are present.",
			check:       model.VerifyAnnotations,
		}.run(args[1:], stdout, stderr)
	case "generate":
		return generate(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "hlcr: unknown command %q\n", args[0])
		return 2
	}
}

// focusedCheck wires one focused validation subcommand to its model checker.
type focusedCheck struct {
	command     string
	flag        string
	placeholder string
	description string
	success     string
	check       func(string, string) error
}

func (c focusedCheck) run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("hlcr "+c.command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	mp := flags.String("mp", "", "model facts YAML file")
	path := flags.String(c.flag, "", c.description)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: hlcr "+c.command+" --mp MODEL --"+c.flag+" "+c.placeholder)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *mp == "" || *path == "" || flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	if err := c.check(*mp, *path); err != nil {
		fmt.Fprintf(stderr, "hlcr: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, c.success)
	return 0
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

func generate(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("hlcr generate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	mp := flags.String("mp", "", "model facts YAML file")
	ap := flags.String("ap", "", "annotations YAML file")
	out := flags.String("o", "", "output HTML file")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: hlcr generate --mp MODEL --ap ANNOTATIONS -o HTML")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *mp == "" || *ap == "" || *out == "" || flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	if err := render.Generate(*mp, *ap, *out); err != nil {
		fmt.Fprintf(stderr, "hlcr: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Generated", *out)
	return 0
}
