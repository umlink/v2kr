package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"

	"github.com/umlink/v2kr/internal/cli"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, exec.LookPath)
	cancel()
	os.Exit(code)
}
