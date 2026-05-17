package ussd_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"stellarussd/ussd"
)

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

func post(t *testing.T, handler http.HandlerFunc, sessionID, phone, text string) string {
	t.Helper()
	form := url.Values{
		"sessionId":   {sessionID},
		"phoneNumber": {phone},
		"text":        {text},
	}
	req := httptest.NewRequest(http.MethodPost, "/ussd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	handler(rr, req)
	return rr.Body.String()
}

func nilHandler() http.HandlerFunc {
	ussd.EncryptionKey = []byte("test-32-byte-key-padded-to-size!")
	h := ussd.NewHandler(nil, nil, nil, nil)
	return h.HandleUSSD
}

// ─────────────────────────────────────────────────────────────────────────────
// Tests
// ─────────────────────────────────────────────────────────────────────────────

func TestRootMenu(t *testing.T) {
	resp := post(t, nilHandler(), "s1", "+254700000001", "")
	if !strings.HasPrefix(resp, "CON") {
		t.Fatalf("root menu should start with CON, got: %q", resp)
	}
	for _, item := range []string{"Balance", "Send", "Transaction", "Create", "Exit"} {
		if !strings.Contains(resp, item) {
			t.Errorf("root menu missing item %q, response: %q", item, resp)
		}
	}
}

func TestExitOption(t *testing.T) {
	resp := post(t, nilHandler(), "s1", "+254700000001", "0")
	if !strings.HasPrefix(resp, "END") {
		t.Errorf("exit should return END, got: %q", resp)
	}
}

func TestBalancePromptsPIN(t *testing.T) {
	resp := post(t, nilHandler(), "s1", "+254700000001", "1")
	if !strings.HasPrefix(resp, "CON") || !strings.Contains(strings.ToLower(resp), "pin") {
		t.Errorf("balance option should prompt for PIN, got: %q", resp)
	}
}

func TestSendPromptsPIN(t *testing.T) {
	resp := post(t, nilHandler(), "s1", "+254700000001", "2")
	if !strings.HasPrefix(resp, "CON") || !strings.Contains(strings.ToLower(resp), "pin") {
		t.Errorf("send option should prompt for PIN, got: %q", resp)
	}
}

func TestCreateWalletPromptsPIN(t *testing.T) {
	resp := post(t, nilHandler(), "s1", "+254700000001", "4")
	if !strings.HasPrefix(resp, "CON") || !strings.Contains(strings.ToLower(resp), "pin") {
		t.Errorf("create wallet should prompt for PIN, got: %q", resp)
	}
}

func TestCreateWalletPINMismatch(t *testing.T) {
	resp := post(t, nilHandler(), "s1", "+254700000001", "4*1234*9999")
	if !strings.HasPrefix(resp, "END") || !strings.Contains(strings.ToLower(resp), "match") {
		t.Errorf("mismatched PINs should return END with mismatch message, got: %q", resp)
	}
}

func TestCreateWalletNonNumericPIN(t *testing.T) {
	resp := post(t, nilHandler(), "s1", "+254700000001", "4*abcd")
	if !strings.HasPrefix(resp, "END") || !strings.Contains(strings.ToLower(resp), "digit") {
		t.Errorf("non-numeric PIN should be rejected, got: %q", resp)
	}
}

func TestSendInvalidAddressTooShort(t *testing.T) {
	// depth=3, too-short address → caught by ValidateAddress
	resp := post(t, nilHandler(), "s1", "+254700000001", "2*1234*SHORTADDR")
	if !strings.HasPrefix(resp, "END") || !strings.Contains(strings.ToLower(resp), "invalid") {
		t.Errorf("invalid address should return END with invalid message, got: %q", resp)
	}
}

func TestSendInvalidAddressFormat(t *testing.T) {
	// 56 chars but doesn't start with G and fails checksum
	addr := strings.Repeat("X", 56)
	resp := post(t, nilHandler(), "s1", "+254700000001", "2*1234*"+addr)
	if !strings.HasPrefix(resp, "END") {
		t.Errorf("invalid address should return END, got: %q", resp)
	}
}

func TestSendCancelConfirmation(t *testing.T) {
	// A real valid Stellar public key for test (GAAZI4TCR3...) — checksum valid
	dest := "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN"
	text := "2*1234*" + dest + "*10*2"
	resp := post(t, nilHandler(), "s1", "+254700000001", text)
	if !strings.HasPrefix(resp, "END") || !strings.Contains(strings.ToLower(resp), "cancel") {
		t.Errorf("cancel should return END with cancelled message, got: %q", resp)
	}
}

func TestSendExceedsLimit(t *testing.T) {
	dest := "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN"
	text := "2*1234*" + dest + "*99999"
	resp := post(t, nilHandler(), "s1", "+254700000001", text)
	if !strings.HasPrefix(resp, "END") || !strings.Contains(strings.ToLower(resp), "limit") {
		t.Errorf("amount over limit should return END with limit message, got: %q", resp)
	}
}

func TestInvalidTopLevelOption(t *testing.T) {
	resp := post(t, nilHandler(), "s1", "+254700000001", "9")
	if !strings.HasPrefix(resp, "END") {
		t.Errorf("invalid option should return END, got: %q", resp)
	}
}

func TestChangePINPromptsCurrent(t *testing.T) {
	resp := post(t, nilHandler(), "s1", "+254700000001", "5")
	if !strings.HasPrefix(resp, "CON") || !strings.Contains(strings.ToLower(resp), "pin") {
		t.Errorf("change PIN should prompt for current PIN, got: %q", resp)
	}
}
