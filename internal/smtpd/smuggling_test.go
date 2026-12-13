package smtpd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// readDataFrom reads the data of a message from input, with a reader buffer of bufSize, and returns what is left of
// the input (the commands which are read next).
func readDataFrom(input string, bufSize, maxSize int) (data string, err error, rest string) {
	s := &session{srv: &Server{MaxSize: maxSize}, br: bufio.NewReaderSize(strings.NewReader(input), bufSize)}
	b, err := s.readData()
	left, _ := io.ReadAll(s.br)

	return string(b), err, string(left)
}

// Only "<CR><LF>.<CR><LF>" ends the data. "<LF>.<CR><LF>" did as well, so what followed it was read as commands: a
// server before this one which does not take a <LF> on its own as a line break passes it all on as one message,
// which was read as two here, the second from a sender of the client's choosing (SMTP smuggling).
func TestDataEndsOnlyAfterCRLF(t *testing.T) {
	const smuggled = "MAIL FROM:<smuggled@x.test>\r\nRCPT TO:<c@d.test>\r\nDATA\r\nSubject: smuggled\r\n\r\nbody\r\n"

	for _, tc := range []struct {
		name, input, data, rest string
		bufSize                 int
	}{
		{name: "control: CR LF . CR LF", input: "a\r\n.\r\nNOOP\r\n", data: "a\r\n", rest: "NOOP\r\n"},
		{name: "control: the end of an empty message", input: ".\r\nNOOP\r\n", data: "", rest: "NOOP\r\n"},
		{name: "control: CR CR LF . CR LF", input: "a\r\r\n.\r\nNOOP\r\n", data: "a\r\r\n", rest: "NOOP\r\n"},
		{name: "control: lines which end with LF", input: "a\nb\n\r\n.\r\nNOOP\r\n", data: "a\nb\n\r\n", rest: "NOOP\r\n"},
		{name: "control: a period after LF is still removed", input: "a\n..b\r\n.\r\nNOOP\r\n", data: "a\n.b\r\n", rest: "NOOP\r\n"},
		{
			name:  "exploit: LF . CR LF",
			input: "a\n.\r\n" + smuggled + ".\r\nNOOP\r\n",
			data:  "a\n.\r\n" + smuggled, rest: "NOOP\r\n",
		},
		{
			name:  "exploit: LF . CR LF as the first line",
			input: "\n.\r\n" + smuggled + ".\r\nNOOP\r\n",
			data:  "\n.\r\n" + smuggled, rest: "NOOP\r\n",
		},
		// the smallest reader buffer splits a line of 15 bytes and its <CR><LF> after the <CR>
		{
			name:  "control: CR LF split by the buffer",
			input: strings.Repeat("x", 15) + "\r\n.\r\nNOOP\r\n", bufSize: 16,
			data: strings.Repeat("x", 15) + "\r\n", rest: "NOOP\r\n",
		},
		{
			name:  "exploit: a line as long as the buffer, then LF . CR LF",
			input: strings.Repeat("x", 16) + "\n.\r\n" + smuggled + ".\r\nNOOP\r\n", bufSize: 16,
			data: strings.Repeat("x", 16) + "\n.\r\n" + smuggled, rest: "NOOP\r\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bufSize := tc.bufSize
			if bufSize == 0 {
				bufSize = 2048
			}
			data, err, rest := readDataFrom(tc.input, bufSize, 0)
			if err != nil || data != tc.data || rest != tc.rest {
				t.Errorf("data %q, err %v, rest %q; want data %q, rest %q", data, err, rest, tc.data, tc.rest)
			}
		})
	}
}

// The rest of a message which is too large is read and not kept, up to the same end of the data, or what follows
// "<LF>.<CR><LF>" in it was read as commands.
func TestDrainedDataEndsOnlyAfterCRLF(t *testing.T) {
	const smuggled = "MAIL FROM:<smuggled@x.test>\r\n"

	for _, tc := range []struct{ name, input, rest string }{
		{"control: too large", strings.Repeat("x", 100) + "\r\n.\r\nNOOP\r\n", "NOOP\r\n"},
		{"exploit: too large, then LF . CR LF", strings.Repeat("x", 100) + "\n.\r\n" + smuggled + ".\r\nNOOP\r\n", "NOOP\r\n"},
		{"exploit: too large on a line which ends with LF", strings.Repeat("x", 10) + "\n" + strings.Repeat("x", 100) + "\n.\r\n" + smuggled + ".\r\nNOOP\r\n", "NOOP\r\n"},
	} {
		for _, bufSize := range []int{16, 2048} {
			t.Run(fmt.Sprintf("%s, buffer %d", tc.name, bufSize), func(t *testing.T) {
				_, err, rest := readDataFrom(tc.input, bufSize, 50)
				var tooLarge maxSizeExceededError
				if !errors.As(err, &tooLarge) || rest != tc.rest {
					t.Errorf("err %v, rest %q; want too large, rest %q", err, rest, tc.rest)
				}
			})
		}
	}
}

// In a session, a message with "<LF>.<CR><LF>" in it is one message, with the commands after it as its text.
func TestSmuggledMessageIsOneMessage(t *testing.T) {
	var mu sync.Mutex
	var froms []string
	conn := newConn(t, &Server{Handler: func(_ net.Addr, from string, _ []string, _ []byte) error {
		mu.Lock()
		froms = append(froms, from)
		mu.Unlock()
		return nil
	}})
	defer conn.Close()
	// a pipe waits for what is written to be read, so a smuggled message (whose replies are not read) would otherwise
	// leave the test waiting for ever
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	cmdCode(t, conn, "EHLO host.example.com", "250")
	cmdCode(t, conn, "MAIL FROM:<real@x.test>", "250")
	cmdCode(t, conn, "RCPT TO:<c@d.test>", "250")
	cmdCode(t, conn, "DATA", "354")
	cmdCode(t, conn, "Subject: real\r\n\r\nbody\n.\r\nMAIL FROM:<smuggled@x.test>\r\nRCPT TO:<c@d.test>\r\nDATA\r\nSubject: smuggled\r\n\r\nbody\r\n.", "250")
	cmdCode(t, conn, "QUIT", "221")

	deadline := time.Now().Add(time.Second)
	for {
		mu.Lock()
		got := append([]string(nil), froms...)
		mu.Unlock()
		if len(got) == 1 && got[0] == "real@x.test" {
			return
		}
		if len(got) > 1 || time.Now().After(deadline) {
			t.Fatalf("messages from %q, want one from real@x.test", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
