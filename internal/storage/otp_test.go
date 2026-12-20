package storage

import (
	"strings"
	"testing"
)

func TestDetectOTP(t *testing.T) {
	for _, tc := range []struct{ subject, body, want string }{
		{"Your verification code: 001234", "Expires in 5 minutes", "001234"},
		{"Security code", "1234", "1234"},
		{"", " 001234 ", "001234"},
		{"", "Your OTP code is 907654.", "907654"},
		{"", "Use 123456 to verify your account", "123456"},
		{"", "Code: 123456", "123456"},
		{"Login", "12345678 is your verification code.", "12345678"},
		{"OTP 123456", "Your OTP is 123456", "123456"},
		{"", "رمز التحقق هو ٠١٢٣٤٥", "012345"},
		{"", "Your code is ۰۱۲۳", "0123"},
		{"", "Order 123456 shipped in 2026", ""},
		{"", "OTP: 123456789", ""},
		{"", "OTP: ABC123456", ""},
		{"", "OTP: 1234-5678", ""},
		{"OTP 123456", "Your new OTP is 654321", ""},
		{"", strings.Repeat(" ", (32<<10)-9) + "OTP: 123456", ""},
	} {
		if got := detectOTP(tc.subject, tc.body); got != tc.want {
			t.Errorf("subject %q, body %.80q: got %q, want %q", tc.subject, tc.body, got, tc.want)
		}
	}
}

func TestInboxOTP(t *testing.T) {
	setup("")
	defer Close()

	raw := htmlOnlyMessage(`<p>` + strings.Repeat("Welcome ", 80) + `</p><p>Verification code: <strong>003456</strong></p>`)
	if _, err := Store(&raw, nil); err != nil {
		t.Fatal(err)
	}

	check := func() {
		t.Helper()
		list, err := List(0, 0, 10)
		if err != nil || len(list) != 1 || list[0].OTP != "003456" || list[0].Read || strings.Contains(list[0].Snippet, "003456") {
			t.Fatalf("list: %+v, %v", list, err)
		}
		found, _, err := Search("Welcome", "", 0, 0, 10)
		if err != nil || len(found) != 1 || found[0].OTP != "003456" || found[0].Read {
			t.Fatalf("search: %+v, %v", found, err)
		}
	}
	check()
	ReindexAll()
	check()
}
