package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/epif4nov/template/internal/config"
	"github.com/epif4nov/template/internal/consumer/tripcommands"
	pushgateway "github.com/epif4nov/template/internal/gateway/push"
	api "github.com/epif4nov/template/internal/generated"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
	grpcmiddleware "github.com/epif4nov/template/internal/grpc"
	tripgrpc "github.com/epif4nov/template/internal/grpc/trip"
	"github.com/epif4nov/template/internal/grpc/trip/watch"
	"github.com/epif4nov/template/internal/http/middleware"
	"github.com/epif4nov/template/internal/http/response"
	createhandler "github.com/epif4nov/template/internal/http/trip/create"
	finishhandler "github.com/epif4nov/template/internal/http/trip/finish"
	gethandler "github.com/epif4nov/template/internal/http/trip/get"
	listpositionhandler "github.com/epif4nov/template/internal/http/trip/positions/list"
	savepositionhandler "github.com/epif4nov/template/internal/http/trip/positions/save"
	"github.com/epif4nov/template/internal/infra/kafka"
	"github.com/epif4nov/template/internal/infra/postgres/transaction"
	"github.com/epif4nov/template/internal/infra/telemetry"
	repository "github.com/epif4nov/template/internal/repository/trip"
	"github.com/epif4nov/template/internal/usecase/trip/create"
	"github.com/epif4nov/template/internal/usecase/trip/finish"
	"github.com/epif4nov/template/internal/usecase/trip/get"
	listposition "github.com/epif4nov/template/internal/usecase/trip/positions/list"
	saveposition "github.com/epif4nov/template/internal/usecase/trip/positions/save"
	workerpositions "github.com/epif4nov/template/internal/worker/positions"
)

type Container struct {
	positionHub *watch.Hub
	consumer    *kafka.Consumer

	producer *kafka.Producer

	GRPCServer *grpc.Server
	GRPCHealth *health.Server

	pool            *pgxpool.Pool
	business        *telemetry.Business
	Handler         http.Handler
	positionService *workerpositions.Service
	pushGateway     *pushgateway.Gateway
}

func (c *Container) Close() {
	c.ClosePositionStreams()
	if c.consumer != nil {
		c.consumer.Close()
	}

	if c.producer != nil {
		c.producer.Close()
	}

	if c.business != nil {
		c.business.UnregisterActiveTrips()
	}

	if c.pushGateway != nil {
		c.pushGateway.Close()
	}
	c.pool.Close()
}

func New(ctx context.Context, cfg config.Config, logger *slog.Logger, signals *telemetry.Providers) (*Container, error) {
	interceptors, err := grpcmiddleware.New(
		logger, signals.Traces, signals.Metrics,
	)
	if err != nil {
		return nil, err
	}

	streamInterceptors, err := grpcmiddleware.NewStream(
		logger, signals.Traces, signals.Metrics,
	)
	if err != nil {
		return nil, err
	}

	if err != nil {
		return nil, fmt.Errorf(
			"create grpc stream middleware: %w", err,
		)
	}

	if err != nil {
		return nil, fmt.Errorf("create grpc middleware: %w", err)
	}

	pgTracer, err := telemetry.NewPostgres(signals.Traces, signals.Metrics)
	if err != nil {
		return nil, err
	}
	business, err := telemetry.NewBusiness(signals.Metrics, logger)
	if err != nil {
		return nil, err
	}
	mw, err := middleware.New(logger, signals.Traces, signals.Metrics)
	if err != nil {
		return nil, err
	}
	// Настраиваем пул соединений PostgreSQL.
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", err)
	}

	poolCfg.ConnConfig.Tracer = pgTracer
	poolCfg.MaxConns = cfg.DatabaseMaxConns
	poolCfg.MinConns = cfg.DatabaseMinConns
	poolCfg.MaxConnLifetime = cfg.DatabaseMaxConnLifetime
	poolCfg.ConnConfig.ConnectTimeout = cfg.DatabaseConnectTimeout

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	// Проверяем доступность базы при запуске.
	pingCtx, cancelPing := context.WithTimeout(
		ctx,
		cfg.DatabaseConnectTimeout,
	)
	err = pool.Ping(pingCtx)
	cancelPing()

	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("database ping: %w", err)
	}

	logger.Info("database connected")

	if err := business.RegisterActiveTrips(
		signals.Metrics,
		func(ctx context.Context) (int64, error) {
			queryCtx, cancel := context.WithTimeout(
				ctx,
				cfg.DatabaseQueryTimeout,
			)
			defer cancel()

			var count int64

			err := pool.QueryRow(
				queryCtx,
				`SELECT COUNT(*)
				FROM trips
				WHERE status = 'active'`,
			).Scan(&count)

			return count, err
		},
	); err != nil {
		pool.Close()
		return nil, fmt.Errorf(
			"register active trips metric: %w", err,
		)
	}

	repo := repository.New(pool)
	tx := transaction.NewManager(pool, cfg.DatabaseQueryTimeout)
	now := func() time.Time { return time.Now().UTC() }

	positionQueue, err := workerpositions.NewQueue(
		cfg.PositionQueueSize,
	)
	if err != nil {
		business.UnregisterActiveTrips()
		pool.Close()
		return nil, fmt.Errorf("create position queue: %w", err)
	}

	pushGateway, err := pushgateway.New(
		cfg.PushGRPCAddr,
		cfg.PushRequestTimeout,
		logger,
		signals.Traces,
		signals.Metrics,
	)
	if err != nil {
		business.UnregisterActiveTrips()
		pool.Close()
		return nil, fmt.Errorf("create push gateway: %w", err)
	}

	workerPool, err := workerpositions.NewPool(
		positionQueue,
		pushGateway,
		repo,
		logger,
		cfg.PositionWorkers,
		cfg.PositionStaleAfter,
		cfg.PushRequestTimeout,
		cfg.DatabaseQueryTimeout,
	)
	if err != nil {
		pushGateway.Close()
		business.UnregisterActiveTrips()
		pool.Close()
		return nil, fmt.Errorf("create worker pool: %w", err)
	}

	scanner, err := workerpositions.NewScanner(
		repo,
		positionQueue,
		logger,
		cfg.PositionCheckInterval,
		cfg.PositionStaleAfter,
		cfg.DatabaseQueryTimeout,
	)
	if err != nil {
		pushGateway.Close()
		business.UnregisterActiveTrips()
		pool.Close()
		return nil, fmt.Errorf("create scanner: %w", err)
	}

	positionSignals, err := telemetry.NewPositions(signals.Metrics, signals.Traces, positionQueue.Len)
	if err != nil {
		pushGateway.Close()
		business.UnregisterActiveTrips()
		pool.Close()
		return nil, fmt.Errorf("create position telemetry: %w", err)
	}
	workerPool.SetSignals(positionSignals)
	scanner.SetSignals(positionSignals)

	positionService := workerpositions.NewService(
		scanner,
		positionQueue,
		workerPool,
	)

	positionHub := watch.NewHub(16)
	savePositionUseCase := saveposition.New(repo, tx, now)
	savePositionUseCase.SetOnSaved(func(ctx context.Context, id uuid.UUID) {
		positionQueue.Cancel(id)
		positionSignals.Saved(ctx)
	})

	streamingSaveUseCase := watch.Save{
		Next: savePositionUseCase,
		Hub:  positionHub,
	}

	producer, err := kafka.NewProducer(
		cfg.BrokerBrokers,
		cfg.TripEventsTopic,
		logger,
		signals.Traces,
		signals.Metrics,
	)
	if err != nil {
		pushGateway.Close()
		business.UnregisterActiveTrips()
		pool.Close()
		return nil, fmt.Errorf("create kafka producer: %w", err)
	}

	createUseCase := telemetry.Create{
		Next:    create.New(repo, tx, now),
		Signals: business,
	}
	getUseCase := get.New(repo)
	finishBusinessUseCase := telemetry.Finish{
		Next:    finish.New(repo, tx, now),
		Signals: business,
	}
	finishUseCase := kafka.Finish{
		Next: watch.Finish{
			Next: finishBusinessUseCase,
			Hub:  positionHub,
		},
		Publisher: producer,
	}

	listPositionsUseCase := listposition.New(repo)

	handler := &handlers{
		create: createhandler.New(
			createUseCase, cfg.DatabaseQueryTimeout, logger,
		),
		get: gethandler.New(
			getUseCase, cfg.DatabaseQueryTimeout, logger,
		),
		finish: finishhandler.New(
			finishUseCase, cfg.DatabaseQueryTimeout, logger,
		),
		pool:    pool,
		timeout: cfg.DatabaseQueryTimeout,
		savePosition: savepositionhandler.New(
			streamingSaveUseCase, cfg.DatabaseQueryTimeout, logger,
		),
		listPositions: listpositionhandler.New(
			listPositionsUseCase, cfg.DatabaseQueryTimeout, logger,
		),
	}

	grpcServer := grpc.NewServer(
		grpc.ChainUnaryInterceptor(interceptors...),
		grpc.ChainStreamInterceptor(streamInterceptors...),
	)

	pb.RegisterTripServiceServer(grpcServer, tripgrpc.New(positionHub,
		logger,
		createUseCase.Execute,
		getUseCase.Execute,
		finishUseCase.Execute,
		streamingSaveUseCase.Execute,
		listPositionsUseCase.Execute,
	))

	grpcHealth := health.NewServer()
	healthpb.RegisterHealthServer(grpcServer, grpcHealth)
	grpcHealth.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	grpcHealth.SetServingStatus(
		"tripgo.trip.v1.TripService",
		healthpb.HealthCheckResponse_SERVING,
	)

	reflection.Register(grpcServer)

	commandHandler := tripcommands.New(
		pool,
		tx,
		createUseCase.Next.Execute,
		business.RecordCreated,
	)

	consumer, err := kafka.NewConsumer(
		cfg.BrokerBrokers,
		cfg.TripCommandsTopic,
		cfg.ConsumerGroup,
		cfg.TripCommandsDLQTopic,
		commandHandler,
		producer,
		logger,
		signals.Traces,
		signals.Metrics,
	)
	if err != nil {
		producer.Close()
		pushGateway.Close()
		business.UnregisterActiveTrips()
		pool.Close()
		return nil, fmt.Errorf("create consumer: %w", err)
	}

	router := chi.NewRouter()
	api.HandlerWithOptions(handler, api.ChiServerOptions{BaseRouter: router, ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
		response.Problem(w, 400, "invalid_request", "Invalid request", err.Error())
	}})
	return &Container{
		positionHub: positionHub,
		consumer:    consumer,

		producer: producer,

		GRPCServer: grpcServer,
		GRPCHealth: grpcHealth,

		pool:            pool,
		business:        business,
		Handler:         mw.Wrap(router),
		positionService: positionService,
		pushGateway:     pushGateway,
	}, nil
}

type handlers struct {
	api.Unimplemented
	create        *createhandler.Handler
	get           *gethandler.Handler
	finish        *finishhandler.Handler
	pool          interface{ Ping(context.Context) error }
	timeout       time.Duration
	savePosition  *savepositionhandler.Handler
	listPositions *listpositionhandler.Handler
}

func (h *handlers) CreateTrip(w http.ResponseWriter, r *http.Request, p api.CreateTripParams) {
	h.create.Handle(w, r, p)
}

func (h *handlers) GetTrip(w http.ResponseWriter, r *http.Request, id api.TripId) {
	h.get.Handle(w, r, id)
}

func (h *handlers) FinishTrip(w http.ResponseWriter, r *http.Request, id api.TripId) {
	h.finish.Handle(w, r, id)
}

func (h *handlers) CreateTripPosition(
	w http.ResponseWriter,
	r *http.Request,
	id api.TripId,
) {
	h.savePosition.Handle(w, r, id)
}

func (h *handlers) ListTripPositions(
	w http.ResponseWriter,
	r *http.Request,
	id api.TripId,
) {
	h.listPositions.Handle(w, r, id)
}

func (h *handlers) Health(w http.ResponseWriter, _ *http.Request) {
	response.JSON(w, 200, api.HealthResponse{Status: api.Ok})
}

func (h *handlers) Ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	if err := h.pool.Ping(ctx); err != nil {
		response.JSON(w, 503, api.HealthResponse{Status: api.Unavailable})
		return
	}
	response.JSON(w, 200, api.HealthResponse{Status: api.Ok})
}

func (c *Container) Start(ctx context.Context) {
	c.positionService.Start(ctx)
	if c.consumer != nil {
		c.consumer.Start(ctx)
	}
}

func (c *Container) Shutdown(ctx context.Context) error {
	var consumerErr error
	if c.consumer != nil {
		consumerErr = c.consumer.Stop(ctx)
	}
	return errors.Join(
		consumerErr,
		c.positionService.Shutdown(ctx),
	)
}

func (c *Container) ClosePositionStreams() {
	if c.positionHub != nil {
		c.positionHub.Close()
	}
}
