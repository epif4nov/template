package watch

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/epif4nov/template/internal/domain/trip"
)

func subscribe(t *testing.T, hub *Hub, id uuid.UUID) *Subscription {
	t.Helper()

	sub, err := hub.Subscribe(id)
	if err != nil {
		t.Fatal(err)
	}

	return sub
}

func TestMultipleSubscribers(t *testing.T) {
	hub := NewHub(4)
	defer hub.Close()

	id := uuid.New()

	first := subscribe(t, hub, id)
	second := subscribe(t, hub, id)
	other := subscribe(t, hub, uuid.New())

	position := trip.Position{ID: 1}

	hub.Publish(id, position)

	for _, sub := range []*Subscription{first, second} {
		select {
		case got := <-sub.Positions():
			if got.ID != position.ID {
				t.Fatal("incorrect position")
			}
		default:
			t.Fatal("position not delivered")
		}
	}

	select {
	case <-other.Positions():
		t.Fatal("position delivered to another trip")
	default:
	}
}

func TestFinishClosesSubscriptions(t *testing.T) {
	hub := NewHub(4)
	defer hub.Close()

	id := uuid.New()

	first := subscribe(t, hub, id)
	second := subscribe(t, hub, id)

	hub.Finish(id)

	for _, sub := range []*Subscription{first, second} {
		select {
		case <-sub.Done():
			if sub.Err() != nil {
				t.Fatal(sub.Err())
			}
		default:
			t.Fatal("subscription still open")
		}
	}
}

func TestSlowSubscriber(t *testing.T) {
	hub := NewHub(1)
	defer hub.Close()

	id := uuid.New()

	slow := subscribe(t, hub, id)
	fast := subscribe(t, hub, id)

	hub.Publish(id, trip.Position{ID: 1})

	select {
	case <-fast.Positions():
	default:
		t.Fatal("first position missing")
	}

	hub.Publish(id, trip.Position{ID: 2})

	select {
	case <-slow.Done():
		if !errors.Is(slow.Err(), ErrSlowSubscriber) {
			t.Fatal("incorrect slow subscriber error")
		}
	default:
		t.Fatal("slow subscriber was not disconnected")
	}

	select {
	case got := <-fast.Positions():
		if got.ID != 2 {
			t.Fatal("incorrect position")
		}
	default:
		t.Fatal("fast subscriber was blocked")
	}
}

func TestUnsubscribe(t *testing.T) {
	hub := NewHub(4)
	defer hub.Close()

	id := uuid.New()
	sub := subscribe(t, hub, id)

	sub.Close()
	sub.Close()

	select {
	case <-sub.Done():
	default:
		t.Fatal("subscription still open")
	}

	if len(hub.subscribers) != 0 {
		t.Fatal("subscriber was not removed")
	}
}

func TestHubShutdown(t *testing.T) {
	hub := NewHub(4)

	sub := subscribe(t, hub, uuid.New())

	hub.Close()
	hub.Close()

	select {
	case <-sub.Done():
	default:
		t.Fatal("subscription still open")
	}

	if _, err := hub.Subscribe(uuid.New()); !errors.Is(err, ErrHubClosed) {
		t.Fatal("subscription accepted after shutdown")
	}
}
