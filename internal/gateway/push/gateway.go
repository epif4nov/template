package push

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "github.com/epif4nov/template/internal/generated/push/v1"
)

type Gateway struct {
	conn     *grpc.ClientConn
	client   pb.PushServiceClient
	timeout  time.Duration
	logger   *slog.Logger
	tracer   trace.Tracer
	duration metric.Float64Histogram
}

func New(
	address string,
	timeout time.Duration,
	logger *slog.Logger,
	tp trace.TracerProvider,
	mp metric.MeterProvider,
) (*Gateway, error) {
	if strings.TrimSpace(address) == "" {
		return nil, fmt.Errorf("push grpc address is required")
	}

	if timeout <= 0 {
		return nil, fmt.Errorf("push timeout must be positive")
	}

	duration, err := mp.Meter("tripgo/grpc").
		Float64Histogram("rpc.client.duration",
			metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}

	conn, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(
			insecure.NewCredentials(),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create push grpc client: %w", err)
	}

	return &Gateway{
		conn:     conn,
		client:   pb.NewPushServiceClient(conn),
		timeout:  timeout,
		logger:   logger,
		tracer:   tp.Tracer("tripgo/push"),
		duration: duration,
	}, nil
}

func (g *Gateway) RequestPosition(
	ctx context.Context,
	driverID uuid.UUID,
	tripID uuid.UUID,
) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	method := pb.PushService_SendPush_FullMethodName

	ctx, span := g.tracer.Start(ctx, method,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("rpc.system", "grpc"),
			attribute.String("rpc.method", method),
		))
	defer span.End()

	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)

	md, _ := metadata.FromOutgoingContext(ctx)
	md = md.Copy()
	for key, value := range carrier {
		md.Set(key, value)
	}
	ctx = metadata.NewOutgoingContext(ctx, md)

	start := time.Now()

	_, err := g.client.SendPush(ctx, &pb.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pb.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data: map[string]string{
			"trip_id": tripID.String(),
		},
	})

	code := status.Code(err)
	elapsed := time.Since(start)

	attrs := []attribute.KeyValue{
		attribute.String("rpc.method", method),
		attribute.Int("rpc.grpc.status_code", int(code)),
	}

	g.duration.Record(ctx, elapsed.Seconds(),
		metric.WithAttributes(attrs...))

	span.SetAttributes(attrs...)

	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, code.String())

		g.logger.WarnContext(ctx, "push grpc request failed",
			"code", code.String(),
			"duration", elapsed,
			"error", err,
		)

		return err
	}

	return nil
}

func (g *Gateway) Close() {
	_ = g.conn.Close()
}
