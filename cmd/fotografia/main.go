// Command fotografia runs the fotografia.app server: the JSON API, the embedded web app and the background jobs.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the time zone database, so the binary does not depend on the host's

	"fotografia/internal/api"
	"fotografia/internal/config"
	"fotografia/internal/db"
	"fotografia/internal/events"
	"fotografia/web"
)

var version = "dev"

// main runs `fotografia admin ...` when asked to and starts the server otherwise, exiting with status 1 on error.
func main() {
	if len(os.Args) > 1 && os.Args[1] == "admin" {
		if err := runAdmin(context.Background(), os.Args[2:], os.Stdin, os.Getenv); err != nil {
			fmt.Fprintln(os.Stderr, "fotografia admin:", err)
			os.Exit(1)
		}
		return
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("shutting down", "err", err)
		os.Exit(1)
	}
}

// run loads the configuration, opens the database and serves HTTP until SIGINT or SIGTERM,
// then shuts down gracefully.
func run(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	d, err := db.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer d.Close() //nolint:errcheck // closing at exit, nothing left to do on failure

	srv := api.New(d, cfg, events.New(), log)
	go srv.Housekeeping(ctx, time.Hour) // runs once right away

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Routes(web.Dist()),
		ReadHeaderTimeout: 10 * time.Second,
		// no WriteTimeout: SSE connections stay open indefinitely
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	log.Info("listening", "addr", cfg.Addr, "version", version, "db", cfg.DBPath)
	err = httpSrv.ListenAndServe()
	srv.Close(5 * time.Second) // let the thumbnail runs stop before the database closes
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
