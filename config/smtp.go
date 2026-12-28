package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/axllent/mailpit/internal/snakeoil"
	"github.com/axllent/mailpit/internal/tools"
)

type SMTPListener struct {
	Listen  string
	TLSCert string
	TLSKey  string
}

func configureSMTPListeners() error {
	smtp, smtps := SMTP, SMTPS
	if smtp.Listen == "" && smtps.Listen == "" {
		return errors.New("[smtp] at least one of --smtp or --smtps must have a bind address")
	}
	if SMTPRequireTLS && smtps.Listen != "" {
		return errors.New("[smtp] --smtps cannot be combined with --smtp-require-tls")
	}
	if SMTPRequireTLS && SMTPRequireSTARTTLS {
		return errors.New("[smtp] TLS & STARTTLS cannot be required together")
	}
	ephemeral, err := smtp.validate("smtp")
	if err != nil {
		return err
	}
	if _, err := smtps.validate("smtps"); err != nil {
		return err
	}
	if smtp.Listen == smtps.Listen && !ephemeral {
		return errors.New("[smtp] --smtps and --smtp must use different bind addresses")
	}
	if SMTPRequireTLS {
		smtps.Listen, smtp.Listen = smtp.Listen, ""
	}
	if SMTPRequireSTARTTLS && smtp.Listen == "" {
		return errors.New("[smtp] --smtp-require-starttls requires an SMTP listener")
	}
	if (SMTPRequireSTARTTLS || smtp.Listen == "") && SMTPAuthAllowInsecure {
		return errors.New("[smtp] TLS cannot be required with --smtp-auth-allow-insecure")
	}
	if SMTPRequireSTARTTLS && smtp.TLSCert == "" {
		return errors.New("[smtp] STARTTLS cannot be required without an SMTP TLS certificate and key")
	}
	if smtps.Listen != "" && smtps.TLSCert == "" {
		if smtp.TLSCert == "" {
			if SMTPRequireTLS {
				return errors.New("[smtp] --smtp-require-tls requires a TLS certificate and key")
			}
			return errors.New("[smtp] --smtps requires a TLS certificate and key")
		}
		smtps.TLSCert, smtps.TLSKey = smtp.TLSCert, smtp.TLSKey
	}
	if smtp.Listen == "" {
		smtp = SMTPListener{}
	}
	SMTP, SMTPS = smtp, smtps
	SMTPRequireTLS = false
	return nil
}

func (l *SMTPListener) validate(name string) (bool, error) {
	ephemeral := false
	if _, _, socket := tools.UnixSocket(l.Listen); l.Listen != "" && !socket {
		_, port, err := net.SplitHostPort(l.Listen)
		n, portErr := strconv.ParseUint(port, 10, 16)
		if err != nil || portErr != nil {
			return false, fmt.Errorf("[smtp] --%s must be in the format of <ip>:<port>", name)
		}
		ephemeral = n == 0
	}
	if (l.TLSCert == "") != (l.TLSKey == "") {
		return false, fmt.Errorf("[smtp] --%s-tls-cert and --%s-tls-key must be provided together", name, name)
	}
	if l.TLSCert != "" && !strings.HasPrefix(l.TLSCert, "sans:") && !isFile(l.TLSCert) {
		return false, fmt.Errorf("[%s] TLS certificate not found or readable: %s", name, l.TLSCert)
	}
	if l.TLSKey != "" && !strings.HasPrefix(l.TLSKey, "sans:") && !isFile(l.TLSKey) {
		return false, fmt.Errorf("[%s] TLS key not found or readable: %s", name, l.TLSKey)
	}
	return ephemeral, nil
}

func resolveSMTPTLS() error {
	if SMTPS.Listen == "" {
		return SMTP.resolveTLS("smtp")
	}
	if SMTP.Listen == "" || SMTP.TLSCert == "" {
		return SMTPS.resolveTLS("smtps")
	}
	prior := snakeoil.Certificates()
	if err := SMTP.resolveTLS("smtp"); err != nil {
		return err
	}
	if err := SMTPS.resolveTLS("smtps"); err != nil {
		for name, pair := range snakeoil.Certificates() {
			if _, existed := prior[name]; !existed {
				_ = os.Remove(pair.Public)
				_ = os.Remove(pair.Private)
			}
		}
		return err
	}
	return nil
}

func (l *SMTPListener) resolveTLS(name string) error {
	if strings.HasPrefix(l.TLSCert, "sans:") {
		l.TLSCert = snakeoil.Public(l.TLSCert)
		if l.TLSCert == "" {
			return fmt.Errorf("[%s] failed to generate TLS certificate", name)
		}
	} else if l.TLSCert != "" {
		l.TLSCert = filepath.Clean(l.TLSCert)
	}
	if strings.HasPrefix(l.TLSKey, "sans:") {
		l.TLSKey = snakeoil.Private(l.TLSKey)
		if l.TLSKey == "" {
			return fmt.Errorf("[%s] failed to generate TLS key", name)
		}
	} else if l.TLSKey != "" {
		l.TLSKey = filepath.Clean(l.TLSKey)
	}
	return nil
}
