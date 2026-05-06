// Package notify provides SMS notification via Africa's Talking gateway.
package notify

import (
	"fmt"
	"log/slog"

	"stellarussd/metrics"

	africastalking "github.com/AfricasTalkingLtd/africastalking-go/sms"
)

// Sender delivers SMS messages through Africa's Talking.
type Sender struct {
	sms      africastalking.Service
	from     string // short code or alphanumeric sender ID
	disabled bool   // true if no API key configured
}

// NewSender creates an SMS sender.
// If apiKey is empty, the sender silently no-ops (sandbox-safe).
func NewSender(username, apiKey, from string) *Sender {
	if apiKey == "" || username == "" {
		slog.Warn("[notify] Africa's Talking credentials not set — SMS disabled")
		return &Sender{disabled: true}
	}

	svc := africastalking.NewService(username, apiKey, "production")
	return &Sender{sms: svc, from: from}
}

// Send delivers a message to `phone` (E.164 format, e.g. "+254700000001").
func (s *Sender) Send(phone, message string) error {
	if s.disabled {
		slog.Debug("[notify] SMS suppressed (no credentials)", "phone", phone, "msg", message)
		return nil
	}

	response, err := s.sms.Send(s.from, phone, message)
	if err != nil {
		return fmt.Errorf("sms send: %w", err)
	}

	for _, r := range response.SMS.Recipients {
		if r.Status != "Success" {
			slog.Warn("[notify] SMS delivery failed", "phone", r.Number, "status", r.Status)
		} else {
			slog.Info("[notify] SMS sent", "phone", r.Number, "msgID", r.MessageID)
			metrics.M.SMSSent.Add(1)
		}
	}
	return nil
}

// NotifyIncoming sends an SMS alert for an incoming XLM payment.
func (s *Sender) NotifyIncoming(phone string, amount float64, from string) {
	msg := fmt.Sprintf(
		"StellarUSSD: You received %.4f XLM from %s... Dial *123# to check your balance.",
		amount, from[:12],
	)
	if err := s.Send(phone, msg); err != nil {
		slog.Error("[notify] Failed to send incoming payment SMS", "phone", phone, "err", err)
	}
}
