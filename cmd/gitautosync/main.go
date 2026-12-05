package main

import (
	"encoding/json"
	"fmt"
	"io"
	"orionsoftware/gitautosync/internal/lab"
	"orionsoftware/gitautosync/internal/policy"
	"os"
	"runtime"
)

func run(args []string, out io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(out, "Usage: gitautosync doctor | lab")
		return 2
	}
	var v any
	switch args[0] {
	case "doctor":
		v = map[string]any{"product": "GitAutoSync Go Edition", "version": "0.0.4-exp", "production": "HOLD", "os": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version(), "policy": policy.Default(), "sqlite": "not linked", "git_lab_supported": runtime.GOOS == "linux" && runtime.GOARCH == "amd64", "external_operations": false}
	case "lab":
		r, e := lab.Run()
		if e != nil {
			fmt.Fprintln(out, e)
			return 1
		}
		v = r
	default:
		fmt.Fprintln(out, "unknown or unsupported command")
		return 2
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if enc.Encode(v) != nil {
		return 1
	}
	return 0
}
func main() { os.Exit(run(os.Args[1:], os.Stdout)) }
