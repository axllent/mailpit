package apiv1

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/storage"
	"github.com/jhillyerd/enmime/v2"
)

const (
	twilioAPIVersion = "2010-04-01"
	maxSMSRequest    = 64 << 10
	maxSMSLength     = 1600 // characters, as enforced by Twilio
)

// Error codes from https://www.twilio.com/docs/api/errors
const (
	twilioInvalidParameter = 20001
	twilioInternalError    = 20500
	twilioInvalidTo        = 21211
	twilioInvalidFrom      = 21212
	twilioBodyRequired     = 21602
	twilioFromRequired     = 21603
	twilioToRequired       = 21604
	twilioBodyTooLong      = 21617
)

// twilioMessageRequest documents the form fields which are used. Twilio's other fields are accepted and ignored.
//
// openapi:model TwilioMessageRequest
type twilioMessageRequest struct {
	// Recipient phone number
	// required: true
	// example: "+15550100"
	To string `formData:"To"`
	// Sender phone number or alphanumeric sender ID. Required unless MessagingServiceSid is set.
	// example: "+15550199"
	From string `formData:"From"`
	// Messaging Service SID, shown as the sender if From is not set
	MessagingServiceSid string `formData:"MessagingServiceSid"`
	// Message text, up to 1,600 characters
	// required: true
	// example: Your verification code is 001234
	Body string `formData:"Body"`
}

// twilioMessage is Twilio's Message resource.
//
// openapi:model TwilioMessage
type twilioMessage struct {
	// Account SID from the request path
	AccountSid string `json:"account_sid"`
	// Twilio API version
	APIVersion string `json:"api_version"`
	// Message text
	Body string `json:"body"`
	// Time of capture (RFC 2822)
	DateCreated string `json:"date_created"`
	// Always null, as the message is never sent
	DateSent *string `json:"date_sent"`
	// Time of capture (RFC 2822)
	DateUpdated string `json:"date_updated"`
	// Always outbound-api
	Direction string `json:"direction"`
	// Always null
	ErrorCode *int `json:"error_code"`
	// Always null
	ErrorMessage *string `json:"error_message"`
	// Sender, or null if only a Messaging Service was given
	From *string `json:"from"`
	// Messaging Service SID, or null
	MessagingServiceSid *string `json:"messaging_service_sid"`
	// Always 0
	NumMedia string `json:"num_media"`
	// Number of SMS segments the text would be split into
	NumSegments string `json:"num_segments"`
	// Always null
	Price *string `json:"price"`
	// Always null
	PriceUnit *string `json:"price_unit"`
	// Message SID, which is also the local part of the captured message's Message-ID
	Sid string `json:"sid"`
	// Always queued
	Status string `json:"status"`
	// Related resources, which Mailpit does not serve
	SubresourceURIs map[string]string `json:"subresource_uris"`
	// Recipient
	To string `json:"to"`
	// Resource path, which Mailpit does not serve
	URI string `json:"uri"`
}

// twilioError is Twilio's error response.
//
// openapi:model TwilioError
type twilioError struct {
	// Twilio error code
	Code int `json:"code"`
	// Error message
	Message string `json:"message"`
	// Twilio documentation of the error code
	MoreInfo string `json:"more_info"`
	// HTTP status code
	Status int `json:"status"`
}

func httpTwilioError(w http.ResponseWriter, status, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(twilioError{
		Code: code, Message: msg, MoreInfo: fmt.Sprintf("https://www.twilio.com/docs/errors/%d", code), Status: status,
	})
}

// CaptureSMS implements Twilio's "create message" operation, so that an application can be pointed at Mailpit
// by changing only the base URL of its Twilio client. Nothing is sent to Twilio or to a phone.
// See https://github.com/twilio/twilio-oai (twilio_api_v2010, CreateMessage).
func CaptureSMS(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, msg string) { httpTwilioError(w, http.StatusBadRequest, code, msg) }

	if config.DemoMode {
		fail(twilioInvalidParameter, "this functionality has been disabled for demonstration purposes")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxSMSRequest)
	if err := r.ParseForm(); err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			httpTwilioError(w, http.StatusRequestEntityTooLarge, twilioInvalidParameter, "the request exceeds 64 KiB")
			return
		}
		fail(twilioInvalidParameter, "invalid form data")
		return
	}

	to, from, body := r.PostForm.Get("To"), r.PostForm.Get("From"), r.PostForm.Get("Body")
	service := r.PostForm.Get("MessagingServiceSid")

	switch {
	case strings.TrimSpace(to) == "":
		fail(twilioToRequired, "A 'To' phone number is required.")
		return
	case !validSMSParty(to):
		fail(twilioInvalidTo, "Invalid 'To' phone number")
		return
	case strings.TrimSpace(from) == "" && strings.TrimSpace(service) == "":
		fail(twilioFromRequired, "A 'From' phone number or 'MessagingServiceSid' is required.")
		return
	case !validSMSParty(from) || !validSMSParty(service):
		fail(twilioInvalidFrom, "Invalid 'From' phone number or 'MessagingServiceSid'")
		return
	case r.PostForm.Get("MediaUrl") != "" || r.PostForm.Get("ContentSid") != "":
		// refused rather than dropped, so that a test can not pass with half of its message missing
		fail(twilioInvalidParameter, "Mailpit only captures text: 'MediaUrl' and 'ContentSid' are not supported")
		return
	case strings.TrimSpace(body) == "":
		fail(twilioBodyRequired, "Message body is required.")
		return
	case utf8.RuneCountInString(body) > maxSMSLength:
		fail(twilioBodyTooLong, "The concatenated message body exceeds the 1600 character limit")
		return
	}

	var username *string
	if user, _, ok := r.BasicAuth(); ok {
		username = &user
	}

	random := make([]byte, 16)
	_, _ = rand.Read(random) // never returns an error
	sid := "SM" + hex.EncodeToString(random)

	sender := from
	if sender == "" {
		sender = service
	}
	if err := storeSMS(sid, sender, to, body, username); err != nil {
		logger.Log().Errorf("[sms] %s", err.Error())
		httpTwilioError(w, http.StatusInternalServerError, twilioInternalError, "unable to capture the message")
		return
	}

	account := r.PathValue("AccountSid")
	now := time.Now().UTC().Format(time.RFC1123Z)
	uri := "/" + twilioAPIVersion + "/Accounts/" + account + "/Messages/" + sid
	nullable := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(twilioMessage{
		AccountSid:          account,
		APIVersion:          twilioAPIVersion,
		Body:                body,
		DateCreated:         now,
		DateUpdated:         now,
		Direction:           "outbound-api",
		From:                nullable(from),
		MessagingServiceSid: nullable(service),
		NumMedia:            "0",
		NumSegments:         strconv.Itoa(smsSegments(body)),
		Sid:                 sid,
		Status:              "queued",
		SubresourceURIs:     map[string]string{"media": uri + "/Media.json"},
		To:                  to,
		URI:                 uri + ".json",
	})
}

// validSMSParty refuses values which are not safe to use in a message header.
func validSMSParty(s string) bool {
	return len(s) <= 128 && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

// storeSMS stores the text as a plain text message, bypassing SMTP forwarding. Phone numbers
// are display names, never routable addresses. This reuses search, pruning,
// unread state and live updates without a second database or listener.
func storeSMS(sid, from, to, body string, username *string) error {
	part, err := enmime.Builder().
		From(from, "sender@sms.invalid").
		To(to, "recipient@sms.invalid").
		Subject("Text message").
		Header("Message-ID", "<"+sid+"@sms.invalid>").
		Text([]byte(body)).
		Build()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := part.Encode(&buf); err != nil {
		return err
	}
	raw := buf.Bytes()
	_, err = storage.StoreSMS(&raw, username)
	return err
}

const (
	gsm7      = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	gsm7Extra = "\f^{}\\[~]|€" // two septets each
)

// smsSegments returns how many SMS the text needs: 160 GSM-7 characters or 70 UTF-16 units fit in a single
// SMS, and 153 or 67 in each part of a longer one.
func smsSegments(body string) int {
	length, single, multi := 0, 160, 153
	for _, c := range body {
		if strings.ContainsRune(gsm7, c) {
			length++
		} else if strings.ContainsRune(gsm7Extra, c) {
			length += 2
		} else {
			length, single, multi = len(utf16.Encode([]rune(body))), 70, 67
			break
		}
	}
	if length <= single {
		return 1
	}
	return (length + multi - 1) / multi
}
