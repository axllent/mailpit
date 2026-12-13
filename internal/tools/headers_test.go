package tools

import (
	"bytes"
	"errors"
	"mime"
	"net/mail"
	"strings"
	"testing"
)

const overlongPad = 70 * 1024

func buildMessage(headers ...string) []byte {
	return []byte(strings.Join(headers, "\r\n") + "\r\n\r\nbody\r\n")
}

// TestOverrideFromHeader_OverlongPrecedingHeader guards the fix for the
// scanner-truncation bypass: a header line longer than bufio.Scanner's default
// 64 KiB token size before From used to make OverrideFromHeader silently return
// the original message with a nil error, leaving the attacker-controlled From
// in place for relay.
func TestOverrideFromHeader_OverlongPrecedingHeader(t *testing.T) {
	msg := buildMessage(
		"X-Pad: "+strings.Repeat("A", overlongPad),
		"From: Attacker <attacker@example.test>",
		"To: victim@example.test",
	)

	out, err := OverrideFromHeader(msg, "safe@example.test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bytes.Contains(out, []byte("attacker@example.test")) && !bytes.Contains(out, []byte("X-Original-From: attacker@example.test")) {
		t.Fatalf("attacker From leaked into output without being demoted to X-Original-From")
	}
	if !bytes.Contains(out, []byte("From: safe@example.test")) && !bytes.Contains(out, []byte("From: \"Attacker\" <safe@example.test>")) {
		t.Fatalf("From header was not rewritten to configured address")
	}
	if !bytes.Contains(out, []byte("X-Original-From: attacker@example.test")) {
		t.Fatalf("X-Original-From audit header was not inserted")
	}
}

func TestOverrideFromHeader_ShortControl(t *testing.T) {
	msg := buildMessage(
		"X-Pad: short",
		"From: Attacker <attacker@example.test>",
		"To: victim@example.test",
	)

	out, err := OverrideFromHeader(msg, "safe@example.test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Contains(out, []byte("safe@example.test")) {
		t.Fatalf("From was not rewritten in short-header baseline")
	}
	if !bytes.Contains(out, []byte("X-Original-From: attacker@example.test")) {
		t.Fatalf("X-Original-From was not inserted in short-header baseline")
	}
}

func TestOverrideFromHeader_OverlongFromLine(t *testing.T) {
	// The From line itself is oversized (long display name).
	name := strings.Repeat("A", overlongPad)
	msg := buildMessage(
		"From: \""+name+"\" <attacker@example.test>",
		"To: victim@example.test",
	)

	out, err := OverrideFromHeader(msg, "safe@example.test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Contains(out, []byte("safe@example.test")) {
		t.Fatalf("From was not rewritten when From line itself is oversized")
	}
}

func TestOverrideFromHeader_NoFromHeader(t *testing.T) {
	msg := buildMessage(
		"To: victim@example.test",
		"Subject: hi",
	)

	out, err := OverrideFromHeader(msg, "safe@example.test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.HasPrefix(out, []byte("From: safe@example.test\r\n")) {
		t.Fatalf("From header was not prepended when missing")
	}
}

func TestSetMessageHeader_OverlongPrecedingHeader(t *testing.T) {
	msg := buildMessage(
		"X-Pad: "+strings.Repeat("A", overlongPad),
		"Return-Path: <original@example.test>",
		"From: someone@example.test",
	)

	out, err := SetMessageHeader(msg, "Return-Path", "<envelope@example.test>")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Contains(out, []byte("Return-Path: <envelope@example.test>")) {
		t.Fatalf("Return-Path was not updated")
	}
	if bytes.Contains(out, []byte("Return-Path: <original@example.test>")) {
		t.Fatalf("original Return-Path still present after update")
	}
	if bytes.Count(out, []byte("Return-Path:")) != 1 {
		t.Fatalf("expected exactly one Return-Path header, got %d", bytes.Count(out, []byte("Return-Path:")))
	}
}

func TestSetMessageHeader_ShortControl(t *testing.T) {
	msg := buildMessage(
		"Return-Path: <original@example.test>",
		"From: someone@example.test",
	)

	out, err := SetMessageHeader(msg, "Return-Path", "<envelope@example.test>")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Contains(out, []byte("Return-Path: <envelope@example.test>")) {
		t.Fatalf("Return-Path was not updated in baseline")
	}
	if bytes.Count(out, []byte("Return-Path:")) != 1 {
		t.Fatalf("expected exactly one Return-Path header, got %d", bytes.Count(out, []byte("Return-Path:")))
	}
}

func TestSetMessageHeader_MissingHeader(t *testing.T) {
	msg := buildMessage(
		"From: someone@example.test",
		"To: victim@example.test",
	)

	out, err := SetMessageHeader(msg, "Return-Path", "<envelope@example.test>")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.HasPrefix(out, []byte("Return-Path: <envelope@example.test>\r\n")) {
		t.Fatalf("Return-Path was not prepended when missing")
	}
}

func TestRemoveMessageHeaders_OverlongPrecedingHeader(t *testing.T) {
	// A silent no-op here would have leaked Bcc recipients through to storage.
	msg := buildMessage(
		"X-Pad: "+strings.Repeat("A", overlongPad),
		"Bcc: secret@example.test",
		"From: someone@example.test",
		"To: victim@example.test",
	)

	out, err := RemoveMessageHeaders(msg, []string{"Bcc"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bytes.Contains(out, []byte("secret@example.test")) {
		t.Fatalf("Bcc recipient leaked after removal")
	}
	if bytes.Contains(out, []byte("Bcc:")) {
		t.Fatalf("Bcc header still present after removal")
	}
}

func TestRemoveMessageHeaders_ShortControl(t *testing.T) {
	msg := buildMessage(
		"Bcc: secret@example.test",
		"From: someone@example.test",
		"To: victim@example.test",
	)

	out, err := RemoveMessageHeaders(msg, []string{"Bcc"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bytes.Contains(out, []byte("Bcc:")) {
		t.Fatalf("Bcc header still present after removal in baseline")
	}
}

func TestRemoveMessageHeaders_MissingHeader(t *testing.T) {
	msg := buildMessage(
		"From: someone@example.test",
		"To: victim@example.test",
	)

	out, err := RemoveMessageHeaders(msg, []string{"Bcc"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(out, msg) {
		t.Fatalf("message was modified when target header was absent")
	}
}

func subjectOf(t *testing.T, msg []byte) string {
	t.Helper()
	m, err := mail.ReadMessage(bytes.NewReader(msg))
	if err != nil {
		t.Fatalf("unable to parse result: %v", err)
	}
	s, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil {
		t.Fatalf("unable to decode subject: %v", err)
	}
	return s
}

func TestPrefixSubject(t *testing.T) {
	tests := []struct {
		name, prefix string
		headers      []string
		want         string
	}{
		{"plain", "[TEST]", []string{"Subject: Hello"}, "[TEST] Hello"},
		{"prefix is trimmed", "  [TEST]  ", []string{"Subject: Hello"}, "[TEST] Hello"},
		{"folded", "[TEST]", []string{"Subject: Hello", " world"}, "[TEST] Hello world"},
		{"encoded word", "[TEST]", []string{"Subject: =?UTF-8?Q?caf=C3=A9?="}, "[TEST] café"},
		{"non-ASCII prefix", "[Tëst]", []string{"Subject: Hello"}, "[Tëst] Hello"},
		{"missing subject", "[TEST]", []string{"From: a@example.test"}, "[TEST]"},
		{"empty subject", "[TEST]", []string{"Subject:"}, "[TEST]"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := PrefixSubject(buildMessage(append([]string{"From: a@example.test"}, tc.headers...)...), tc.prefix)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := subjectOf(t, out); got != tc.want {
				t.Fatalf("subject = %q, want %q", got, tc.want)
			}
			if !bytes.HasSuffix(out, []byte("\r\n\r\nbody\r\n")) {
				t.Fatalf("body was modified")
			}
		})
	}
}

// TestPrefixSubject_HeaderInjection checks a CRLF prefix is rejected (exploit)
// while a benign prefix of the same shape succeeds (control).
func TestPrefixSubject_HeaderInjection(t *testing.T) {
	msg := buildMessage("From: a@example.test", "Subject: Hello")

	if _, err := PrefixSubject(msg, "[TEST]\r\nBcc: evil@example.test"); err == nil {
		t.Fatalf("expected error for prefix containing line breaks")
	}

	out, err := PrefixSubject(msg, "[TEST] Bcc: evil@example.test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bytes.Contains(out, []byte("\r\nBcc:")) {
		t.Fatalf("injected header found")
	}
}

func TestPrefixSubject_EmptyPrefix(t *testing.T) {
	msg := buildMessage("From: a@example.test", "Subject: Hello")
	out, err := PrefixSubject(msg, "  ")
	if err != nil || !bytes.Equal(out, msg) {
		t.Fatalf("empty prefix should leave message untouched (err=%v)", err)
	}
}

func TestAddressList(t *testing.T) {
	h := mail.Header{
		"To": {"=?ISO-2022-JP?B?GyRCOzNFREJATzobKEI=?= <to@example.com>"},
	}

	got, err := AddressList(h, "To")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].Name != "山田太郎" || got[0].Address != "to@example.com" {
		t.Fatalf("unexpected result: %+v", got)
	}

	if _, err := AddressList(h, "Cc"); err == nil {
		t.Fatal("expected an error for a missing header")
	}
}

func TestAddressList_Names(t *testing.T) {
	tests := map[string]struct {
		value string
		name  string // expected display name of the first address
		addrs []string
	}{
		// non-UTF-8 display names are decoded
		"shift_jis name":   {"=?Shift_JIS?B?k/qWe4zq?= <a@example.com>", "日本語", []string{"a@example.com"}},
		"iso-2022-jp name": {"=?ISO-2022-JP?B?GyRCRnxLXBsoQg==?= <a@example.com>", "日本", []string{"a@example.com"}},
		// control: plain addresses behave like net/mail
		"plain":    {"a@example.com, B <b@example.com>", "", []string{"a@example.com", "b@example.com"}},
		"trailing": {"a@example.com,", "", []string{"a@example.com"}},
	}

	for label, tc := range tests {
		t.Run(label, func(t *testing.T) {
			list, err := AddressList(mail.Header{"To": []string{tc.value}}, "To")
			if err != nil {
				t.Fatal(err)
			}
			if len(list) != len(tc.addrs) {
				t.Fatalf("got %d addresses, want %d", len(list), len(tc.addrs))
			}
			for i, a := range tc.addrs {
				if list[i].Address != a {
					t.Errorf("address %d = %q, want %q", i, list[i].Address, a)
				}
			}
			if list[0].Name != tc.name {
				t.Errorf("name = %q, want %q", list[0].Name, tc.name)
			}
		})
	}
}

// TestAddressList_MatchesNetMail guards against the address being decoded or
// the list being repaired: input that net/mail rejects, or returns verbatim,
// must behave identically.
func TestAddressList_MatchesNetMail(t *testing.T) {
	values := []string{
		// encoded word in the local part must not be decoded into a different address
		"=?UTF-8?Q?victim=40evil.com?=@example.com",
		"=?UTF-8?Q?a=0D=0Ab?=@example.com",
		"=?UTF-8?Q?a=2Cb=40c.com?=@example.com",
		// comma-less lists must not be split into extra recipients
		"a@example.com b@example.com",
		"Bob <a@example.com> c@example.com",
		"garbage",
	}

	for _, v := range values {
		t.Run(v, func(t *testing.T) {
			h := mail.Header{"To": []string{v}}
			want, wantErr := h.AddressList("To")
			got, gotErr := AddressList(h, "To")

			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: net/mail=%v, AddressList=%v", wantErr, gotErr)
			}
			if len(want) != len(got) {
				t.Fatalf("got %d addresses, net/mail returned %d", len(got), len(want))
			}
			for i := range want {
				if want[i].Address != got[i].Address {
					t.Errorf("address %q differs from net/mail %q", got[i].Address, want[i].Address)
				}
			}
		})
	}

	if _, err := AddressList(mail.Header{}, "To"); err != mail.ErrHeaderNotPresent {
		t.Errorf("missing header: got %v, want ErrHeaderNotPresent", err)
	}
}

// A header name or value with a line break is refused, as it would be a header (or the end of the headers) of its
// own. The control, the same header without one, is set.
func TestSetMessageHeader_LineBreaks(t *testing.T) {
	msg := buildMessage("From: someone@example.test")

	out, err := SetMessageHeader(msg, "Return-Path", "<a@example.test>")
	if err != nil || !bytes.Contains(out, []byte("Return-Path: <a@example.test>\r\n")) {
		t.Fatalf("control: err %v, out %q", err, out)
	}

	for _, c := range []struct{ name, value string }{
		{"Return-Path", "<a@example.test\r\nX-Injected: proof>"},
		{"Return-Path", "<a@example.test\nX-Injected: proof>"},
		{"Return-Path", "<a@example.test\r\n\r\nbody>"},
		{"Return-Path", "<a@example.test\rX-Injected: proof>"},
		{"Return-Path\r\nX-Injected", "x"},
	} {
		out, err := SetMessageHeader(msg, c.name, c.value)
		if !errors.Is(err, ErrHeaderLineBreak) || out != nil {
			t.Errorf("SetMessageHeader(%q, %q): err %v, out %q", c.name, c.value, err, out)
		}
	}
}

func TestOverrideFromHeader_LineBreaks(t *testing.T) {
	msg := buildMessage("From: someone@example.test")

	if _, err := OverrideFromHeader(msg, "a@example.test"); err != nil { // control
		t.Fatalf("control: %v", err)
	}

	for _, address := range []string{"a@example.test\r\nX-Injected: proof", "a@example.test\nX-Injected: proof"} {
		if out, err := OverrideFromHeader(msg, address); !errors.Is(err, ErrHeaderLineBreak) || out != nil {
			t.Errorf("OverrideFromHeader(%q): err %v, out %q", address, err, out)
		}
	}
}

// TestOverrideFromHeaderQuotesTheAddress checks that an override address whose local part must be quoted (such as
// "john smith"@example.com, which is stored unquoted once parsed) gives a From header which can be parsed, however
// the header is written: added (no From), replaced whole (an unparsable From), or with the name kept. The controls
// are an ordinary address, which is written as it was.
func TestOverrideFromHeaderQuotesTheAddress(t *testing.T) {
	inputs := map[string][]byte{
		"no From":         buildMessage("Subject: x"),
		"unparsable From": buildMessage("From: not an address", "Subject: x"),
		"From with name":  buildMessage("From: Bob <bob@example.test>", "Subject: x"),
	}
	want := map[string]map[string]string{
		"john smith@example.com": {
			"no From":         `From: "john smith"@example.com`,
			"unparsable From": `From: "john smith"@example.com`,
			"From with name":  `From: "Bob" <"john smith"@example.com>`,
		},
		// control
		"user@example.com": {
			"no From":         `From: user@example.com`,
			"unparsable From": `From: user@example.com`,
			"From with name":  `From: "Bob" <user@example.com>`,
		},
	}

	for address, cases := range want {
		for name, header := range cases {
			out, err := OverrideFromHeader(inputs[name], address)
			if err != nil {
				t.Fatalf("%s, %s: %v", address, name, err)
			}
			if !bytes.Contains(out, []byte("\r\n"+header+"\r\n")) && !bytes.HasPrefix(out, []byte(header+"\r\n")) {
				t.Errorf("%s, %s: no %q line in %q", address, name, header, out)
			}

			m, err := mail.ReadMessage(bytes.NewReader(out))
			if err != nil {
				t.Fatalf("%s, %s: %v", address, name, err)
			}
			from, err := mail.ParseAddress(m.Header.Get("From"))
			if err != nil {
				t.Errorf("%s, %s: From %q can not be parsed: %v", address, name, m.Header.Get("From"), err)
			} else if from.Address != address {
				t.Errorf("%s, %s: From address %q, want %q", address, name, from.Address, address)
			}
		}
	}
}
