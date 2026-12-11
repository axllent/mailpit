package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/axllent/mailpit/internal/accounts"
	"github.com/axllent/mailpit/internal/auth"
	"github.com/axllent/mailpit/internal/logger"
)

// verifyAccounts validates the Active Directory settings, and enables accounts if there are any.
func verifyAccounts() error {
	accounts.Disable()

	if LDAPURL == "" {
		// a missing URL must not leave Mailpit open to everyone when the rest has been configured
		if LDAPStartTLS || LDAPCAFile != "" || LDAPDomain != "" || LDAPBaseDN != "" ||
			LDAPAdminGroup != "" || LDAPUserGroup != "" || LDAPSessionLifetime != "" {
			return errors.New("[ldap] --ldap-url is required to use the other --ldap options")
		}

		return nil
	}

	if auth.UICredentials != nil {
		return errors.New("[ldap] --ldap-url cannot be used with a UI password file (--ui-auth-file or MP_UI_AUTH)")
	}

	if auth.SendAPICredentials != nil || SendAPIAuthAcceptAny {
		return errors.New("[ldap] --ldap-url cannot be used with send API authentication options, use an access token instead")
	}

	lifetime := accounts.DefaultSessionLifetime
	if LDAPSessionLifetime != "" {
		d, err := time.ParseDuration(LDAPSessionLifetime)
		if err != nil || d < time.Minute || d > 30*24*time.Hour {
			return fmt.Errorf("[ldap] invalid session lifetime %q, expected between 1m and 720h", LDAPSessionLifetime)
		}
		lifetime = d
	}

	caFile := LDAPCAFile
	if caFile != "" {
		caFile = filepath.Clean(caFile)
	}

	directory, err := accounts.NewLDAP(accounts.LDAPConfig{
		URL:        LDAPURL,
		StartTLS:   LDAPStartTLS,
		CAFile:     caFile,
		BaseDN:     LDAPBaseDN,
		Domain:     LDAPDomain,
		AdminGroup: LDAPAdminGroup,
		UserGroup:  LDAPUserGroup,
	})
	if err != nil {
		return fmt.Errorf("[ldap] %w", err)
	}

	accounts.Enable(directory, lifetime)
	logger.Log().Infof("[ldap] enabling Active Directory accounts for %s", LDAPDomain)

	if LDAPUserGroup == "" {
		logger.Log().Info("[ldap] no --ldap-user-group set, only members of the admin group can sign in")
	}

	if Database == "" {
		logger.Log().Warn("[ldap] no --database set, API access tokens will be lost when Mailpit stops")
	}

	if UITLSCert == "" {
		logger.Log().Warn("[ldap] no --ui-tls-cert set, passwords are sent unencrypted unless a proxy in front of Mailpit uses HTTPS")
	}

	return nil
}
