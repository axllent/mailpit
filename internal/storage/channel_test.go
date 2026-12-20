package storage

import (
	"testing"

	"github.com/axllent/mailpit/config"
)

func TestChannelSearchAndActions(t *testing.T) {
	setup("")
	defer Close()
	previous := config.EnableSMS
	config.EnableSMS = true
	t.Cleanup(func() { config.EnableSMS = previous })
	const link = "https://example.test/Verify?token=AaB&scope=one#login"
	email := htmlOnlyMessage(`<a href="https://example.test/Verify?token=AaB&amp;scope=one#login">Confirm</a>`)
	emailID, err := Store(&email, nil)
	if err != nil {
		t.Fatal(err)
	}
	sms := plainMessage("Your code is 123456. Confirm at " + link)
	smsID, err := StoreSMS(&sms, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(emailID, []string{"SMS"}); err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(smsID, []string{}); err != nil {
		t.Fatal(err)
	}
	ReindexAll()
	for query, id := range map[string]string{"channel:sms confirm": smsID, "channel:email": emailID, "-channel:email": smsID} {
		rows, count, err := Search(query, "", 0, 0, 1)
		if err != nil || count != 1 || len(rows) != 1 || rows[0].ID != id || rows[0].URL != link {
			t.Fatalf("%q: %+v, %v", query, rows, err)
		}
	}
	if CountUnreadSMS() != 1 || CountUnread() != 2 {
		t.Fatal("incorrect initial counters")
	}
	if err := SetSearchReadStatus("channel:sms", "", true); err != nil {
		t.Fatal(err)
	}
	if CountUnreadSMS() != 0 || CountUnread() != 1 {
		t.Fatal("marked wrong channel read")
	}
	if err := DeleteSearch("channel:unknown", ""); err == nil {
		t.Fatal("invalid channel accepted")
	}
	if err := DeleteSearch("channel:email", ""); err != nil {
		t.Fatal(err)
	}
	rows, err := List(0, 0, 10)
	if err != nil || len(rows) != 1 || rows[0].ID != smsID || rows[0].URL != link {
		t.Fatalf("remaining: %+v, %v", rows, err)
	}
}
