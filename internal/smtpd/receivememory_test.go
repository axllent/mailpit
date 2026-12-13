package smtpd

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"
)

// heldWhileWaiting returns how many bytes are still in use, per byte of the messages, while n messages made by
// message wait for their turn to be stored.
func heldWhileWaiting(t *testing.T, n, size int, message func(size int) []byte, deliver func(t *testing.T, data []byte) error) float64 {
	t.Helper()

	b := smallBudget(t, 1, 30*time.Second)
	hold, err := b.Acquire(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}

	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	done := make(chan error, n)
	for range n {
		go func() {
			done <- deliver(t, message(size))
		}()
	}

	// the messages are parsed and changed before they wait, which takes a few milliseconds each
	time.Sleep(time.Second)
	select {
	case err := <-done:
		t.Fatalf("a message did not wait: %v", err)
	default:
	}

	runtime.GC()
	var during runtime.MemStats
	runtime.ReadMemStats(&during)

	hold()
	for range n {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}

	return float64(int64(during.HeapAlloc)-int64(before.HeapAlloc)) / float64(n*size)
}

// saveDirectly gives the message to SaveToDatabase.
func saveDirectly(_ *testing.T, data []byte) error {
	_, err := SaveToDatabase(&net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1}, "a@b.test", []string{"c@d.test"}, data, nil)
	return err
}

// saveInSession sends the message in an SMTP session.
func saveInSession(t *testing.T, data []byte) error {
	conn := newConn(t, &Server{MsgIDHandler: SaveToDatabase})
	defer conn.Close()

	r := bufio.NewReader(conn)
	for _, cmd := range []string{"EHLO host.example.com", "MAIL FROM:<a@b.test>", "RCPT TO:<c@d.test>", "DATA"} {
		if _, err := fmt.Fprintf(conn, "%s\r\n", cmd); err != nil {
			return err
		}
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return err
			}
			if len(l) > 3 && l[3] == ' ' {
				break
			}
		}
	}
	if _, err := conn.Write(append(data, "\r\n.\r\n"...)); err != nil {
		return err
	}
	if l, err := r.ReadString('\n'); err != nil || !strings.HasPrefix(l, "250") {
		return fmt.Errorf("%q, %v", l, err)
	}

	return nil
}

func receivedMessage(size int, headers string) []byte {
	head := headers + "From: a@b.test\r\nTo: c@d.test\r\nSubject: memory\r\n\r\n"
	return []byte(head + strings.Repeat("x", size-len(head)))
}

// A message waiting to be stored is held once. The message which was received was kept as well as the one with its
// Return-Path (or Message-ID, or Bcc) changed, which is nearly every message, so twice what the limit of the
// messages being received counts was held.
func TestReceivedMessageIsHeldOnce(t *testing.T) {
	strictRFC(t, false)

	const n, size = 4, 2 << 20

	for name, deliver := range map[string]func(t *testing.T, data []byte) error{
		"SaveToDatabase": saveDirectly,
		"session":        saveInSession,
	} {
		t.Run(name, func(t *testing.T) {
			// control: a message which needs no change
			control := heldWhileWaiting(t, n, size, func(size int) []byte {
				return receivedMessage(size, "Return-Path: <a@b.test>\r\nMessage-ID: <x@y>\r\n")
			}, deliver)
			// a message which has a Return-Path and a Message-ID added
			changed := heldWhileWaiting(t, n, size, func(size int) []byte { return receivedMessage(size, "") }, deliver)

			t.Logf("held per byte of the messages: control %.2f, changed %.2f", control, changed)
			if control > 1.3 || changed > 1.3 {
				t.Errorf("held %.2f (control %.2f) times the size of the messages, want at most 1.3", changed, control)
			}
		})
	}
}
