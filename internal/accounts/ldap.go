package accounts

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/axllent/mailpit/internal/logger"
	"github.com/go-ldap/ldap/v3"
)

var (
	// ErrInvalidCredentials is returned for a wrong username or password (or an account which may not sign in).
	ErrInvalidCredentials = errors.New("invalid username or password")
	// ErrNotAuthorized is returned for a correct password of a user who is in neither of the groups.
	ErrNotAuthorized = errors.New("your account does not have access to Mailpit")
	// ErrUnavailable is returned if the directory could not be asked.
	ErrUnavailable = errors.New("the directory server is unavailable")
)

const (
	// ldapTimeout is the longest to wait for the directory server, for a connection and for each request.
	ldapTimeout = 10 * time.Second

	// maxCredentialLength is the longest username or password which is sent to the directory.
	maxCredentialLength = 1024

	// matchingRuleInChain is the Active Directory matching rule which follows nested group membership.
	matchingRuleInChain = "1.2.840.113556.1.4.1941"
)

// LDAPConfig is the Active Directory configuration.
type LDAPConfig struct {
	// URL of a domain controller, eg: ldaps://dc.example.com or ldap://dc.example.com (requires StartTLS).
	URL string
	// StartTLS upgrades an ldap:// connection to TLS.
	StartTLS bool
	// CAFile is an optional PEM file of certificate authorities to trust instead of the system ones.
	CAFile string
	// BaseDN is where users are searched for, eg: DC=example,DC=com.
	BaseDN string
	// Domain is the DNS name of the domain, added to a username to sign in, eg: example.com.
	Domain string
	// AdminGroup is the DN of the group whose members are administrators.
	AdminGroup string
	// UserGroup is the optional DN of the group whose members have read-only access.
	UserGroup string
}

// LDAP authenticates users against Active Directory.
type LDAP struct {
	config LDAPConfig
	tls    *tls.Config
}

// NewLDAP checks the configuration and returns an authenticator. It does not connect to the server.
func NewLDAP(c LDAPConfig) (*LDAP, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" {
		return nil, errors.New("the LDAP URL must be in the format ldaps://host[:port] or ldap://host[:port]")
	}

	switch u.Scheme {
	case "ldaps":
		if c.StartTLS {
			return nil, errors.New("StartTLS cannot be used with an ldaps:// URL")
		}
	case "ldap":
		// passwords are never sent unencrypted
		if !c.StartTLS {
			return nil, errors.New("an ldap:// URL requires StartTLS, or use ldaps://")
		}
	default:
		return nil, errors.New("the LDAP URL must start with ldaps:// or ldap://")
	}

	if c.Domain == "" || strings.ContainsAny(c.Domain, `@\ `) {
		return nil, errors.New("the domain is required, eg: example.com")
	}

	if err := checkDN("base DN", c.BaseDN); err != nil {
		return nil, err
	}

	if err := checkDN("admin group DN", c.AdminGroup); err != nil {
		return nil, err
	}

	if c.UserGroup != "" {
		if err := checkDN("user group DN", c.UserGroup); err != nil {
			return nil, err
		}
	}

	tlsConfig := &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}

	if c.CAFile != "" {
		b, err := os.ReadFile(c.CAFile)
		if err != nil {
			return nil, fmt.Errorf("cannot read the CA file: %w", err)
		}

		tlsConfig.RootCAs = x509.NewCertPool()
		if !tlsConfig.RootCAs.AppendCertsFromPEM(b) {
			return nil, fmt.Errorf("no certificates found in %s", c.CAFile)
		}
	}

	return &LDAP{config: c, tls: tlsConfig}, nil
}

func checkDN(name, dn string) error {
	parsed, err := ldap.ParseDN(dn)
	if err != nil || len(parsed.RDNs) == 0 {
		return fmt.Errorf("the %s is required and must be a distinguished name", name)
	}

	return nil
}

// loginName returns the userPrincipalName to bind with, and the sAMAccountName which that name refers to if no
// account has it as an explicit userPrincipalName (empty if it can not refer to an account of this domain).
func (l *LDAP) loginName(username string) (upn, account string, err error) {
	username = strings.TrimSpace(username)

	// DOMAIN\user is not accepted, as the domain may be a different (trusted) one with a user of the same name
	if username == "" || len(username) > maxCredentialLength || strings.Contains(username, `\`) {
		return "", "", ErrInvalidCredentials
	}

	name, suffix, found := strings.Cut(username, "@")
	if !found {
		return username + "@" + l.config.Domain, username, nil
	}

	if strings.EqualFold(suffix, l.config.Domain) {
		return username, name, nil
	}

	return username, "", nil
}

// Authenticate checks the password of a user with the directory, and returns their identity and role.
func (l *LDAP) Authenticate(username, password string) (Identity, error) {
	// A simple bind with an empty password is an anonymous bind, which succeeds whatever the username.
	if password == "" || len(password) > maxCredentialLength {
		return Identity{}, ErrInvalidCredentials
	}

	upn, account, err := l.loginName(username)
	if err != nil {
		return Identity{}, err
	}

	conn, err := l.connect()
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = conn.Close() }()

	if err := bind(conn, upn, password); err != nil {
		return Identity{}, err
	}

	entry, err := l.findUser(conn, upn, account)
	if err != nil {
		return Identity{}, err
	}

	// Active Directory resolves a bind name in more ways than the search above, so confirm that the password
	// belongs to the entry which was found, before giving out its group memberships.
	if err := bind(conn, entry.DN, password); err != nil {
		return Identity{}, err
	}

	role, err := l.role(conn, entry.DN)
	if err != nil {
		return Identity{}, err
	}

	name := entry.GetAttributeValue("sAMAccountName")
	if name == "" {
		name = upn
	}

	return Identity{Username: name, DisplayName: entry.GetAttributeValue("displayName"), Role: role}, nil
}

func (l *LDAP) connect() (*ldap.Conn, error) {
	conn, err := ldap.DialURL(l.config.URL,
		ldap.DialWithDialer(&net.Dialer{Timeout: ldapTimeout}),
		ldap.DialWithTLSConfig(l.tls.Clone()),
	)
	if err != nil {
		return nil, err
	}

	conn.SetTimeout(ldapTimeout)

	if l.config.StartTLS {
		if err := conn.StartTLS(l.tls.Clone()); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}

	return conn, nil
}

func bind(conn *ldap.Conn, name, password string) error {
	err := conn.Bind(name, password)
	if err == nil {
		return nil
	}

	if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
		// Active Directory says why in the message, eg: "data 775" is a locked account
		logger.Log().Debugf("[accounts] bind refused for %q: %s", name, err.Error())
		return ErrInvalidCredentials
	}

	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

// findUser returns the entry of the user who bound as upn, looking for it in the order Active Directory does.
func (l *LDAP) findUser(conn *ldap.Conn, upn, account string) (*ldap.Entry, error) {
	filters := []string{"(&(objectClass=user)(userPrincipalName=" + ldap.EscapeFilter(upn) + "))"}
	if account != "" {
		filters = append(filters, "(&(objectClass=user)(sAMAccountName="+ldap.EscapeFilter(account)+"))")
	}

	for _, filter := range filters {
		res, err := conn.Search(ldap.NewSearchRequest(
			l.config.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, int(ldapTimeout.Seconds()), false,
			filter, []string{"sAMAccountName", "displayName"}, nil,
		))
		if err != nil {
			return nil, fmt.Errorf("%w: searching for user: %w", ErrUnavailable, err)
		}

		switch len(res.Entries) {
		case 0:
			continue
		case 1:
			return res.Entries[0], nil
		default:
			return nil, fmt.Errorf("%w: more than one account matches %q", ErrUnavailable, upn)
		}
	}

	logger.Log().Warnf("[accounts] %q signed in but was not found under the base DN %q", upn, l.config.BaseDN)

	return nil, ErrNotAuthorized
}

func (l *LDAP) role(conn *ldap.Conn, userDN string) (Role, error) {
	groups := []struct {
		dn   string
		role Role
	}{
		{l.config.AdminGroup, RoleAdmin},
		{l.config.UserGroup, RoleReadOnly},
	}

	for _, g := range groups {
		if g.dn == "" {
			continue
		}

		res, err := conn.Search(ldap.NewSearchRequest(
			userDN, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, int(ldapTimeout.Seconds()), false,
			"(memberOf:"+matchingRuleInChain+":="+ldap.EscapeFilter(g.dn)+")", []string{"1.1"}, nil,
		))
		if err != nil {
			return "", fmt.Errorf("%w: checking group membership: %w", ErrUnavailable, err)
		}

		if len(res.Entries) > 0 {
			return g.role, nil
		}
	}

	return "", ErrNotAuthorized
}
