# Email and SMS in one inbox

Use the same mailbox for a sign-in email, an SMS code and a verification link. Mailpit accepts SMS through a Twilio-compatible endpoint, so an application which already uses Twilio only needs a different base URL. Nothing is sent to Twilio or to a phone. The SMS endpoint is optional. Email-only installations still get the copy buttons.

![Dark and light views of the same inbox with six sample messages and buttons to copy codes and URLs](inbox.png)

## Start a local instance

Follow the [source build instructions](../README.md#test-an-sms-and-an-email) or build the Docker image from this checkout. This example keeps the inbox on the local machine and persists the database in a named volume.

```sh
docker build -t mailpit-local .
docker run --rm --name mailpit-local \
  -p 127.0.0.1:8025:8025 -p 127.0.0.1:1025:1025 \
  -v mailpit-data:/data \
  -e MP_DATABASE=/data/mailpit.db -e MP_ENABLE_SMS=true \
  mailpit-local
```

Open [Mailpit](http://127.0.0.1:8025/). Send email to the SMTP listener on port 1025 or use the HTTP send API. SMS uses port 8025, the same port as the web UI. If you configured a webroot, include it before every API path in this guide.

## Work with the tabs

| Tab | Messages shown |
| --- | --- |
| **All** | Every captured email and SMS, newest first |
| **Email** | SMTP and HTTP email, including mail stored before SMS capture was enabled |
| **SMS** | Messages submitted through the SMS endpoint |

The number beside each tab counts unread messages across that channel, even during a search. Zero badges are hidden. Mailpit remembers the last tab in this browser for each webroot. Switching tabs retains the search term and page size and starts at the first page.

- Search for a phone number, sender or text on **SMS**. Clear the search to see the entire channel.
- **Mark all read** and **Delete all** act on all matching rows across pages. Select individual rows to act on a smaller set.
- The automatic **SMS** tag is editable. Changing a tag leaves the original channel intact. For example, an email tagged SMS still appears under **Email**.
- SMS and email share access, storage and retention limits. A burst of SMS can cause older emails to be pruned.

## Copy codes and links

Click the numeric code or **URL** in a row. A check mark confirms the copy. The row stays unread and Mailpit does not open the link. If the browser denies clipboard access, copy the selected value from the fallback dialog. Use HTTPS or localhost for the browser clipboard API.

Mailpit looks for a single 4–8 digit code near a recognized English or Arabic phrase, such as `Your OTP is 004821` or `رمز التحقق هو ٠٠٤٨٢١`. A body containing just the digits also works. Leading zeroes are preserved and Arabic-Indic and Eastern Arabic-Indic digits become ASCII. Different matching codes suppress the button to avoid picking the wrong one.

The indexer examines the first 1,024 bytes of the subject and up to 32 KiB of decoded body text. For HTML, it uses visible text for codes and includes anchor destinations when looking for the first HTTP or HTTPS URL. URLs longer than 4,096 bytes and URLs with embedded credentials are skipped. The URL button copies the first detected link, which may be different from the link you want in a multi-link email. Hover over it to check the destination.

## Send an SMS from your application

Mailpit implements the [create message](https://www.twilio.com/docs/messaging/api/message-resource#create-a-message-resource) operation of the [Twilio API](https://github.com/twilio/twilio-oai). Keep your code and change the base URL of the Twilio client in your development configuration.

**Node.js**

```js
const client = require("twilio")(accountSid, authToken);
client.api.baseUrl = "http://127.0.0.1:8025";

await client.messages.create({ to: "+15550100", from: "+15550199", body: "Your OTP is 004821." });
```

**Python**

```python
client = Client(account_sid, auth_token)
client.api.base_url = "http://127.0.0.1:8025"

client.messages.create(to="+15550100", from_="+15550199", body="Your OTP is 004821.")
```

**curl**, or any HTTP client

```sh
curl -i http://127.0.0.1:8025/2010-04-01/Accounts/AC00000000000000000000000000000000/Messages.json \
  --data-urlencode 'To=+15550100' \
  --data-urlencode 'From=+15550199' \
  --data-urlencode 'Body=Your OTP is 004821. https://example.test/login'
```

| Form field | Behavior |
| --- | --- |
| `To` | Required. The recipient. |
| `From` | The sender. Required unless `MessagingServiceSid` is set. |
| `MessagingServiceSid` | Shown as the sender if there is no `From`. |
| `Body` | Required. Text of up to 1,600 characters. |
| `MediaUrl`, `ContentSid` | Refused with an error. Mailpit only captures text. |
| Other Twilio fields | Accepted and ignored. Status callbacks are not called, and scheduled messages are captured immediately. |

A captured message returns **201 Created** with a Twilio message resource whose `status` is `queued`. Errors use Twilio's format and error codes, so the SDKs raise their usual exceptions. Only creating a message is supported. To read messages in a test, use Mailpit's API. The returned `sid` is the local part of the message's Message-ID, so `message-id:SM...` finds it.

SMS is stored as a plain-text message with reserved `.invalid` addresses. Capture bypasses automatic SMTP forwarding and outgoing email webhooks.

## Authentication

On a shared instance, use HTTPS and protect the inbox with `--ui-auth-file` or `MP_UI_AUTH_FILE`. Use `--send-api-auth-file` or `MP_SEND_API_AUTH_FILE` for separate HTTP submission credentials. Both the SMS endpoint and `POST /api/v1/send` use these credentials. Without separate send credentials they inherit UI authentication, unless accept-any mode is explicitly enabled. SMTP authentication is configured separately.

Twilio clients always send the Account SID (or API key) and its secret as the username and password. To check them, add that pair to the send API credentials. To accept any pair, use `--send-api-auth-accept-any`. Use made-up values rather than your real Twilio credentials. Without any authentication configured, Mailpit ignores them.

For HTTP Basic authentication, add `--user "$MAILPIT_SEND_USER"` to the submission examples or `--user "$MAILPIT_UI_USER"` to a read request. curl prompts for the password. Treat message summaries as sensitive because they can include codes and signed links.

## Search and automate

```sh
curl -fsSG http://127.0.0.1:8025/api/v1/search \
  --data-urlencode 'query=channel:sms is:unread' \
  --data-urlencode 'limit=10'
```

Use `channel:email` for email, or omit the channel for both. Combine these terms with other [search filters](https://mailpit.axllent.org/docs/usage/search-filters/). For example, `channel:email subject:"Sign in"` selects matching email, while `channel:sms +15550100` searches SMS for the phone number.

The list and search APIs return `messages` with optional fields `SMS` (true for SMS), `OTP` (a string) and `URL` (a string). The top-level `unread` counts the entire inbox, `sms_unread` counts unread SMS and is omitted when zero, and `messages_unread` counts unread results for the current query. For the full schema, open [the local API reference](http://127.0.0.1:8025/api/v1/) or see the [OpenAPI specification](../server/ui/api/v1/openapi.json).

## Upgrading an existing mailbox

New messages are indexed automatically. To populate code and URL buttons for older messages, stop the running instance, back up its database and run the new binary against the same database file.

```sh
./mailpit reindex /path/to/mailpit.db
```

Restart Mailpit with its original database path and `--enable-sms`. Reindexing rebuilds search and preview metadata.
