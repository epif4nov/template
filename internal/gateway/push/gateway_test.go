package push

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/epif4nov/template/internal/generated/push/v1"
)

type stubServer struct {
	pb.UnimplementedPushServiceServer

	handle func(context.Context, *pb.SendPushRequest) (
		*pb.SendPushResponse, error)
}

func (s *stubServer) SendPush(
	ctx context.Context,
	req *pb.SendPushRequest,
) (*pb.SendPushResponse, error) {
	return s.handle(ctx, req)
}

func testGateway(
	t *testing.T,
	handler func(context.Context, *pb.SendPushRequest) (
		*pb.SendPushResponse, error),
) *Gateway {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	server := grpc.NewServer()

	pb.RegisterPushServiceServer(server,
		&stubServer{handle: handler})

	go func() {
		_ = server.Serve(listener)
	}()

	t.Cleanup(server.Stop)

	gateway, err := New(
		listener.Addr().String(),
		time.Second,
		slog.Default(),
		tracenoop.NewTracerProvider(),
		noop.NewMeterProvider(),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(gateway.Close)

	return gateway
}

func TestRequestPosition(t *testing.T) {
	received := make(chan *pb.SendPushRequest, 1)

	gateway := testGateway(t, func(
		_ context.Context,
		req *pb.SendPushRequest,
	) (*pb.SendPushResponse, error) {
		received <- req
		return &pb.SendPushResponse{
			MessageId: uuid.NewString(),
		}, nil
	})

	driverID := uuid.New()
	tripID := uuid.New()

	err := gateway.RequestPosition(
		context.Background(), driverID, tripID,
	)
	if err != nil {
		t.Fatal(err)
	}

	req := <-received

	if _, err := uuid.Parse(req.GetRequestId()); err != nil {
		t.Fatal("invalid request ID")
	}

	if req.GetRecipientId() != driverID.String() {
		t.Fatal("incorrect recipient")
	}

	if req.GetKind() != pb.PushKind_PUSH_KIND_REQUEST_POSITION {
		t.Fatal("incorrect push kind")
	}

	if req.GetData()["trip_id"] != tripID.String() {
		t.Fatal("incorrect trip ID")
	}
}

func TestPushGRPCErrors(t *testing.T) {
	for _, code := range []codes.Code{
		codes.Unavailable,
		codes.DeadlineExceeded,
		codes.ResourceExhausted,
	} {
		t.Run(code.String(), func(t *testing.T) {
			gateway := testGateway(t, func(
				_ context.Context,
				_ *pb.SendPushRequest,
			) (*pb.SendPushResponse, error) {
				return nil, status.Error(code, "test error")
			})

			err := gateway.RequestPosition(
				context.Background(),
				uuid.New(), uuid.New(),
			)

			if status.Code(err) != code {
				t.Fatalf("got %v, want %v", err, code)
			}
		})
	}
}

func TestPushDeadline(t *testing.T) {
	gateway := testGateway(t, func(
		ctx context.Context,
		_ *pb.SendPushRequest,
	) (*pb.SendPushResponse, error) {
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	})

	ctx, cancel := context.WithTimeout(
		context.Background(), 100*time.Millisecond,
	)
	defer cancel()

	err := gateway.RequestPosition(
		ctx, uuid.New(), uuid.New(),
	)

	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}
