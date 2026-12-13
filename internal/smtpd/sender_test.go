package smtpd

import (
	"bufio"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/axllent/mailpit/config"
)

// mailUpstream is an SMTP server which accepts one connection, and reports the MAIL commands it was sent when the
// connection ends.
func mailUpstream(t *testing.T) (string, int, <-chan []string) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	ch := make(chan []string, 1)

	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()

		write := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
		r := bufio.NewReader(c)
		mails := []string{}
		defer func() { ch <- mails }()

		write("220 fake")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			switch cmd := strings.TrimSpace(line); {
			case strings.HasPrefix(strings.ToUpper(cmd), "MAIL"):
				mails = append(mails, cmd)
				write("250 ok")
			case strings.EqualFold(cmd, "DATA"):
				write("354 go ahead")
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
				}
				write("250 queued")
			case strings.EqualFold(cmd, "QUIT"):
				write("221 bye")
				return
			default:
				write("250 ok")
			}
		}
	}()

	return "127.0.0.1", ln.Addr().(*net.TCPAddr).Port, ch
}

func TestEnvelopeSender(t *testing.T) {
	for from, want := range map[string]string{
		"":                          "", // the null sender
		"a@d.test":                  "a@d.test",
		`"a b"@d.test`:              `"a b"@d.test`,
		"<a@d.test>":                "a@d.test",
		"Name <a@d.test>":           "a@d.test",
		"a@d.test (x> RET=FULL)":    "a@d.test",
		`"x> RET=FULL"@d.test`:      `"x> RET=FULL"@d.test`,
		`"x@evil.test"@d.test`:      `"x@evil.test"@d.test`,
		`x> RET=FULL@d.test`:        "!",
		"not an address":            "!",
		"a@d.test\r\nRCPT TO:<x@y>": "!",
	} {
		got, err := envelopeSender(from)
		if want == "!" {
			if err == nil {
				t.Errorf("%q: %q, want an error", from, got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%q: %q, %v, want %q", from, got, err, want)
		}
	}
}

// The sender is sent as the envelope address, quoted if it has to be, whoever gave it, and one which does not parse is
// not sent at all. A sender was sent as it was given, so "a@d.test (x> RET=FULL)" from the send API, or an address with
// its quotes taken away by the parser, added parameters to the MAIL command.
func TestRelayAndForwardSender(t *testing.T) {
	const msg = "From: a@d.test\r\nTo: b@d.test\r\nSubject: s\r\n\r\nbody\r\n"

	origRelay, origForward := config.SMTPRelayConfig, config.SMTPForwardConfig
	t.Cleanup(func() { config.SMTPRelayConfig, config.SMTPForwardConfig = origRelay, origForward })

	send := map[string]func(t *testing.T, host string, port int, from, overrideFrom string) error{
		"relay": func(_ *testing.T, host string, port int, from, overrideFrom string) error {
			config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: host, Port: port, OverrideFrom: overrideFrom}
			return Relay(from, []string{"b@d.test"}, []byte(msg))
		},
		"forward": func(_ *testing.T, host string, port int, from, overrideFrom string) error {
			config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: host, Port: port, To: "b@d.test", OverrideFrom: overrideFrom}
			return forward(from, []byte(msg))
		},
	}

	for name, fn := range send {
		for _, tc := range []struct {
			name, from, overrideFrom string
			want                     []string // the MAIL commands, nil for an error
		}{
			{"control", "a@d.test", "", []string{"MAIL FROM:<a@d.test>"}},
			{"control: quoted", `"a b"@d.test`, "", []string{`MAIL FROM:<"a b"@d.test>`}},
			{"comment", "a@d.test (x> RET=FULL)", "", []string{"MAIL FROM:<a@d.test>"}},
			{"name", "Name <a@d.test>", "", []string{"MAIL FROM:<a@d.test>"}},
			{"unquoted", "x> RET=FULL@d.test", "", nil},
			{"not an address", "not an address", "", nil},
			// override-from is kept as the parsed address, without the quotes of its local part
			{"override-from", "a@d.test", "o p@d.test", []string{`MAIL FROM:<"o p"@d.test>`}},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				host, port, ch := mailUpstream(t)

				err := fn(t, host, port, tc.from, tc.overrideFrom)
				if (err != nil) != (tc.want == nil) {
					t.Fatalf("error: %v", err)
				}

				select {
				case got := <-ch:
					if tc.want == nil {
						tc.want = []string{}
					}
					if !reflect.DeepEqual(got, tc.want) {
						t.Errorf("sent %q, want %q", got, tc.want)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("the server did not see the connection end")
				}
			})
		}
	}
}
