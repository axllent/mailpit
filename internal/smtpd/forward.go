package smtpd

import (
	"crypto/tls"
	"fmt"
	"net/mail"
	"net/smtp"
	"os"
	"strings"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/tools"
	"github.com/pkg/errors"
)

// Wrapper to forward messages if configured
func autoForwardMessage(from string, data *[]byte) error {
	if config.SMTPForwardConfig.Host == "" {
		return nil
	}

	if err := forward(from, *data); err != nil {
		return fmt.Errorf("[forward] error: %w", err)
	}

	logger.Log().Debugf(
		"[forward] message from %s to %s via %s:%d",
		from, config.SMTPForwardConfig.To, config.SMTPForwardConfig.Host, config.SMTPForwardConfig.Port,
	)

	return nil
}

func createForwardingSMTPClient(config config.SMTPForwardConfigStruct, addr string) (*smtp.Client, error) {
	if config.TLS {
		tlsConf := &tls.Config{ServerName: config.Host} // #nosec
		tlsConf.InsecureSkipVerify = config.AllowInsecure

		client, err := dialSMTP(addr, config.Host, true, tlsConf)
		if err != nil {
			return nil, err
		}

		// Set the hostname for HELO/EHLO
		if hostname, err := os.Hostname(); err == nil {
			if err := client.Hello(hostname); err != nil {
				_ = client.Close()
				return nil, fmt.Errorf("error saying HELO/EHLO to %s: %v", addr, err)
			}
		}

		// Note: The caller is responsible for closing the client
		return client, nil
	}

	client, err := dialSMTP(addr, config.Host, false, nil)
	if err != nil {
		return nil, err
	}

	// Set the hostname for HELO/EHLO
	if hostname, err := os.Hostname(); err == nil {
		if err := client.Hello(hostname); err != nil {
			_ = client.Close()
			return nil, fmt.Errorf("error saying HELO/EHLO to %s: %v", addr, err)
		}
	}

	if config.STARTTLS {
		tlsConf := &tls.Config{ServerName: config.Host} // #nosec
		tlsConf.InsecureSkipVerify = config.AllowInsecure

		if err = client.StartTLS(tlsConf); err != nil {
			_ = client.Close()
			return nil, fmt.Errorf("error creating StartTLS config: %v", err)
		}
	}

	// Note: The caller is responsible for closing the client
	return client, nil
}

// Forward will connect to a pre-configured SMTP server and send a message to one or more recipients.
func forward(from string, msg []byte) error {
	addr := fmt.Sprintf("%s:%d", config.SMTPForwardConfig.Host, config.SMTPForwardConfig.Port)

	c, err := createForwardingSMTPClient(config.SMTPForwardConfig, addr)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	auth := forwardAuthFromConfig()

	if auth != nil {
		if err = c.Auth(auth); err != nil {
			return fmt.Errorf("error response to AUTH command: %s", err.Error())
		}
	}

	// Whatever is sent has <CR><LF> line breaks only, and no whitespace before the colon of a header, as the receiving
	// server may read others differently.
	// A <CR> on its own is not changed by the SMTP client, and could end the message for the server.
	msg, _ = tools.NormaliseForSending(msg)

	if config.SMTPForwardConfig.OverrideFrom != "" {
		msg, err = tools.OverrideFromHeader(msg, config.SMTPForwardConfig.OverrideFrom)
		if err != nil {
			return fmt.Errorf("error overriding From header: %s", err.Error())
		}

		// override-from is kept as the parsed address, which is quoted again to be the envelope sender
		from = tools.EnvelopeAddress(&mail.Address{Address: config.SMTPForwardConfig.OverrideFrom})
	}

	// after override-from, so the return-path is the envelope sender
	if config.SMTPForwardConfig.ReturnPath != "" {
		msg, err = setReturnPath(msg, config.SMTPForwardConfig.ReturnPath)
		if err != nil {
			return err
		}

		from = config.SMTPForwardConfig.ReturnPath
	}

	if config.SMTPForwardConfig.SubjectPrefix != "" {
		msg, err = tools.PrefixSubject(msg, config.SMTPForwardConfig.SubjectPrefix)
		if err != nil {
			return fmt.Errorf("error prefixing Subject header: %s", err.Error())
		}
	}

	if from, err = envelopeSender(from); err != nil {
		return err
	}

	if err = c.Mail(from); err != nil {
		return fmt.Errorf("error response to MAIL command: %s", err.Error())
	}

	to := strings.SplitSeq(config.SMTPForwardConfig.To, ",")

	for addr := range to {
		if err = c.Rcpt(addr); err != nil {
			logger.Log().Warnf("error response to RCPT command for %s: %s", addr, err.Error())
			if config.SMTPForwardConfig.ForwardSMTPErrors {
				return errors.WithMessagef(err, "error response to RCPT command for %s", addr)
			}
		}
	}

	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("error response to DATA command: %s", err.Error())
	}

	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("error sending message: %s", err.Error())
	}

	if err := w.Close(); err != nil {
		return fmt.Errorf("error closing connection: %s", err.Error())
	}

	return c.Quit()
}

// setReturnPath replaces any Return-Path header in msg with the given address. Callers
// also use the address as the envelope sender (MAIL FROM), and do so after applying
// override-from, as receiving servers check the envelope sender (SPF / DMARC), not the
// From header. Used for both relaying and forwarding so the two behave the same.
func setReturnPath(msg []byte, returnPath string) ([]byte, error) {
	if tools.HasLineBreak(returnPath) {
		return nil, tools.ErrHeaderLineBreak
	}

	msg, err := tools.RemoveMessageHeaders(msg, []string{"Return-Path"})
	if err != nil {
		return nil, fmt.Errorf("error removing Return-Path header: %s", err.Error())
	}

	return append([]byte("Return-Path: <"+returnPath+">\r\n"), msg...), nil
}

// Return the SMTP forwarding authentication based on config
func forwardAuthFromConfig() smtp.Auth {
	var a smtp.Auth

	if config.SMTPForwardConfig.Auth == "plain" {
		a = smtp.PlainAuth("", config.SMTPForwardConfig.Username, config.SMTPForwardConfig.Password, config.SMTPForwardConfig.Host)
	}

	if config.SMTPForwardConfig.Auth == "login" {
		a = LoginAuth(config.SMTPForwardConfig.Username, config.SMTPForwardConfig.Password)
	}

	if config.SMTPForwardConfig.Auth == "cram-md5" {
		a = smtp.CRAMMD5Auth(config.SMTPForwardConfig.Username, config.SMTPForwardConfig.Secret)
	}

	return a
}
