package config

import (
	"strings"
	"testing"
)

func TestConfigureSMTPListeners(t *testing.T) {
	origSMTP, origSMTPS := SMTP, SMTPS
	origTLS, origStartTLS := SMTPRequireTLS, SMTPRequireSTARTTLS
	t.Cleanup(func() {
		SMTP, SMTPS = origSMTP, origSMTPS
		SMTPRequireTLS, SMTPRequireSTARTTLS = origTLS, origStartTLS
	})

	plain := SMTPListener{Listen: ":1025"}
	start := SMTPListener{Listen: ":1025", TLSCert: "sans:smtp.test", TLSKey: "sans:smtp.test"}
	implicit := SMTPListener{Listen: ":1465", TLSCert: "sans:smtps.test", TLSKey: "sans:smtps.test"}
	inherited := SMTPListener{Listen: ":1465", TLSCert: start.TLSCert, TLSKey: start.TLSKey}
	for _, tc := range []struct {
		name                    string
		smtp, smtps             SMTPListener
		legacy, requireStartTLS bool
		wantSMTP, wantSMTPS     SMTPListener
		wantErr                 string
	}{
		{name: "no listeners", wantErr: "at least one of --smtp or --smtps"},
		{name: "SMTP alone", smtp: start, wantSMTP: start},
		{name: "SMTPS alone", smtps: implicit, wantSMTPS: implicit},
		{name: "no reverse inheritance", smtp: plain, smtps: implicit, wantSMTP: plain, wantSMTPS: implicit},
		{name: "reuse", smtp: start, smtps: SMTPListener{Listen: ":1465"}, wantSMTP: start, wantSMTPS: inherited},
		{name: "reuse without SMTP", smtp: SMTPListener{TLSCert: start.TLSCert, TLSKey: start.TLSKey}, smtps: SMTPListener{Listen: ":1465"}, wantSMTPS: inherited},
		{name: "different pairs", smtp: start, smtps: implicit, requireStartTLS: true, wantSMTP: start, wantSMTPS: implicit},
		{name: "same fixed port", smtp: start, smtps: start, wantErr: "different bind addresses"},
		{name: "legacy", smtp: start, legacy: true, wantSMTPS: start},
		{name: "legacy conflict", smtp: start, legacy: true, smtps: implicit, wantErr: "--smtp-require-tls"},
		{name: "invalid SMTPS port", smtps: SMTPListener{Listen: ":65536"}, wantErr: "--smtps must be"},
		{name: "partial SMTPS pair", smtp: start, smtps: SMTPListener{Listen: ":1465", TLSCert: implicit.TLSCert}, wantErr: "--smtps-tls-key"},
		{name: "missing SMTPS pair", smtps: SMTPListener{Listen: ":465"}, wantErr: "--smtps requires a TLS certificate and key"},
		{name: "missing STARTTLS pair", smtp: plain, smtps: implicit, requireStartTLS: true, wantErr: "STARTTLS cannot be required"},
		{name: "missing SMTP listener", smtps: implicit, requireStartTLS: true, wantErr: "requires an SMTP listener"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SMTP, SMTPS = tc.smtp, tc.smtps
			SMTPRequireTLS, SMTPRequireSTARTTLS = tc.legacy, tc.requireStartTLS
			err := configureSMTPListeners()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v, want error containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if SMTP != tc.wantSMTP || SMTPS != tc.wantSMTPS || SMTPRequireTLS {
				t.Fatalf("got SMTP %+v, SMTPS %+v, legacy %v", SMTP, SMTPS, SMTPRequireTLS)
			}
		})
	}
}
