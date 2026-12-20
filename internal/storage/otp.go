package storage

import (
	"regexp"
	"strings"
)

const otpLabel = `(?:\b(?:otp(?: code)?|passcode|one[- ]time (?:password|pin|code|passcode)|(?:your|verification|security|login|sign[- ]in|authentication|confirmation|access) (?:code|pin))\b|رمز (?:التحقق|التأكيد|الدخول))`

var (
	otpBefore = regexp.MustCompile(`(?i)(?:` + otpLabel + `[\s:.,#–-]*(?:(?:is|هو)[\s:]+)?|\bcode(?: is|:)[\s:]+)$`)
	otpAfter  = regexp.MustCompile(`(?i)^\s+(?:(?:is\s+)?(?:your\s+)?` + otpLabel + `|to (?:verify|sign in|log in)\b)`)
	otpNumber = regexp.MustCompile(`\b[0-9]{4,8}\b`)
	otpDigits = strings.NewReplacer("٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9",
		"۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9")
)

// detectOTP looks for one unambiguous code in the subject and visible body.
// Bound the work on large messages and ignore links, other headers and attachments.
func detectOTP(subject, body string) string {
	const maxBytes = 32 << 10
	if len(subject) > 1024 {
		subject = subject[:1024] + "_" // don't turn a truncated number into a code
	}
	if len(body) > maxBytes {
		body = body[:maxBytes] + "_"
	}
	body = otpDigits.Replace(body)
	text := otpDigits.Replace(subject) + "\n" + body
	bare := strings.TrimSpace(body)
	var code string
	for _, pos := range otpNumber.FindAllStringIndex(text, -1) {
		start, end := pos[0], pos[1]
		if start > 0 && strings.ContainsRune("+/", rune(text[start-1])) ||
			end < len(text) && strings.ContainsRune("-/", rune(text[end])) {
			continue
		}
		before := text[max(0, start-80):start]
		after := text[end:min(len(text), end+80)]
		if !otpBefore.MatchString(before) && !otpAfter.MatchString(after) && bare != text[start:end] {
			continue
		}
		if code != "" && code != text[start:end] {
			return ""
		}
		code = text[start:end]
	}
	return code
}
