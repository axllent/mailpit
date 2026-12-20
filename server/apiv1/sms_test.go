package apiv1

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/storage"
)

const testAccountSid = "AC00000000000000000000000000000000"

func postSMS(form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/"+testAccountSid+"/Messages.json", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetPathValue("AccountSid", testAccountSid)
	req.SetBasicAuth(testAccountSid, "secret")
	w := httptest.NewRecorder()
	CaptureSMS(w, req)
	return w
}

func TestCaptureSMS(t *testing.T) {
	initTestDB(t)
	old := config.TagsDisableXTags
	config.TagsDisableXTags = true
	t.Cleanup(func() { config.TagsDisableXTags = old })

	w := postSMS(url.Values{"To": {"+15550100"}, "From": {"MyApp"}, "Body": {"Your OTP is 000456"}, "StatusCallback": {"https://example.test/"}})
	var res map[string]any
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("response %d: %s", w.Code, w.Body)
	}
	sid, _ := res["sid"].(string)
	if !regexp.MustCompile(`^SM[0-9a-f]{32}$`).MatchString(sid) {
		t.Fatalf("invalid sid %q", sid)
	}
	for key, want := range map[string]any{
		"account_sid": testAccountSid, "api_version": "2010-04-01", "body": "Your OTP is 000456", "direction": "outbound-api",
		"from": "MyApp", "to": "+15550100", "status": "queued", "num_segments": "1", "num_media": "0",
		"error_code": nil, "error_message": nil, "date_sent": nil, "price": nil, "price_unit": nil, "messaging_service_sid": nil,
		"uri": "/2010-04-01/Accounts/" + testAccountSid + "/Messages/" + sid + ".json",
	} {
		if got, ok := res[key]; !ok || got != want {
			t.Errorf("%s: got %v, want %v", key, got, want)
		}
	}

	storage.ReindexAll()
	// the SID finds the captured message
	found, _, err := storage.Search("tag:SMS message-id:"+sid, "", 0, 0, 10)
	if err != nil || len(found) != 1 {
		t.Fatalf("search: %+v, %v", found, err)
	}
	m := found[0]
	if !m.SMS || m.OTP != "000456" || m.Read || m.Username != testAccountSid || m.From.Name != "MyApp" ||
		len(m.To) != 1 || m.To[0].Name != "+15550100" || !slices.Contains(m.Tags, "SMS") {
		t.Fatalf("unexpected summary: %+v", m)
	}

	w = postSMS(url.Values{"To": {"+15550100"}, "MessagingServiceSid": {"MG1"}, "Body": {"hello"}})
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"from":null,"messaging_service_sid":"MG1"`) {
		t.Fatalf("messaging service: %d %s", w.Code, w.Body)
	}
}

func TestInvalidSMS(t *testing.T) {
	initTestDB(t)
	valid := url.Values{"To": {"+15550100"}, "From": {"+15550199"}, "Body": {"hello"}}
	for _, tc := range []struct {
		field, value string
		code         int
	}{
		{"To", "", 21604},
		{"To", "1\r\nX-Tags: fake", 21211},
		{"From", "", 21603},
		{"From", "a\r\nX-Tags: fake", 21212},
		{"MessagingServiceSid", strings.Repeat("x", 129), 21212},
		{"Body", " ", 21602},
		{"Body", strings.Repeat("é", 1601), 21617},
		{"MediaUrl", "https://example.test/a.png", 20001},
		{"ContentSid", "HX1", 20001},
	} {
		form := url.Values{}
		for k, v := range valid {
			form[k] = v
		}
		form.Set(tc.field, tc.value)
		w := postSMS(form)
		var res twilioError
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || w.Code != http.StatusBadRequest || res.Status != w.Code || res.Code != tc.code {
			t.Errorf("%s=%.20q: got %d %s, want code %d", tc.field, tc.value, w.Code, w.Body, tc.code)
		}
	}
	if w := postSMS(url.Values{"Body": {strings.Repeat("x", maxSMSRequest)}}); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized request: got %d", w.Code)
	}
	if n := storage.CountTotal(); n != 0 {
		t.Errorf("%d invalid messages were stored", n)
	}
}

func TestSMSSegments(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
	}{
		{strings.Repeat("a", 160), 1},
		{strings.Repeat("a", 161), 2},
		{strings.Repeat("a", 307), 3},
		{strings.Repeat("€", 80), 1},
		{strings.Repeat("€", 81), 2},
		{strings.Repeat("ر", 70), 1},
		{strings.Repeat("ر", 71), 2},
		{strings.Repeat("😀", 35), 1},
		{strings.Repeat("😀", 36), 2},
	} {
		if got := smsSegments(tc.body); got != tc.want {
			t.Errorf("%d × %.4q: got %d, want %d", len(tc.body), tc.body, got, tc.want)
		}
	}
}
