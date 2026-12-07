package main

import (
	"fmt"
	"os"

	"github.com/evanw/esbuild/pkg/api"
)

// Measurement tool: transform one file to a target the engine can parse.
func main() {
	if len(os.Args) < 3 {
		fmt.Println("usage: esb <in> <out>")
		os.Exit(2)
	}
	src, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	r := api.Transform(string(src), api.TransformOptions{Target: api.ES2017, Loader: api.LoaderJS})
	if len(r.Errors) > 0 {
		for _, e := range r.Errors {
			fmt.Println("error:", e.Text)
		}
		os.Exit(1)
	}
	if err := os.WriteFile(os.Args[2], r.Code, 0o644); err != nil {
		panic(err)
	}
}
