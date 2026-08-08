package main

import (
	"context"
	"fmt"
	"os"

	"github.com/game-alerts/external-trigger/internal/app"
)

func main() {
	ctx := context.Background()

	a, err := app.New(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to initialize app:", err)
		os.Exit(1)
	}

	if err := a.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "app terminated with error:", err)
		os.Exit(1)
	}
}
