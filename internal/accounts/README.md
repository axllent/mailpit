# Accounts (Active Directory)

With an Active Directory configured, people sign in to the web UI with their directory username and password, and
programs use the API with access tokens which administrators manage. Without `--ldap-url` nothing changes.

Everyone sees the same mailbox. What differs is what they may do:

| Role      | Who                                 | May                                                               |
| --------- | ----------------------------------- | ----------------------------------------------------------------- |
| Admin     | Members of `--ldap-admin-group`     | Everything, including delete, tag, release, send and manage tokens |
| Read-only | Members of `--ldap-user-group`      | View, search, download and run checks. Opening a message marks it read |
| None      | Everyone else                       | Cannot sign in                                                    |

## Configuration

```shell
mailpit \
  --database /data/mailpit.db \
  --ui-tls-cert cert.pem --ui-tls-key key.pem \
  --ldap-url ldaps://dc1.example.com \
  --ldap-domain example.com \
  --ldap-base-dn "DC=example,DC=com" \
  --ldap-admin-group "CN=Mailpit Admins,OU=Groups,DC=example,DC=com" \
  --ldap-user-group "CN=Mailpit Users,OU=Groups,DC=example,DC=com"
```

| Flag                      | Environment variable       | Description                                                  |
| ------------------------- | -------------------------- | ------------------------------------------------------------ |
| `--ldap-url`              | `MP_LDAP_URL`              | `ldaps://host[:port]`, or `ldap://host[:port]` with StartTLS |
| `--ldap-starttls`         | `MP_LDAP_STARTTLS`         | Use StartTLS (required for `ldap://`)                        |
| `--ldap-ca-file`          | `MP_LDAP_CA_FILE`          | PEM file to verify the domain controller, if not a public CA |
| `--ldap-domain`           | `MP_LDAP_DOMAIN`           | DNS name of the domain                                       |
| `--ldap-base-dn`          | `MP_LDAP_BASE_DN`          | Where users are searched for                                 |
| `--ldap-admin-group`      | `MP_LDAP_ADMIN_GROUP`      | DN of the administrator group (required)                     |
| `--ldap-user-group`       | `MP_LDAP_USER_GROUP`       | DN of the read-only group (optional)                         |
| `--ldap-session-lifetime` | `MP_LDAP_SESSION_LIFETIME` | How long a sign-in lasts, `1m` to `720h` (default `8h`)      |

No service account is needed: Mailpit binds as the person signing in. Users enter their username (`jsmith`) or user
principal name (`jsmith@example.com`), not `DOMAIN\jsmith`. Nested group membership counts. A user's _primary_ group
(usually "Domain Users") does not, so use another group.

Accounts cannot be combined with `--ui-auth-file` or the send API authentication options, Mailpit will not start.

## API access tokens

An administrator creates and revokes tokens in the web UI (the key icon at the bottom of the sidebar). A token is
shown once, is either read-only or admin, and can expire.

```shell
curl -H "Authorization: Bearer mpt_..." https://mailpit.example.com/api/v1/messages
```

- Sending (`/api/v1/send`) needs an admin token. The token name is recorded as the message username.
- The integrated Prometheus `/metrics` endpoint needs a token too (a read-only one is enough).
- `mailpit dump --http` takes `--token`, or the `MP_API_TOKEN` environment variable.
- Tokens cannot be used to manage tokens.

## Things to know

- **Not covered:** SMTP and POP3 keep their own password files, so anyone with a POP3 password can still read and
  delete mail. A separate Prometheus listener stays unauthenticated.
- **Use `--database`**, otherwise tokens are lost when Mailpit stops.
- **Use HTTPS**, either `--ui-tls-cert` or a proxy in front of Mailpit. A proxy must pass on the `Host` header.
- **Changes in the directory** (a removed or disabled user) take effect when the session expires or Mailpit restarts.
  Tokens stay valid until they expire or are revoked, whoever created them.
- **Sessions are kept in memory**, so a restart signs everyone out, and several instances need sticky sessions.
- **Failed sign-ins are limited** to 5 per username and 30 per client address in 15 minutes. Behind a proxy every
  client has the proxy's address. A user who signs in by both username and a different user principal name is counted
  separately for each, so set the domain's lockout threshold above 10 if the sign-in page must never lock accounts.
