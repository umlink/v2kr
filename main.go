package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"

	"github.com/umlink/v2kr/internal/cli"
	"github.com/umlink/v2kr/internal/web"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	args := os.Args[1:]
	var code int
	if len(args) > 0 && args[0] == "serve" {
		code = web.Run(ctx, args[1:], os.Stdout, os.Stderr, exec.LookPath)
	} else {
		code = cli.Run(ctx, args, os.Stdout, os.Stderr, exec.LookPath)
	}
	cancel()
	os.Exit(code)
}
