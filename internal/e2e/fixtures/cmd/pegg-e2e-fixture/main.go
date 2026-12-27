package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "usage: pegg-e2e-fixture <mock-llm|mock-mcp|mock-lsp> [flags]\n")
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "mock-llm":
		err = runMockLLM(os.Args[2:])
	case "mock-mcp":
		err = runMockMCP()
	case "mock-lsp":
		err = runMockLSP()
	default:
		fmt.Fprintf(os.Stderr, "pegg-e2e-fixture: unknown command %q\n", os.Args[1])
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "pegg-e2e-fixture: %v\n", err)
		os.Exit(1)
	}
}
