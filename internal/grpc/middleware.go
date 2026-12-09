package grpcmiddleware

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func New(
	logger *slog.Logger,
	tp trace.TracerProvider,
	mp metric.MeterProvider,
) ([]grpc.UnaryServerInterceptor, error) {
	tracer := tp.Tracer("tripgo/grpc")
	duration, err := mp.Meter("tripgo/grpc").
		Float64Histogram("rpc.server.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}

	tracing := func(ctx context.Context, req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		carrier := propagation.MapCarrier{}
		for key, values := range md {
			if len(values) > 0 {
				carrier[key] = values[0]
			}
		}

		ctx = propagation.TraceContext{}.Extract(ctx, carrier)
		ctx, span := tracer.Start(ctx, info.FullMethod,
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(
				attribute.String("rpc.system", "grpc"),
				attribute.String("rpc.method", info.FullMethod),
			))
		defer span.End()

		result, err := handler(ctx, req)
		span.SetAttributes(attribute.Int(
			"rpc.grpc.status_code", int(status.Code(err)),
		))
		if err != nil {
			span.SetStatus(otelcodes.Error, status.Code(err).String())
		}
		return result, err
	}

	logging := func(ctx context.Context, req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		start := time.Now()
		result, err := handler(ctx, req)

		logger.InfoContext(ctx, "gRPC request",
			"method", info.FullMethod,
			"code", status.Code(err).String(),
			"duration", time.Since(start),
		)
		return result, err
	}

	metrics := func(ctx context.Context, req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		start := time.Now()
		result, err := handler(ctx, req)

		duration.Record(ctx, time.Since(start).Seconds(),
			metric.WithAttributes(
				attribute.String("rpc.method", info.FullMethod),
				attribute.Int("rpc.grpc.status_code",
					int(status.Code(err))),
			))
		return result, err
	}

	recovery := func(ctx context.Context, req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (result any, err error) {
		defer func() {
			if p := recover(); p != nil {
				logger.ErrorContext(ctx, "gRPC panic recovered",
					"method", info.FullMethod,
					"panic", p,
					"stack", string(debug.Stack()),
				)
				result = nil
				err = status.Error(codes.Internal,
					"internal server error")
			}
		}()
		return handler(ctx, req)
	}

	return []grpc.UnaryServerInterceptor{
		tracing, logging, metrics, recovery,
	}, nil
}
