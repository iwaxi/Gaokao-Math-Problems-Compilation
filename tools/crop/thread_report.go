package main

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/DxAThing/Gaokao-Math-Problems-Compilation/tools/crop/internal/threadreport"
)

func main() {
	phaseValue := flag.String("phase", "", "initial or review")
	reportBase64 := flag.String("report-base64", "", "base64-encoded complete thread report")
	flag.Parse()
	phase := threadreport.Phase(*phaseValue)
	if phase != threadreport.Initial && phase != threadreport.Review {
		exitError(fmt.Errorf("-phase must be initial or review"))
	}
	report, err := base64.StdEncoding.DecodeString(*reportBase64)
	if err != nil {
		exitError(fmt.Errorf("decode report: %w", err))
	}
	decision, err := threadreport.ParseWithSolutionBaseline(
		string(report),
		phase,
		".",
		"tools/typeset/events.tsv",
	)
	if err != nil {
		exitError(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(decision); err != nil {
		exitError(err)
	}
}

func exitError(err error) {
	_, _ = fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}
