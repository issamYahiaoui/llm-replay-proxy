// Command tape is a record-and-replay proxy for LLM APIs.
package main

import (
	"os"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
