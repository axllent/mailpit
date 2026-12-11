package accounts

import (
	"crypto/tls"
	"encoding/pem"
	"errors"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"
)

const (
	testAdmins  = "CN=Mail Admins,DC=example,DC=com"
	testReaders = "CN=Mail Readers,DC=example,DC=com"
)

// fakeAD is just enough of a domain controller: binds, and searches answered by their filter.
type fakeAD struct {
	// password by bind name
	passwords map[string]string
	// entry DNs by base DN and filter
	results map[string][]string

	mu    sync.Mutex
	binds []string
}

func userSearch(attribute, value string) string {
	return "DC=example,DC=com (&(objectClass=user)(" + attribute + "=" + value + "))"
}

func memberSearch(dn, group string) string {
	return dn + " (memberOf:" + matchingRuleInChain + ":=" + group + ")"
}

// start serves LDAPS and returns an authenticator which trusts the server.
func (f *fakeAD) start(t *testing.T, userGroup string) *LDAP {
	t.Helper()

	// borrow the test certificate of the HTTP test server, which is for 127.0.0.1
	https := httptest.NewTLSServer(nil)
	cert := https.TLS.Certificates[0]
	https.Close()

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()

	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}

	l, err := NewLDAP(LDAPConfig{
		URL:        "ldaps://" + ln.Addr().String(),
		CAFile:     caFile,
		BaseDN:     "DC=example,DC=com",
		Domain:     "example.com",
		AdminGroup: testAdmins,
		UserGroup:  userGroup,
	})
	if err != nil {
		t.Fatal(err)
	}

	return l
}

func (f *fakeAD) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	for {
		p, err := ber.ReadPacket(conn)
		if err != nil {
			return
		}

		id := p.Children[0].Value.(int64)
		op := p.Children[1]

		reply := func(response *ber.Packet) {
			m := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "Message")
			m.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, id, "ID"))
			m.AppendChild(response)
			_, _ = conn.Write(m.Bytes())
		}

		result := func(tag ber.Tag, code int) *ber.Packet {
			r := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tag, nil, "Result")
			r.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, int64(code), "Code"))
			r.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", "DN"))
			r.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", "Message"))
			return r
		}

		switch int(op.Tag) {
		case ldap.ApplicationBindRequest:
			name := op.Children[1].Value.(string)
			f.mu.Lock()
			f.binds = append(f.binds, name)
			f.mu.Unlock()

			code := ldap.LDAPResultInvalidCredentials
			if password, ok := f.passwords[name]; ok && password == op.Children[2].Data.String() {
				code = ldap.LDAPResultSuccess
			}
			reply(result(ldap.ApplicationBindResponse, code))

		case ldap.ApplicationSearchRequest:
			filter, err := ldap.DecompileFilter(op.Children[6])
			if err != nil {
				return
			}

			for _, dn := range f.results[op.Children[0].Value.(string)+" "+filter] {
				entry := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldap.ApplicationSearchResultEntry, nil, "Entry")
				entry.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, dn, "DN"))
				attributes := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "Attributes")

				cn, _, _ := strings.Cut(strings.TrimPrefix(dn, "CN="), ",")
				for name, value := range map[string]string{"sAMAccountName": cn, "displayName": "Name of " + cn} {
					attribute := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "Attribute")
					attribute.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, name, "Type"))
					values := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "Values")
					values.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, value, "Value"))
					attribute.AppendChild(values)
					attributes.AppendChild(attribute)
				}

				entry.AppendChild(attributes)
				reply(entry)
			}
			reply(result(ldap.ApplicationSearchResultDone, ldap.LDAPResultSuccess))

		default:
			return
		}
	}
}

func testDirectory() *fakeAD {
	alice, bob, carol := "CN=alice,DC=example,DC=com", "CN=bob,DC=example,DC=com", "CN=carol,DC=example,DC=com"

	return &fakeAD{
		passwords: map[string]string{
			"alice@example.com": "pw", alice: "pw",
			"bob@example.com": "pw", bob: "pw",
			"carol@example.com": "pw", carol: "pw",
		},
		results: map[string][]string{
			userSearch("sAMAccountName", "alice"):              {alice},
			userSearch("userPrincipalName", "bob@example.com"): {bob},
			userSearch("sAMAccountName", "carol"):              {carol},
			memberSearch(alice, testAdmins):                    {alice},
			memberSearch(bob, testReaders):                     {bob},
		},
	}
}

func TestLDAPAuthenticate(t *testing.T) {
	l := testDirectory().start(t, testReaders)

	for _, tc := range []struct {
		username, name string
		role           Role
	}{
		{"alice", "alice", RoleAdmin},
		{" alice@example.com ", "alice", RoleAdmin},
		{"bob", "bob", RoleReadOnly},
	} {
		id, err := l.Authenticate(tc.username, "pw")
		if err != nil {
			t.Fatalf("%q: %v", tc.username, err)
		}

		if id.Username != tc.name || id.Role != tc.role || id.DisplayName != "Name of "+tc.name {
			t.Errorf("%q: got %+v", tc.username, id)
		}
	}

	if _, err := l.Authenticate("carol", "pw"); !errors.Is(err, ErrNotAuthorized) {
		t.Errorf("user in no group: %v", err)
	}

	if _, err := l.Authenticate("alice", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong password: %v", err)
	}
}

func TestLDAPWithoutUserGroup(t *testing.T) {
	l := testDirectory().start(t, "")

	if _, err := l.Authenticate("bob", "pw"); !errors.Is(err, ErrNotAuthorized) {
		t.Errorf("only admins may sign in without a user group: %v", err)
	}
}

func TestLDAPRefusesWithoutBinding(t *testing.T) {
	f := testDirectory()
	l := f.start(t, testReaders)

	for _, tc := range [][2]string{
		{"alice", ""}, // would be an anonymous bind
		{"", "pw"},
		{`OTHER\alice`, "pw"},
		{"alice", strings.Repeat("x", maxCredentialLength+1)},
	} {
		if _, err := l.Authenticate(tc[0], tc[1]); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%q: %v", tc[0], err)
		}
	}

	if len(f.binds) != 0 {
		t.Errorf("the server was asked: %v", f.binds)
	}
}

// The groups given out must be those of the account whose password was entered.
func TestLDAPConfirmsTheFoundAccount(t *testing.T) {
	f := testDirectory()
	// "mallory" signs in with a name which finds alice's entry, but does not know alice's password
	f.passwords["alice@example.com"] = "mallory"
	l := f.start(t, testReaders)

	if _, err := l.Authenticate("alice", "mallory"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("got %v", err)
	}

	if !slices.Contains(f.binds, "CN=alice,DC=example,DC=com") {
		t.Errorf("the found entry was not confirmed: %v", f.binds)
	}
}

func TestLDAPFilterIsEscaped(t *testing.T) {
	f := testDirectory()
	f.passwords["*@example.com"] = "pw"
	l := f.start(t, testReaders)

	if _, err := l.Authenticate("*", "pw"); !errors.Is(err, ErrNotAuthorized) {
		t.Errorf("a wildcard username matched: %v", err)
	}
}

func TestLDAPUnavailable(t *testing.T) {
	f := testDirectory()
	l := f.start(t, testReaders)

	// the certificate is not trusted without the CA file
	l.tls.RootCAs = nil
	if _, err := l.Authenticate("alice", "pw"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("untrusted certificate: %v", err)
	}

	if len(f.binds) != 0 {
		t.Error("a password was sent to an untrusted server")
	}
}

func TestNewLDAPValidation(t *testing.T) {
	valid := LDAPConfig{URL: "ldaps://dc.example.com", BaseDN: "DC=example,DC=com", Domain: "example.com", AdminGroup: testAdmins}

	if _, err := NewLDAP(valid); err != nil {
		t.Fatal(err)
	}

	for name, change := range map[string]func(*LDAPConfig){
		"unencrypted":         func(c *LDAPConfig) { c.URL = "ldap://dc.example.com" },
		"other scheme":        func(c *LDAPConfig) { c.URL = "http://dc.example.com" },
		"no host":             func(c *LDAPConfig) { c.URL = "dc.example.com" },
		"ldaps with starttls": func(c *LDAPConfig) { c.StartTLS = true },
		"no domain":           func(c *LDAPConfig) { c.Domain = "" },
		"no base DN":          func(c *LDAPConfig) { c.BaseDN = "" },
		"no admin group":      func(c *LDAPConfig) { c.AdminGroup = "" },
		"bad user group":      func(c *LDAPConfig) { c.UserGroup = "Readers" },
		"missing CA file":     func(c *LDAPConfig) { c.CAFile = "/nonexistent" },
	} {
		c := valid
		change(&c)

		if _, err := NewLDAP(c); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
