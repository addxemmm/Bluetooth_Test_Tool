// Command server runs the Bluetooth Test Tool web console and API.
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	bluetoothtesttool "github.com/addxemmm/bluetooth-test-tool"
	"github.com/addxemmm/bluetooth-test-tool/internal/api"
	"github.com/addxemmm/bluetooth-test-tool/internal/bluetooth"
	"github.com/addxemmm/bluetooth-test-tool/internal/config"
	"github.com/addxemmm/bluetooth-test-tool/internal/job"
	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
	"github.com/addxemmm/bluetooth-test-tool/internal/system"
	"github.com/addxemmm/bluetooth-test-tool/internal/webui"
)

func main() {
	cfg := config.Load()
	if err := cfg.EnsureDirs(); err != nil {
		log.Fatalf("prepare runtime directories: %v", err)
	}
	runner := sysop.ExecRunner{}
	jobs := job.NewManager(100)
	bt := bluetooth.NewManager(cfg, runner, jobs, bluetoothtesttool.Version)
	sys := system.New(cfg, runner, bluetoothtesttool.Version, bt)
	apiServer := api.New(cfg, bluetoothtesttool.Version, jobs, bt, sys, runner)
	handler := webui.Handler(apiServer.Handler())

	baseCtx, cancelBase := context.WithCancel(context.Background())
	defer cancelBase()
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return baseCtx
		},
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Printf("Bluetooth Test Tool %s listening on http://%s", bluetoothtesttool.Version, cfg.ListenAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Printf("shutting down...")
	case err := <-errCh:
		log.Printf("http server error: %v", err)
	}

	grace := cfg.ShutdownGrace
	if grace <= 0 {
		grace = 15 * time.Second
	}
	httpShutdownCtx, cancelHTTP := context.WithTimeout(context.Background(), grace)
	defer cancelHTTP()
	cancelBase()
	if err := srv.Shutdown(httpShutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}
	bt.Close()
	jobShutdownCtx, cancelJobs := context.WithTimeout(context.Background(), grace)
	defer cancelJobs()
	jobs.Shutdown(jobShutdownCtx)
}
