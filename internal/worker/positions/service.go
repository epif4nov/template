package positions

import (
	"context"
	"fmt"
)

type Service struct {
	scanner *Scanner
	queue   *Queue
	pool    *Pool

	stopScanner context.CancelFunc
	stopWorkers context.CancelFunc
	scannerDone chan struct{}
}

func NewService(
	scanner *Scanner,
	queue *Queue,
	pool *Pool,
) *Service {
	return &Service{
		scanner: scanner,
		queue:   queue,
		pool:    pool,
	}
}

// Start запускается один раз при старте приложения.
func (s *Service) Start(ctx context.Context) {
	scanCtx, stopScanner := context.WithCancel(ctx)
	workCtx, stopWorkers := context.WithCancel(ctx)

	s.stopScanner = stopScanner
	s.stopWorkers = stopWorkers
	s.scannerDone = make(chan struct{})

	// Сначала запускаем воркеров.
	s.pool.Start(workCtx)

	// Затем запускаем один сканер.
	go func() {
		defer close(s.scannerDone)
		defer s.queue.Close()
		s.scanner.Run(scanCtx)
	}()
}

// Shutdown останавливает сканер, затем даёт
// воркерам доработать очередь.
func (s *Service) Shutdown(ctx context.Context) error {
	if s.stopScanner == nil {
		return nil
	}

	// Новые задачи больше не должны поступать.
	s.stopScanner()

	select {
	case <-s.scannerDone:
		// Сканер завершился.
	case <-ctx.Done():
		s.stopWorkers()
		s.pool.logger.Error("position shutdown deadline exceeded", "component", "scanner", "error", ctx.Err())
		return fmt.Errorf("stop scanner: %w", ctx.Err())
	}

	if err := s.pool.WaitContext(ctx); err != nil {
		s.stopWorkers()
		s.pool.logger.Error("position shutdown deadline exceeded", "component", "workers", "error", err)
		return fmt.Errorf("stop workers: %w", err)
	}
	s.stopWorkers()
	return nil
}
