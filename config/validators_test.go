package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/axllent/mailpit/internal/smtpd/chaos"
)

func TestParseMaxAge(t *testing.T) {
	tests := []struct {
		value     string
		wantHours int
		wantErr   string
	}{
		{"", 0, ""},
		{"24h", 24, ""},
		{"7d", 168, ""},
		{"0d", 0, ""},
		{"abc", 0, "must be either"},
		{"7w", 0, "must be either"},

		// largest values that fit in a time.Duration (controls for the cases below)
		{"99999d", 2399976, ""},
		{"2562047h", 2562047, ""},
		{"106751d", 2562024, ""},

		// one past the limit, and values that previously overflowed in the prune job
		// and deleted every message (or wrapped negative and disabled pruning)
		{"2562048h", 0, "too large"},
		{"106752d", 0, "too large"},
		{"999999d", 0, "too large"},
		{"9999999h", 0, "too large"},
		{"384307168202282326d", 0, "too large"},
		{"99999999999999999999h", 0, "too large"},
	}

	for _, tc := range tests {
		t.Run(tc.value, func(t *testing.T) {
			origAge, origHours := MaxAge, MaxAgeInHours
			t.Cleanup(func() { MaxAge, MaxAgeInHours = origAge, origHours })

			MaxAge, MaxAgeInHours = tc.value, 0

			err := parseMaxAge()

			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want error containing %q", err, tc.wantErr)
			}
			if MaxAgeInHours != tc.wantHours {
				t.Errorf("MaxAgeInHours = %d, want %d", MaxAgeInHours, tc.wantHours)
			}
		})
	}
}

func TestValidateRelayAndForwardConfig(t *testing.T) {
	tests := []struct {
		name           string
		port           int
		returnPath     string
		wantReturnPath string
		wantErr        string
	}{
		{"defaults", 0, "", "", ""},
		{"lowest port", 1, "", "", ""},
		{"highest port", 65535, "", "", ""},
		{"port too high", 65536, "", "", "port must be between"},
		{"negative port", -25, "", "", "port must be between"},
		{"plain return-path", 25, "bounce@example.com", "bounce@example.com", ""},
		{"bracketed return-path", 25, "<bounce@example.com>", "bounce@example.com", ""},
		{"named return-path", 25, "Bounce <bounce@example.com>", "bounce@example.com", ""},
		// the quotes are kept, as the address is sent as it is in MAIL FROM (it used to be "a b@example.com")
		{"quoted return-path", 25, `"a b"@example.com`, `"a b"@example.com`, ""},
		{"bracketed quoted return-path", 25, `<"a b"@example.com>`, `"a b"@example.com`, ""},
		{"return-path with line break", 25, "bounce@example.com\r\nX-Injected: 1", "", "return-path is not a valid"},
		{"return-path not an address", 25, "bounce", "", "return-path is not a valid"},
	}

	origRelay, origForward, origRelease := SMTPRelayConfig, SMTPForwardConfig, ReleaseEnabled
	t.Cleanup(func() {
		SMTPRelayConfig, SMTPForwardConfig, ReleaseEnabled = origRelay, origForward, origRelease
	})

	for _, tc := range tests {
		t.Run("relay "+tc.name, func(t *testing.T) {
			SMTPRelayConfig = SMTPRelayConfigStruct{Host: "localhost", Port: tc.port, ReturnPath: tc.returnPath}
			checkValidateResult(t, validateRelayConfig(), tc.wantErr, SMTPRelayConfig.ReturnPath, tc.wantReturnPath)
		})
		t.Run("forward "+tc.name, func(t *testing.T) {
			SMTPForwardConfig = SMTPForwardConfigStruct{Host: "localhost", Port: tc.port, ReturnPath: tc.returnPath, To: "to@example.com"}
			checkValidateResult(t, validateForwardConfig(), tc.wantErr, SMTPForwardConfig.ReturnPath, tc.wantReturnPath)
		})
	}
}

func checkValidateResult(t *testing.T, err error, wantErr, returnPath, wantReturnPath string) {
	t.Helper()
	if wantErr == "" {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if returnPath != wantReturnPath {
			t.Errorf("ReturnPath = %q, want %q", returnPath, wantReturnPath)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("error = %v, want error containing %q", err, wantErr)
	}
}

func TestParseRelayAndForwardConfig(t *testing.T) {
	const common = "# a comment\nhost: localhost\nport: 25\nstarttls: false\ntls: false\nallow-insecure: false\nauth: plain\n" +
		"username: user\npassword: pass\nsecret: secret\nreturn-path: a@example.com\noverride-from: b@example.com\n" +
		"subject-prefix: '[TEST]'\nforward-smtp-errors: true\n"

	tests := []struct {
		name    string
		parse   func(string) error
		yaml    string
		wantErr string // the whole message
	}{
		{"relay all keys", parseRelayConfig, common + "allowed-recipients: a\nblocked-recipients: b\npreserve-message-ids: true\n", ""},
		{"relay unknown key", parseRelayConfig, "host: localhost\nallowed-recipient: a\n", "[relay] [2:1] unknown key"},
		{"relay password read as a key", parseRelayConfig, "{host: localhost, password: hunter,2secret}\n", "[relay] [1:36] unknown key"},
		{"relay compiled allowlist", parseRelayConfig, "host: localhost\nallowedrecipientsregexp: '.*'\n", "[relay] [2:1] unknown key"},
		{"relay compiled blocklist", parseRelayConfig, "host: localhost\nblockedrecipientsregexp: '.*'\n", "[relay] [2:1] unknown key"},
		{"relay removed key", parseRelayConfig, "host: localhost\nrecipient-allowlist: a\n", "[relay] 'recipient-allowlist' is no longer supported, use 'allowed-recipients' instead"},
		{"relay duplicate key", parseRelayConfig, "host: localhost\nhost: localhost\n", `[relay] [2:1] invalid YAML`},
		{"relay wrong type", parseRelayConfig, "password: pass\nport: abc\n", "[relay] [2:7] cannot unmarshal string into Go struct field SMTPRelayConfigStruct.Port of type int"},
		{"relay password read as an alias", parseRelayConfig, "host: localhost\npassword: *pass\n", "[relay] [2:12] invalid YAML"},
		{"relay error without a position", parseRelayConfig, "password: {<<: *pass}\n", "[relay] invalid YAML"},
		{"relay only comments", parseRelayConfig, "# host: localhost\n", "[relay] host not set"},
		{"forward all keys", parseForwardConfig, common + "to: c@example.com\n", ""},
		{"forward unknown key", parseForwardConfig, "host: localhost\nretrun-path: a@example.com\n", "[forward] [2:1] unknown key"},
		{"forward password read as a key", parseForwardConfig, "{host: localhost, password: hunter,2secret}\n", "[forward] [1:36] unknown key"},
		{"forward duplicate key", parseForwardConfig, "host: localhost\nhost: localhost\n", `[forward] [2:1] invalid YAML`},
		{"forward only comments", parseForwardConfig, "# host: localhost\n", "[forward] host not set"},
	}

	origRelay, origForward := SMTPRelayConfig, SMTPForwardConfig
	t.Cleanup(func() {
		SMTPRelayConfig, SMTPForwardConfig = origRelay, origForward
	})

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			SMTPRelayConfig, SMTPForwardConfig = SMTPRelayConfigStruct{}, SMTPForwardConfigStruct{}
			file := filepath.Join(t.TempDir(), "config.yml")
			if err := os.WriteFile(file, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}

			got := ""
			if err := tc.parse(file); err != nil {
				got = err.Error()
			}
			if got != tc.wantErr {
				t.Errorf("error = %q, want %q", got, tc.wantErr)
			}
		})
	}
}

func TestParseChaosTriggers(t *testing.T) {
	origTriggers, origEnabled := ChaosTriggers, chaos.Enabled
	t.Cleanup(func() { ChaosTriggers, chaos.Enabled = origTriggers, origEnabled })

	tests := []struct {
		value   string
		wantErr string
	}{
		// probability 0 so the control does not leave an active trigger behind
		{"sender:451:0", ""},
		{"Sender:451:0,Recipients:451:0", ""},
		{"sender:451:0.5", "invalid argument"},
		{"sender:45:0", "invalid argument"},
		{"sender:451:101", "probability must be between"},
		{"unknown:451:0", "unknown key"},
	}

	for _, tc := range tests {
		t.Run(tc.value, func(t *testing.T) {
			ChaosTriggers = tc.value
			err := parseChaosTriggers()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestIsValidURL(t *testing.T) {
	tests := map[string]bool{
		"http://example.com/hook":  true,
		"https://example.com/hook": true,
		"HTTPS://example.com/hook": true,
		"httpfoo://example.com":    false,
		"https2://example.com":     false,
		"ftp://example.com":        false,
		"/relative/path":           false,
		"":                         false,
	}

	for in, want := range tests {
		if got := isValidURL(in); got != want {
			t.Errorf("isValidURL(%q) = %v, want %v", in, got, want)
		}
	}
}
