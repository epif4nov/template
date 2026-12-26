package tripgrpc

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/goleak"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
	"github.com/epif4nov/template/internal/grpc/trip/watch"
	saveuc "github.com/epif4nov/template/internal/usecase/trip/positions/save"
)

type watchSaveFunc func(
	context.Context, saveuc.Input,
) (*saveuc.Position, error)

func (f watchSaveFunc) Execute(
	ctx context.Context, input saveuc.Input,
) (*saveuc.Position, error) {
	return f(ctx, input)
}

type watchFinishFunc func(
	context.Context, uuid.UUID,
) (*trip.Trip, error)

func (f watchFinishFunc) Execute(
	ctx context.Context, id uuid.UUID,
) (*trip.Trip, error) {
	return f(ctx, id)
}

func newWatchFixture(
	t *testing.T,
	buffer int,
	opts ...grpc.ServerOption,
) (*watch.Hub, pb.TripServiceClient, *grpc.Server, uuid.UUID) {
	t.Helper()

	baseline := goleak.IgnoreCurrent()
	t.Cleanup(func() {
		goleak.VerifyNone(t, baseline)
	})

	hub := watch.NewHub(buffer)

	now := time.Now().UTC()

	value, err := trip.New(
		uuid.New(), uuid.New(),
		trip.Coordinates{Latitude: 56, Longitude: 60},
		trip.Coordinates{Latitude: 57, Longitude: 61},
		1450, now,
	)
	if err != nil {
		t.Fatal(err)
	}

	completed := *value
	if err := completed.Finish(now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	var finished atomic.Bool
	var sequence atomic.Int64

	get := func(_ context.Context, id uuid.UUID) (*trip.Trip, error) {
		if id != value.ID() {
			return nil, trip.ErrTripNotFound
		}
		if finished.Load() {
			return &completed, nil
		}
		return value, nil
	}

	save := watch.Save{
		Hub: hub,
		Next: watchSaveFunc(func(
			_ context.Context, input saveuc.Input,
		) (*saveuc.Position, error) {
			return &saveuc.Position{
				ID:         sequence.Add(1),
				TripID:     input.TripID,
				Latitude:   input.Latitude,
				Longitude:  input.Longitude,
				RecordedAt: input.RecordedAt,
			}, nil
		}),
	}

	finish := watch.Finish{
		Hub: hub,
		Next: watchFinishFunc(func(
			_ context.Context, id uuid.UUID,
		) (*trip.Trip, error) {
			if id != value.ID() {
				return nil, trip.ErrTripNotFound
			}
			finished.Store(true)
			return &completed, nil
		}),
	}

	server := grpc.NewServer(opts...)

	pb.RegisterTripServiceServer(server, New(
		hub,
		slog.Default(),
		nil,
		get,
		finish.Execute,
		save.Execute,
		nil,
	))

	listener := bufconn.Listen(1024 * 1024)

	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = server.Serve(listener)
	}()

	t.Cleanup(func() {
		hub.Close()
		server.Stop()
		_ = listener.Close()
		<-serveDone
	})

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(
			ctx context.Context, _ string,
		) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = conn.Close()
	})

	return hub, pb.NewTripServiceClient(conn), server, value.ID()
}

func openWatch(
	t *testing.T,
	ctx context.Context,
	client pb.TripServiceClient,
	id uuid.UUID,
) pb.TripService_WatchTripPositionsClient {
	t.Helper()

	stream, err := client.WatchTripPositions(
		ctx,
		&pb.WatchTripPositionsRequest{
			TripId: id.String(),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	headers, err := stream.Header()
	if err != nil {
		t.Fatal(err)
	}

	if len(headers.Get("watch-ready")) == 0 {
		t.Fatal("subscription not ready")
	}

	return stream
}

func expectWatchEOF(
	t *testing.T,
	stream pb.TripService_WatchTripPositionsClient,
) {
	t.Helper()

	if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected EOF, got %v", err)
	}
}

func TestWatchTripPositionsLifecycle(t *testing.T) {
	_, client, _, id := newWatchFixture(t, 4)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	first := openWatch(t, ctx, client, id)
	second := openWatch(t, ctx, client, id)

	position, err := client.AddPosition(
		ctx,
		&pb.AddPositionRequest{
			TripId: id.String(),
			Coordinates: &pb.Coordinates{
				Latitude:  56.5,
				Longitude: 60.5,
			},
			RecordedAt: timestamppb.Now(),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, stream := range []pb.TripService_WatchTripPositionsClient{
		first, second,
	} {
		got, err := stream.Recv()
		if err != nil {
			t.Fatal(err)
		}

		if got.GetId() != position.GetId() ||
			got.GetTripId() != id.String() ||
			got.GetCoordinates().GetLatitude() != 56.5 {
			t.Fatalf("incorrect position: %v", got)
		}
	}

	_, err = client.FinishTrip(
		ctx,
		&pb.FinishTripRequest{TripId: id.String()},
	)
	if err != nil {
		t.Fatal(err)
	}

	expectWatchEOF(t, first)
	expectWatchEOF(t, second)

	stream, err := client.WatchTripPositions(
		ctx,
		&pb.WatchTripPositionsRequest{TripId: id.String()},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = stream.Recv()
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition, got %v", err)
	}
}

func TestWatchTripPositionsCancellation(t *testing.T) {
	hub, client, _, id := newWatchFixture(t, 4)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	clientCtx, disconnect := context.WithCancel(ctx)
	defer disconnect()

	first := openWatch(t, clientCtx, client, id)
	second := openWatch(t, ctx, client, id)

	disconnect()

	if _, err := first.Recv(); status.Code(err) != codes.Canceled {
		t.Fatalf("expected Canceled, got %v", err)
	}

	hub.Publish(id, trip.Position{
		ID:     1,
		TripID: id,
	})

	got, err := second.Recv()
	if err != nil || got.GetId() != 1 {
		t.Fatalf("other subscriber affected: %v, %v", got, err)
	}
}

func TestWatchTripPositionsShutdown(t *testing.T) {
	hub, client, server, id := newWatchFixture(t, 4)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	stream := openWatch(t, ctx, client, id)

	hub.Close()

	done := make(chan struct{})
	go func() {
		server.GracefulStop()
		close(done)
	}()

	expectWatchEOF(t, stream)

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("GracefulStop blocked by stream")
	}
}

type blockedWatchStream struct {
	grpc.ServerStream
	entered  chan struct{}
	released chan struct{}
}

func (s *blockedWatchStream) SendMsg(_ any) error {
	close(s.entered)

	<-s.Context().Done()

	close(s.released)

	return status.FromContextError(s.Context().Err()).Err()
}

func TestWatchTripPositionsSlowSubscriber(t *testing.T) {
	entered := make(chan struct{})
	released := make(chan struct{})

	interceptor := func(
		srv any,
		stream grpc.ServerStream,
		_ *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) error {
		md, _ := metadata.FromIncomingContext(stream.Context())

		if len(md.Get("slow-client")) > 0 {
			return handler(srv, &blockedWatchStream{
				ServerStream: stream,
				entered:      entered,
				released:     released,
			})
		}

		return handler(srv, stream)
	}

	hub, client, _, id := newWatchFixture(
		t, 1, grpc.StreamInterceptor(interceptor),
	)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	slowCtx := metadata.AppendToOutgoingContext(
		ctx, "slow-client", "true",
	)

	slow := openWatch(t, slowCtx, client, id)
	fast := openWatch(t, ctx, client, id)

	hub.Publish(id, trip.Position{
		ID:     1,
		TripID: id,
	})

	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("slow send did not start")
	}

	if _, err := fast.Recv(); err != nil {
		t.Fatal(err)
	}

	for _, number := range []int64{2, 3} {
		hub.Publish(id, trip.Position{
			ID:     number,
			TripID: id,
		})

		got, err := fast.Recv()
		if err != nil || got.GetId() != number {
			t.Fatalf("fast subscriber blocked: %v, %v", got, err)
		}
	}

	_, err := slow.Recv()
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected ResourceExhausted, got %v", err)
	}

	select {
	case <-released:
	case <-ctx.Done():
		t.Fatal("blocked sender goroutine did not exit")
	}
}
