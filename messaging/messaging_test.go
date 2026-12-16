package messaging_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ZetaMat-AI/zetakit/messaging"
)

type delivery struct {
	events []string
}

func (d *delivery) Receive(context.Context) (messaging.Delivery, error) { return d, nil }
func (d *delivery) Message() messaging.Message                          { return messaging.Message{ID: "42", Topic: "events"} }
func (d *delivery) Ack(context.Context) error {
	d.events = append(d.events, "ack")
	return nil
}
func (d *delivery) Release() { d.events = append(d.events, "release") }

func TestConsumeOne(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
		want    []string
	}{
		{"success", nil, []string{"handle", "ack", "release"}},
		{"failure", errors.New("handler failed"), []string{"handle", "release"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := new(delivery)
			c, err := messaging.NewConsumer(d, messaging.HandlerFunc(func(ctx context.Context, msg messaging.Message) error {
				if _, ok := ctx.Deadline(); !ok || msg.ID != "42" {
					t.Error("missing deadline or message ID")
				}
				d.events = append(d.events, "handle")
				return tc.failure
			}))
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.ConsumeOne(t.Context())
			if !got || !errors.Is(err, tc.failure) || !slices.Equal(d.events, tc.want) {
				t.Fatalf("ConsumeOne = %v, %v, events %v", got, err, d.events)
			}
		})
	}
}

type claim struct{ published bool }

func (c *claim) Claim(context.Context, string, time.Duration) (messaging.Claim, error) { return c, nil }
func (c *claim) Message() messaging.Message                                            { return messaging.Message{ID: "42", Topic: "events"} }
func (c *claim) MarkPublished(context.Context) error                                   { c.published = true; return nil }

func TestRelayOne(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
	}{
		{"success", nil}, {"failure", errors.New("send failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := new(claim)
			var events []string
			wrap := func(name string) messaging.SenderMiddleware {
				return func(next messaging.Sender) messaging.Sender {
					return messaging.SenderFunc(func(ctx context.Context, msg messaging.Message) error {
						events = append(events, name)
						return next.Send(ctx, msg)
					})
				}
			}
			send := messaging.SenderFunc(func(ctx context.Context, msg messaging.Message) error {
				if _, ok := ctx.Deadline(); !ok || store.published || msg.ID != "42" {
					t.Error("invalid delivery or premature acknowledgement")
				}
				events = append(events, "send")
				return tc.failure
			})
			sender, err := messaging.NewSender(send, messaging.WithSenderMiddleware(wrap("first"), wrap("second")))
			if err != nil {
				t.Fatal(err)
			}
			relay, err := messaging.NewRelay(store, sender, "events")
			if err != nil {
				t.Fatal(err)
			}
			got, err := relay.RelayOne(t.Context())
			if !got || !errors.Is(err, tc.failure) || store.published != (tc.failure == nil) || !slices.Equal(events, []string{"first", "second", "send"}) {
				t.Fatalf("RelayOne = %v, %v, published %v, events %v", got, err, store.published, events)
			}
		})
	}
}
