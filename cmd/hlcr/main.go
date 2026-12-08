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
  validate --model MODEL
  validate-model --model MODEL [--schema SCHEMA]
  validate-coverage --model MODEL
  generate --model MODEL [--require-coverage] -o HTML`

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	command := args[0]
	flags := flag.NewFlagSet("hlcr "+command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	modelPath := flags.String("model", "", "model YAML file")
	var check func(string) error
	var success, suffix string
	var outputPath string
	switch command {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, usage)
		return 0
	case "validate":
		check = func(path string) error {
			_, err := model.Load(path)
			return err
		}
		success = "Model is valid."
	case "validate-model":
		schema := flags.String("schema", "", "JSON Schema file (defaults to the embedded model schema)")
		suffix = " [--schema SCHEMA]"
		check = func(path string) error {
			return model.VerifyModel(path, *schema)
		}
		success = "Model is valid against the selected schema."
	case "validate-coverage":
		check = model.VerifyCoverage
		success = "Model is valid and all required descriptions are present."
	case "generate":
		requireCoverage := flags.Bool("require-coverage", false, "require all model descriptions covered by validate-coverage")
		flags.StringVar(&outputPath, "o", "", "output HTML file")
		suffix = " [--require-coverage] -o HTML"
		check = func(path string) error {
			return render.GenerateWithOptions(path, outputPath, render.Options{RequireCoverage: *requireCoverage})
		}
	default:
		fmt.Fprintf(stderr, "hlcr: unknown command %q\n", command)
		return 2
	}
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: hlcr "+command+" --model MODEL"+suffix)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *modelPath == "" || flags.NArg() != 0 || (command == "generate" && outputPath == "") {
		flags.Usage()
		return 2
	}
	if err := check(*modelPath); err != nil {
		fmt.Fprintf(stderr, "hlcr: %v\n", err)
		return 1
	}
	if command == "generate" {
		fmt.Fprintln(stdout, "Generated", outputPath)
	} else {
		fmt.Fprintln(stdout, success)
	}
	return 0
}
