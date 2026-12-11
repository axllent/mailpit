package config

import (
	"testing"

	"github.com/axllent/mailpit/internal/accounts"
	"github.com/axllent/mailpit/internal/auth"
)

func TestVerifyAccounts(t *testing.T) {
	reset := func() {
		LDAPURL, LDAPDomain, LDAPBaseDN, LDAPAdminGroup, LDAPUserGroup = "", "", "", "", ""
		LDAPCAFile, LDAPSessionLifetime, LDAPStartTLS = "", "", false
		SendAPIAuthAcceptAny = false
		auth.UICredentials, auth.SendAPICredentials = nil, nil
		accounts.Disable()
	}
	t.Cleanup(reset)

	valid := func() {
		reset()
		LDAPURL, LDAPDomain = "ldaps://dc.example.com", "example.com"
		LDAPBaseDN, LDAPAdminGroup = "DC=example,DC=com", "CN=Admins,DC=example,DC=com"
	}

	reset()
	if err := verifyAccounts(); err != nil || accounts.Enabled() {
		t.Errorf("without settings: %v, enabled %v", err, accounts.Enabled())
	}

	valid()
	if err := verifyAccounts(); err != nil || !accounts.Enabled() {
		t.Fatalf("valid settings: %v, enabled %v", err, accounts.Enabled())
	}

	for name, change := range map[string]func(){
		"URL missing":       func() { LDAPURL = "" },
		"UI password file":  func() { _ = auth.SetUIAuth("a:b") },
		"send API password": func() { _ = auth.SetSendAPIAuth("a:b") },
		"send API open":     func() { SendAPIAuthAcceptAny = true },
		"bad lifetime":      func() { LDAPSessionLifetime = "forever" },
		"short lifetime":    func() { LDAPSessionLifetime = "1s" },
		"incomplete":        func() { LDAPAdminGroup = "" },
	} {
		valid()
		change()

		if err := verifyAccounts(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
