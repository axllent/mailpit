package cmd

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"

	sendmail "github.com/axllent/mailpit/sendmail/cmd"
)

type received struct {
	rcpts []string
	data  string
}

// recordingServer is an SMTP server which takes one message, and gives what it was sent (the DATA as the bytes which
// came, up to the line with the dot).
func recordingServer(t *testing.T) (string, <-chan received) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	got := make(chan received, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

		r := bufio.NewReader(conn)
		reply := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		var msg received

		reply("220 test")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "RCPT TO:"):
				msg.rcpts = append(msg.rcpts, strings.TrimSpace(line[len("RCPT TO:"):]))
				reply("250 ok")
			case cmd == "DATA":
				reply("354 go on")
				var data strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					data.WriteString(l)
				}
				msg.data = data.String()
				reply("250 stored")
			case cmd == "QUIT":
				reply("221 bye")
				got <- msg
				return
			default:
				reply("250 ok")
			}
		}
	}()

	return ln.Addr().String(), got
}

// A message was ingested with its line breaks as they were in the file, so a <CR> on its own reached the server, where
// one which takes it as a line break would see the end of the message (and read what follows as commands), and its
// headers were read before they were made as a server sees them. The control is a message which is as it should be,
// which is sent as it is.
func TestIngestMessageNormalisesLineBreaks(t *testing.T) {
	saved := sendmail.SMTPAddr
	t.Cleanup(func() { sendmail.SMTPAddr = saved })

	for _, tc := range []struct {
		name, in, wantData string
		wantRcpts          []string
	}{
		{
			name:      "bare CR in the body",
			in:        "From: a@example.test\r\nTo: b@example.test\r\n\r\nhello\r.\rMAIL FROM:<evil@example.test>\r\n",
			wantData:  "From: a@example.test\r\nTo: b@example.test\r\n\r\nhello\r\n..\r\nMAIL FROM:<evil@example.test>\r\n",
			wantRcpts: []string{"<b@example.test>"},
		},
		{
			name:      "bare LF and a space before the colon",
			in:        "From: a@example.test\nTo : b@example.test\n\nhello\n",
			wantData:  "From: a@example.test\r\nTo: b@example.test\r\n\r\nhello\r\n",
			wantRcpts: []string{"<b@example.test>"},
		},
		{
			name:      "control: as it should be",
			in:        "From: a@example.test\r\nTo: b@example.test\r\nCc: c@example.test\r\n\r\nhello\r\n",
			wantData:  "From: a@example.test\r\nTo: b@example.test\r\nCc: c@example.test\r\n\r\nhello\r\n",
			wantRcpts: []string{"<b@example.test>", "<c@example.test>"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr, got := recordingServer(t)
			sendmail.SMTPAddr = addr

			if err := ingestMessage([]byte(tc.in)); err != nil {
				t.Fatal(err)
			}

			select {
			case msg := <-got:
				if msg.data != tc.wantData {
					t.Errorf("sent %q, want %q", msg.data, tc.wantData)
				}
				if strings.Join(msg.rcpts, ",") != strings.Join(tc.wantRcpts, ",") {
					t.Errorf("recipients %q, want %q", msg.rcpts, tc.wantRcpts)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("nothing was received")
			}
		})
	}
}
