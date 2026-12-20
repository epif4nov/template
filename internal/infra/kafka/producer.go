package kafka

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/epif4nov/template/internal/domain/trip"
)

type Producer struct {
	client    *kgo.Client
	topic     string
	logger    *slog.Logger
	tracer    trace.Tracer
	duration  metric.Float64Histogram
	published metric.Int64Counter
}

func NewProducer(
	brokers string,
	topic string,
	logger *slog.Logger,
	tp trace.TracerProvider,
	mp metric.MeterProvider,
) (*Producer, error) {
	meter := mp.Meter("tripgo/kafka")

	duration, err := meter.Float64Histogram(
		"messaging.publish.duration",
		metric.WithUnit("s"),
	)
	if err != nil {
		return nil, err
	}

	published, err := meter.Int64Counter(
		"tripgo.events.published",
	)
	if err != nil {
		return nil, err
	}

	client, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(brokers, ",")...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.RecordDeliveryTimeout(2*time.Second),
	)
	if err != nil {
		return nil, err
	}

	return &Producer{
		client:    client,
		topic:     topic,
		logger:    logger,
		tracer:    tp.Tracer("tripgo/kafka"),
		duration:  duration,
		published: published,
	}, nil
}

func (p *Producer) Publish(
	ctx context.Context,
	record *kgo.Record,
) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	ctx, span := p.tracer.Start(
		ctx, "publish",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String(
				"messaging.destination.name",
				record.Topic,
			),
			attribute.String("messaging.system", "kafka"),
		),
	)
	defer span.End()

	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)

	if len(carrier) > 0 {
		record.Headers = slices.DeleteFunc(
			record.Headers,
			func(h kgo.RecordHeader) bool {
				return strings.EqualFold(h.Key, "traceparent") ||
					strings.EqualFold(h.Key, "tracestate")
			},
		)
	}

	for key, value := range carrier {
		record.Headers = append(
			record.Headers,
			kgo.RecordHeader{
				Key:   key,
				Value: []byte(value),
			},
		)
	}

	start := time.Now()

	result := make(chan error, 1)

	p.client.Produce(ctx, record, func(
		_ *kgo.Record,
		err error,
	) {
		result <- err
	})

	var err error

	select {
	case err = <-result:
	case <-ctx.Done():
		err = ctx.Err()
	}

	p.duration.Record(
		ctx, time.Since(start).Seconds(),
		metric.WithAttributes(
			attribute.String(
				"messaging.destination.name",
				record.Topic,
			),
		),
	)

	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, "publish failed")
	}

	return err
}

func (p *Producer) PublishCompleted(
	ctx context.Context,
	value *trip.Trip,
) error {
	record, err := CompletedRecord(
		p.topic, value, time.Now(),
	)

	if err == nil {
		err = p.Publish(ctx, record)
	}

	result := "ok"

	if err != nil {
		result = "error"

		p.logger.ErrorContext(
			ctx,
			"trip completed event publish failed",
			"error", err,
		)
	}

	p.published.Add(ctx, 1, metric.WithAttributes(
		attribute.String("event_type", TripCompleted),
		attribute.String("result", result),
	))

	return err
}

func (p *Producer) Close() {
	p.client.Close()
}
