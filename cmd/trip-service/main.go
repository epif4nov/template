package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/epif4nov/template/internal/config"
	"github.com/epif4nov/template/internal/container"
	"github.com/epif4nov/template/internal/infra/telemetry"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		telemetry.NewLogger(os.Stdout, slog.LevelError).Error("service failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	// Загружаем конфигурацию.
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// Настраиваем логирование.
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		return fmt.Errorf("invalid log level: %w", err)
	}

	logger := telemetry.NewLogger(os.Stdout, level)
	signals, err := telemetry.New(context.Background(), cfg.OTLPEndpoint, cfg.OTLPProtocol, version, logger)
	if err != nil {
		return err
	}
	// Reuse one shutdown deadline for HTTP and telemetry.
	var shutdownDeadline time.Time
	var shutdownStage atomic.Value
	shutdownStage.Store("startup")
	var watchdog *time.Timer
	defer func() {
		if watchdog != nil {
			watchdog.Stop()
		}
	}()
	defer func() {
		shutdownStage.Store("telemetry")
		if shutdownDeadline.IsZero() {
			shutdownDeadline = time.Now().Add(cfg.ShutdownTimeout)
		}
		ctx, cancel := context.WithDeadline(context.Background(), shutdownDeadline)
		defer cancel()
		if err := signals.Shutdown(ctx); err != nil {
			logger.Error("telemetry shutdown failed", "error", err)
		}
	}()

	app, err := container.New(context.Background(), cfg, logger, signals)
	if err != nil {
		return fmt.Errorf("create container: %w", err)
	}
	defer func() { shutdownStage.Store("resources"); app.Close() }()
	// Настраиваем HTTP-сервер.
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           app.Handler,
		ReadTimeout:       cfg.HTTPReadTimeout,
		ReadHeaderTimeout: cfg.HTTPReadHeaderTimeout,
		WriteTimeout:      cfg.HTTPWriteTimeout,
		IdleTimeout:       cfg.HTTPIdleTimeout,
	}

	grpcListener, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("listen grpc: %w", err)
	}
	defer grpcListener.Close()

	app.Start(context.Background())
	logger.Info("service started")
	// Обрабатываем сигналы остановки.
	signalCtx, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT,
		syscall.SIGTERM,
	)
	defer stop()

	serverErrors := make(chan error, 2)

	go func() {
		logger.Info("gRPC server starting", "address", cfg.GRPCAddr)
		if err := app.GRPCServer.Serve(grpcListener); err != nil {
			serverErrors <- fmt.Errorf("grpc server: %w", err)
		}
	}()

	go func() {
		logger.Info("HTTP server starting", "address", cfg.HTTPAddr)

		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()

	var serveErr error

	select {
	case <-signalCtx.Done():
		logger.Info("shutdown signal received")
	case serveErr = <-serverErrors:
		logger.Error("server failed", "error", serveErr)
	}

	// Один дедлайн для всех компонентов.
	shutdownDeadline = time.Now().Add(cfg.ShutdownTimeout)
	shutdownStage.Store("HTTP and gRPC servers")
	watchdog = time.AfterFunc(cfg.ShutdownTimeout, func() {
		logger.Error("shutdown deadline exceeded; forcing exit", "component", shutdownStage.Load())
		os.Exit(1)
	})

	shutdownCtx, cancelShutdown := context.WithDeadline(
		context.Background(),
		shutdownDeadline,
	)
	defer cancelShutdown()

	// Сначала прекращаем принимать HTTP-запросы.
	var shutdownErr error

	app.ClosePositionStreams()
	app.GRPCHealth.Shutdown()

	grpcDone := make(chan struct{})
	go func() {
		app.GRPCServer.GracefulStop()
		close(grpcDone)
	}()

	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		shutdownErr = fmt.Errorf("HTTP shutdown: %w", err)
	}

	// Затем останавливаем сканер, очередь и воркеров.
	select {
	case <-grpcDone:
		logger.Info("gRPC server stopped")
	case <-shutdownCtx.Done():
		app.GRPCServer.Stop()
		shutdownErr = errors.Join(
			shutdownErr,
			fmt.Errorf("grpc shutdown: %w", shutdownCtx.Err()),
		)
	}

	shutdownStage.Store("position service")
	if err := app.Shutdown(shutdownCtx); err != nil {
		shutdownErr = errors.Join(
			shutdownErr,
			fmt.Errorf("position workers shutdown: %w", err),
		)
	}

	if serveErr != nil {
		shutdownErr = errors.Join(shutdownErr, serveErr)
	}

	logger.Info("service shutdown completed")
	return shutdownErr
}
