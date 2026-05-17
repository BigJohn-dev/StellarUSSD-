// Package notify provides SMS notification via Africa's Talking gateway.
package notify

import (
	"fmt"
	"log/slog"
	"time"

	"stellarussd/metrics"

	africastalking "github.com/AfricasTalkingLtd/africastalking-go/sms"
)

const (
	maxSendRetries = 3
	retryDelay     = 2 * time.Second
)

// Sender delivers SMS messages through Africa's Talking.
type Sender struct {
	sms      africastalking.Service
	from     string
	disabled bool
}

// NewSender creates an SMS sender.
// If credentials are missing, the sender silently no-ops (safe for local dev).
func NewSender(username, apiKey, from string) *Sender {
	if apiKey == "" || username == "" {
		slog.Warn("[notify] Africa's Talking credentials not set — SMS disabled")
		return &Sender{disabled: true}
	}
	svc := africastalking.NewService(username, apiKey, "production")
	return &Sender{sms: svc, from: from}
}

// Send delivers a message to phone (E.164 format, e.g. "+254700000001").
// It retries up to maxSendRetries times on transient errors.
func (s *Sender) Send(phone, message string) error {
	if s.disabled {
		slog.Debug("[notify] SMS suppressed (no credentials)", "phone", phone)
		return nil
	}

	var lastErr error
	for attempt := 0; attempt < maxSendRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(retryDelay)
		}

		resp, err := s.sms.Send(s.from, phone, message)
		if err != nil {
			lastErr = fmt.Errorf("sms send (attempt %d): %w", attempt+1, err)
			slog.Warn("[notify] SMS send error, retrying", "phone", phone, "attempt", attempt+1, "err", err)
			continue
		}

		allOK := true
		for _, r := range resp.SMS.Recipients {
			if r.Status != "Success" {
				slog.Warn("[notify] SMS delivery failed", "phone", r.Number, "status", r.Status)
				allOK = false
			} else {
				slog.Info("[notify] SMS sent", "phone", r.Number, "msgID", r.MessageID)
				metrics.M.SMSSent.Add(1)
			}
		}

		if allOK {
			return nil
		}
		lastErr = fmt.Errorf("SMS delivery failed for %s", phone)
	}

	return lastErr
}

// NotifyIncoming sends an SMS alert for an incoming XLM payment.
func (s *Sender) NotifyIncoming(phone string, amount float64, from string) {
	fromDisplay := safePrefix(from, 12)
	msg := fmt.Sprintf(
		"StellarUSSD: You received %.4f XLM from %s... Dial *123# to check your balance.",
		amount, fromDisplay,
	)
	if err := s.Send(phone, msg); err != nil {
		slog.Error("[notify] Failed to send incoming payment SMS", "phone", phone, "err", err)
	}
}

// NotifySent sends an SMS confirmation for an outgoing XLM payment.
func (s *Sender) NotifySent(phone string, amount float64, destination, txHash string) {
	msg := fmt.Sprintf(
		"StellarUSSD: Sent %.4f XLM to %s. Tx: %s",
		amount, safePrefix(destination, 16), safePrefix(txHash, 16),
	)
	if err := s.Send(phone, msg); err != nil {
		slog.Error("[notify] Failed to send payment confirmation SMS", "phone", phone, "err", err)
	}
}

func safePrefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
