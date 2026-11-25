package core

import (
	"context"

	"9itchi-job-api/utils"

	"go.uber.org/zap"
)

// Event names exchanged over RabbitMQ (exchange "9itchi.events"). Never rename a published name.
const (
	EventUserRegistered      = "user.registered"
	EventEmailSent           = "email.sent"
	EventEmailFailed         = "email.failed"
	EventEmailOpened         = "email.opened"
	EventJobsMatched         = "jobs.matched"
	EventJobClosingSoon      = "job.closing_soon"
	EventSubscriptionCreated = "subscription.created"
	EventPaymentCompleted    = "payment.completed"
	// EventPreferencesFirstSaved: a student said what they are looking for, for the first time (once per student).
	EventPreferencesFirstSaved = "preferences.first_saved"
)

// Publisher sends domain events. Swap LogPublisher for a RabbitMQ implementation without touching services.
type Publisher interface {
	Publish(ctx context.Context, event string, payload any) error
}

// LogPublisher logs the event name only (never the payload). Used when RABBITMQ_URL is not set.
type LogPublisher struct{}

func (LogPublisher) Publish(_ context.Context, event string, _ any) error {
	utils.Logger.Info("event", zap.String("name", event))
	return nil
}
