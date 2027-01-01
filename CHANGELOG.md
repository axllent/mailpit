# Changelog

Notable changes to Mailpit will be documented in this file.

## [v1.35.2]

### Security
- Limit the length of media types which are parsed (GHSA-g83v-5h2j-79m9)
- Limit the work of testing the CSS of HTML checks (GHSA-hcqq-3p5j-gmg4)

### Feature
- Light/dark mode toggle for HTML email previews ([#828](https://github.com/axllent/mailpit/issues/828))
- Use the light/dark mode of the preview in HTML screenshots ([#828](https://github.com/axllent/mailpit/issues/828))

### Chore
- Sign release container images with keyless Cosign ([#819](https://github.com/axllent/mailpit/issues/819))
- Clarify SMTP STARTTLS and implicit TLS options
- Update Go dependencies
- Update node dependencies
- Update Github Actions dependencies

### Fix
- Refuse unknown keys in the SMTP relay and forward configuration ([#822](https://github.com/axllent/mailpit/issues/822))
- Do not read compiled recipient regexps from the relay configuration
- Return error on invalid larger:/smaller: sizes instead of text-searching them ([#824](https://github.com/axllent/mailpit/issues/824))
- Refuse searches with a missing before: or after: date
- Include responsive images in HTML screenshots
- Update the auto theme when the OS switches between light and dark
- Screenshot delay in Safari and altered image addresses
- Include inline background images in HTML screenshots


## [v1.35.1]

### Security
- Limit the size of rewritten proxied stylesheets (GHSA-9m8h-fcwh-x67p)

### Fix
- Limit the styles which merging CSS adds to the elements in HTML checks
- Limit how deeply message parts are nested and what linking inline images adds
- Refuse searches with terms which cannot be understood
- Limit how many plus-address tags of a message are looked at
- Quote the envelope sender of relayed and forwarded messages
- Do not keep a second copy of each message while it waits to be stored
- Only end message data with <CR><LF>.<CR><LF>
- Make the temporary database readable only by its user
- Limit SMTP connections from one address to 100
- Limit POP3 connections from one address to 100
- Forget a login made before STARTTLS
- Only offer PLAIN and LOGIN SMTP authentication inside TLS
- Do not log SMTP login credentials in verbose mode
- Do not hold up proxy requests while parsing message HTML for assets
- Only check http and https links in the HTML link check
- Close the SMTP listener when the server is closed or shut down
- Quote the override-from address when the From header is rewritten
- Normalise a long run of bare CRs in a message body in linear time
- Remove meta refresh tags from HTML which starts with a UTF-16 BOM
- Do not write dumped messages through a symlink
- Fold long headers which are set when a message is changed
- Normalise the line breaks of ingested messages before sending
- Do not remove what is not a socket at the unix socket path


## [v1.35.0]

### Feature
- Add Markdown export to HTML Check tab ([#784](https://github.com/axllent/mailpit/issues/784))
- Record TLS and authentication in the Received header ([#785](https://github.com/axllent/mailpit/issues/785))

### Chore
- Prune messages in batches of 250 per transaction ([#783](https://github.com/axllent/mailpit/issues/783))
- Update Go dependencies
- Update node dependencies
- Update Github Actions dependencies

### Fix
- Resume WebSocket search refreshes after a failed request ([#782](https://github.com/axllent/mailpit/issues/782))
- Refuse form submissions to the API and from the rendered email HTML
- Refuse a second MAIL while an SMTP transaction is open ([#787](https://github.com/axllent/mailpit/issues/787))
- Correct sidebar tag matching ([#796](https://github.com/axllent/mailpit/issues/796))
- Do not send TLS session tickets to SMTP clients by default ([#786](https://github.com/axllent/mailpit/issues/786))

### Test
- Check that TLS session tickets are disabled by default ([#785](https://github.com/axllent/mailpit/issues/785))


## [v1.34.1]

### Security
- Stop remote stylesheet bookkeeping once the download budget is spent
- Harden the message screenshot iframe

### Feature
- Display JSON-LD structured data in the message view

### Chore
- Update Go dependencies
- Update node dependencies
- Update Github Actions dependencies

### API
- Replace go-swagger with a generated OpenAPI 3.1 specification

### Fix
- Preserve html element attributes in message screenshots ([#777](https://github.com/axllent/mailpit/issues/777))
- Match and send the parsed address when auto-relaying
- Respect start & limit URL parameters when loading search results
- Send the time zone when loading more search results in the sidebar ([#781](https://github.com/axllent/mailpit/issues/781))
- Match and send the parsed address when auto-relaying
- Limit the size, concurrency and memory use of HTML checks
- Bound the link check result cache


## [v1.34.0]

### Chore
- Reduce CPU cost of message ingestion ([#771](https://github.com/axllent/mailpit/issues/771))
- Recover from panics in SMTP sessions
- Use the SpamAssassin server's required score to decide what is spam
- Limit the HTML parsing of the embedded message view
- Refuse to render HTML over 10 MiB in the message view
- Limit how many bytes of messages are stored at once
- Treat a bare CR in headers as text, as Go and Postfix do
- Stop the storage background goroutines before re-initialising
- Limit the terms of a search and the memory a search holds
- Cache host names of SMTP clients for a short time
- Lower the size limit of proxied images and fonts to 10 MiB
- Limit the size of the messages a websocket client can send
- Remove deprecated flags and environment settings
- Validate relay and forward ports and return-path at startup
- Update Go dependencies
- Update node dependencies
- Update Github Actions dependencies

### Fix
- Make field searches case-insensitive for non-ASCII characters
- Show the current UTC offset in the timezone setting ([#773](https://github.com/axllent/mailpit/issues/773))
- Make dump paging and failure handling fail closed
- Make credential loading and matching fail closed
- Harden the HTML checker against slow and concurrent input
- Bound and clean up link checking
- Stop log messages injecting terminal control sequences
- Silence the logger once for the POP3 tests
- Correct POP3 TOP and dot-stuffing, and harden connection handling
- Make the database last-action time safe for concurrent use
- Limit the number of tags on a message to 100
- Bound the Prometheus tag series and harden the metrics server
- Harden the Rspamd integration
- Harden the snakeoil self-signed certificate generator
- Harden the SpamAssassin integration
- Reuse webhook connections to prevent dropped webhooks under load ([#772](https://github.com/axllent/mailpit/issues/772))
- Prevent SMTP crash on unparseable media type with RFC 2231 parameter (GHSA-v887-64wg-qqc9)
- Stop the version lookup blocking requests and fix its backoff
- Stop EXIF rotation copying large images and limit thumbnail decodes
- Limit the size of progressive JPEGs that are thumbnailed
- Remove List-Unsubscribe comments in a single pass and limit its length
- Locate message headers by position when rewriting them
- Use the text part for the snippet when the HTML has no text
- Keep text that is the same as a skipped element's name
- Trim truncated tags and stop PrepareSocket removing files
- Make --smtp-strict-rfc-headers cover all non-CRLF header line breaks
- Reduce the cost of HTML redirect stripping and text snippets
- Set the start time when the stats package loads
- Stream the message to Postmark without copying it
- Stop thumbnails for requests whose client has gone
- Reject messages with unreadable headers permanently
- Send only CRLF line breaks when relaying, and keep the stored body
- Remove whitespace before the colon of header names
- Handle more IDs than SQLite has placeholders for
- Tell the web UI about every message a search deleted
- Do not fail searches for sizes beyond what a database can compare
- Look up the client's host name without holding up other connections
- Time out TLS clients who never start the handshake
- Limit how much memory messages being received can use
- Make SMTP Shutdown wait for the open sessions
- Give relaying and forwarding time limits
- End the transaction when a MAIL command is refused
- Close the connections the proxy opens to fetch assets
- Allow sending messages through the API over a Unix socket
- Limit the cost of proxying a stylesheet
- Limit and cache the SpamAssassin checks of messages
- Make the Chaos settings and the HTML preview route safe for concurrent use
- Release a message to the addresses which were checked
- Rewrite the inline image links of a message in a single pass
- Limit the memory used by messages sent through the API
- Reject invalid integer environment variables instead of using 0
- Use the default sender when ingesting messages without a From address
- Reject --max-age values too large to calculate the prune cutoff
- Apply the return-path option to forwarded and auto-relayed messages
- Keep the quotes of an address in the sender and recipients which are sent
- Give the sendmail command and ingest time limits when sending
- Send the messages of the sendmail command with CR LF line breaks
- Reject line breaks in the From address of the send API
- Resolve proxied CSS assets after redirects ([#774](https://github.com/axllent/mailpit/issues/774))
- Preserve inline data URLs in proxied CSS ([#776](https://github.com/axllent/mailpit/issues/776))
- Encode screenshot proxy query parameters ([#775](https://github.com/axllent/mailpit/issues/775))
- Send PLAIN credentials when relaying or forwarding over implicit TLS
- Hold progressive JPEGs with skipped bytes to the progressive limit
- End the SMTP transaction when a message is refused
- Do not crash when reindexing an empty database
- Return an error when parsing a message for the envelope cache panics
- Give the readyz probe a time limit


## [v1.33.1]

### Chore
- Resolve the `latest` message ID in a single helper
- Update Go dependencies
- Update node dependencies

### Fix
- Parse address headers with non-UTF-8 display names ([#763](https://github.com/axllent/mailpit/issues/763))
- Append missing recipients to an existing Bcc header
- Keep address parsing strict when decoding non-UTF-8 display names
- Guard against an empty Sender address list when releasing a message
- Reject messages that cannot be parsed instead of discarding them silently ([#764](https://github.com/axllent/mailpit/issues/764))
- Return 400 for an invalid DELETE /api/v1/messages body ([#766](https://github.com/axllent/mailpit/issues/766))
- Decode RFC 2231 attachment file names in non-UTF-8 charsets ([#767](https://github.com/axllent/mailpit/issues/767))
- Accept `latest` as the ID in the release and thumbnail endpoints ([#768](https://github.com/axllent/mailpit/issues/768))
- Limit the number & total size of remote stylesheets fetched by HTML check (Kiseob Hong @Minerv4)

### Test
- Enhance thumbnail tests for `latest` ID handling and add empty case


## [v1.33.0]

### Feature
- Add optional Subject prefix for SMTP relay & forward ([#755](https://github.com/axllent/mailpit/issues/755))
- Add optional Rspamd integration for spam checking

### Chore
- Implement dynamic check tabs for HTML, Link, and Spam checks in message view
- Update Go dependencies
- Update node dependencies
- Update Github Actions dependencies

### Fix
- Limit envelope cache to messages with images and bound its memory ([#754](https://github.com/axllent/mailpit/issues/754))
- Negated size and date searches miss or duplicate boundary messages ([#757](https://github.com/axllent/mailpit/issues/757))
- Detect a link at the very start of a text/plain body in link check ([#759](https://github.com/axllent/mailpit/issues/759))
- Detect a link at the very start of a text/plain body in Mailpit UI
- Allow downloads from links in the HTML message preview ([#760](https://github.com/axllent/mailpit/issues/760))


## [v1.32.0]

### Security
- Strip base and meta refresh tags from /view/{ID}.html output
- Replace goexif with minimal EXIF orientation reader (GHSA-379p-g4f4-hq5h)

### Feature
- Autocomplete search suggestions and history ([#745](https://github.com/axllent/mailpit/issues/745))
- Open received email when clicking a browser notification ([#747](https://github.com/axllent/mailpit/issues/747))

### Chore
- Add composite index on message_tags (ID, TagID) to keep inserts fast as the mailbox grows ([#750](https://github.com/axllent/mailpit/issues/750))
- Limit concurrent SMTP, POP3 and HTTP connections to 1000 each
- Reject EXIF IFD0 offsets that overlap the TIFF header
- Update Go dependencies
- Update node dependencies

### Fix
- Resolve data races in mailbox stats broadcast, logger init and SMTP MaxRecipients

### Test
- Add JS tests for search suggestions and HTML sanitising
- Add e2e Playwright UI testing
- Add maximal APP1 and fill-byte cases for EXIF orientation reader


## [v1.31.6]

### Fix
- Remove expired envelope cache entries and clear them on auto-prune ([#748](https://github.com/axllent/mailpit/issues/748))


## [v1.31.5]

### Chore
- Add gosec #nosec annotations and set explicit Content-Type on error responses
- Update Go dependencies
- Update node dependencies

### Fix
- Escape `_` and `%` in search terms so they match literally ([#742](https://github.com/axllent/mailpit/issues/742))
- Match `&` and `\` in address searches ([#743](https://github.com/axllent/mailpit/issues/743))
- Validate AUTH parameter in MAIL FROM command ([#744](https://github.com/axllent/mailpit/issues/744))
- MAIL FROM parameters must be space-separated per RFC 5321

### Test
- Include additional tests for MAIL FROM parameters


## [v1.31.4]

### Fix
- Prevent duplicate messages from being added in websocket handlers ([#737](https://github.com/axllent/mailpit/issues/737))
- Set hostname for HELO/EHLO in SMTP client creation ([#738](https://github.com/axllent/mailpit/issues/738))


## [v1.31.3]

### Chore
- Limit maximum MIME parts parsed per message to 500
- Refactor regex usage for string cleaning and normalization
- Optimize envelope parsing by using a shared parser instance
- Optimize message summary construction by eliminating JSON round-trip
- Replace bytes.ToLower with containsFold for case-insensitive tag matching
- Replace inline regex for leading whitespace with a package-level variable
- Symlink sendmail to Mailpit in Docker image ([#736](https://github.com/axllent/mailpit/issues/736))
- Update Go dependencies
- Update node dependencies
- Update GitHub Actions dependencies


## [v1.31.2]

### Security
- Bound thumbnail decode to single frame (GHSA-2vgv-6hcp-mf43)

### Feature
- Add major version tag for Docker images in workflow ([#734](https://github.com/axllent/mailpit/issues/734))

### Chore
- Improve message rendering performance with envelope caching
- Update Go dependencies
- Update node dependencies
- Update caniemail test database

### Fix
- Re-quote local-parts in API JSON responses ([#732](https://github.com/axllent/mailpit/issues/732))


## [v1.31.1]

### Security
- Add --allowed-hosts flag to mitigate DNS rebinding against the API

### Chore
- Update Go dependencies
- Update node dependencies
- Update Github Actions

### Fix
- Block Azure WireServer, IPv4-translated prefix and additional reserved ranges in SSRF deny-list
- Pass line-boundary state to drainData to prevent SMTP desync
- Allow SP inside quoted local-parts per RFC 5321 ([#731](https://github.com/axllent/mailpit/issues/731))
- Bound header-rewrite scanner to header block and fail closed on missing header
- Prevent quadratic CPU in proxy CSS rewriter via O(1) asset dedup


## [v1.31.0]

### Feature
- Add deep dark theme ([#728](https://github.com/axllent/mailpit/issues/728))
- Add debounced search refresh for filtered views on new messages

### Chore
- Make read/unread message state clearly distinguishable (WCAG AA)
- Add accessible names to icon-only buttons and fix sender tag mismatch
- Update Go dependencies
- Update node dependencies
- Update caniemail test database
- Update GitHub Actions

### Fix
- Include all IANA special-use IPv4 ranges in IsInternalIP check
- Prevent SMTP command injection via drainData fragment-boundary bypass
- Validate Send API custom header keys per RFC 5322


## [v1.30.7]

### Chore
- Add software license information ([#724](https://github.com/axllent/mailpit/issues/724))
- Update Go dependencies
- Update node dependencies
- Update GitHub Actions dependencies

### Fix
- Database lock when delete request contains duplicate IDs ([#723](https://github.com/axllent/mailpit/issues/723))

### Test
- Add tests for requests containing duplicate & invalid IDs


## [v1.30.6]

### Security
- Implement POP3 failed login tracking and disconnect after multiple attempts
- Redact POP3 password in debug logs to prevent credential exposure
- Prevent WebSocket CORS origin check bypass via percent-encoded path (GHSA-8r62-w5wh-fc5m)

### Chore
- Add ReadHeaderTimeout to HTTP server configuration
- Update node dependencies
- Update Go dependencies
- Update caniemail database
- Update Github Actions dependencies

### Fix
- Prevent protocol desynchronization by draining oversized message data
- Prevent marking already deleted POP messages for deletion
- Ensure deleted POP3 messages are excluded from LIST and STAT commands
- Update content type handling for attachments to ensure proper file downloads
- Sanitise active Content-Type in attachment downloads
- Escape file names in Content-Disposition header for thumbnail responses
- Allow passwords with spaces in POP3 authentication
- Implement dot-stuffing for TOP commands in POP3 server
- Correct order of setting headers and writing HTTP error response
- Handle client disconnection during DATA read with appropriate logging in SMTPD server ([#721](https://github.com/axllent/mailpit/issues/721))

### Test
- Add brute force POP3 login protection test
- Add more WebSocket CORS tests
- Enhance CORS middleware tests for HTML preview route handling


## [v1.30.5]

### Security
- Prevent SMTP DATA line exceeding MaxSize (GHSA-r553-m4fv-5v97)

### Chore
- Update Go dependencies
- Update node dependencies


## [v1.30.4]

### Security
- Reject oversized image dimensions in thumbnail handler before full decode (GHSA-75mr-qw9x-3r39)
- Enforce command line length limits in SMTP and POP3 handlers (GHSA-w878-pj84-3j5v)

### Chore
- Update Github Actions
- Refactor browser storage settings for consistency ([#715](https://github.com/axllent/mailpit/issues/715))
- Update Go dependencies
- Update node dependencies
- Update caniemail test database
- Update Github Action requirements

### Fix
- Exclude supported clients in HTML check results ([#716](https://github.com/axllent/mailpit/issues/716))


## [v1.30.3]

### Feature
- Add link check rate limiting and caching mechanism

### Chore
- Update Go dependencies
- Update node dependencies

### Fix
- Correctly parse after/before datetimes with timestamp in search query ([#704](https://github.com/axllent/mailpit/issues/704))
- Update Swagger response definitions for MessageHeadersResponse ([#703](https://github.com/axllent/mailpit/issues/703))
- Refactor Web UI configuration definitions in Swagger documentation
- Handle MaxBytesError in SendMessageHandler and return JSON error response


## [v1.30.2]

### Security
- Fix incomplete SSRF protection in IsInternalIP() detection for IPv6 transition mechanisms (GHSA-w4mc-hhc6-xp28)

### Feature
- Add wait support to readyz ([#697](https://github.com/axllent/mailpit/issues/697))

### Chore
- Compress websocket messages once per broadcast to improve performance ([#695](https://github.com/axllent/mailpit/issues/695))
- Toggle websocket compression using HTTP compression setting
- Update Github Actions  dependencies
- Update Go dependencies
- Update node dependencies

### Fix
- Adjust header setting order in error response functions ([#699](https://github.com/axllent/mailpit/issues/699))

### Test
- Add readyz tests


## [v1.30.1]

### Security
- Extend request body size cap to all JSON API endpoints (GHSA-28pq-6qxg-wg5r)
- Pin Github Actions workflow versions using full commit SHA
- Do not use npm cache to prevent cache poisoning
- Disable GitHub Actions credential persistence for checkout steps

### Chore
- Enhance schema application logging ([#688](https://github.com/axllent/mailpit/issues/688))
- Change log level to Info for database vacuuming message ([#688](https://github.com/axllent/mailpit/issues/688))
- Update Github Action workflows
- Update Go dependencies
- Update node dependencies
- Update caniemail test database


## [v1.30.0]

### Security
- Set a default 50MB p/m limit to prevent DoS via unlimited SMTP DATA and /api/v1/send body sizes (GHSA-fpxj-m5q8-fphw)
- Include CGNAT (Carrier-Grade NAT) in internal IP checks (GHSA-j3fj-qppj-fmmc)
- Block internal IP access by default in HTML check (GHSA-j3fj-qppj-fmmc)
- Fix for path traversal & arbitrary file write in mailpit dump --http via attacker-controlled message IDs (GHSA-qx5x-85p8-vg4j)
- Fix concurrent map read & write in proxy CSS rewriter (GHSA-w4vj-r5pg-3722)

### Feature
- New loading indicator, reduce flash during message transitions ([#682](https://github.com/axllent/mailpit/issues/682))

### Chore
- Remove gorilla/mux dependency and replace with stdlib routing
- Remove logrus dependency and implement slog-based logging
- Remove go-telnet dependency and implement TCP/Unix socket handling for SMTP
- Replace lithammer/shortuuid with custom shortuuid implementation and update tests
- Improve iframe height adjustment with optional chaining
- Bump axios version to v1.16.0
- Refactor Prometheus metrics implementation and remove unused dependencies
- Refactor MarkRead and MarkUnread functions to only broadcast changes of modified messages
- Optimize tag retrieval by batching message IDs in List and Search functions
- Enhance SetMessageTags function to improve tag handling and batch deletions
- Optimize MarkRead and MarkUnread functions to reduce database calls and improve performance
- Refactor pruneMessages function to eliminate duplicate ID checks using a map
- Refactor addMessageTag function to remove mutex and ensure safe concurrent inserts
- Refactor Hub to use atomic clientCount for safe concurrent client tracking
- Ensure websocket connection is closed on client unregistration
- Simplify writePump by using WriteMessage and remove unnecessary newline handling
- Add message dump max-message-size flag and refactor message handling
- Add message ingest max-message-size flag and refactor message handling
- Update Go dependencies
- Update node dependencies
- Update caniemail test database

### Fix
- Validate SMTP XCLIENT args before processing

### Build
- Update CI actions to use `npm ci`
- Tag Docker edge build with next patch versions


## [v1.29.7]

### Chore
- Bump vue-router from 4.6.4 to 5.0.4
- Bump axios version to 1.15.0
- Update Go dependencies
- Update node dependencies


## [v1.29.6]

### Chore
- Bump docker/login-action from 3 to 4 ([#670](https://github.com/axllent/mailpit/issues/670))
- Bump actions/stale from 10.1.1 to 10.2.0 ([#669](https://github.com/axllent/mailpit/issues/669))
- Bump docker/setup-buildx-action from 3 to 4 ([#668](https://github.com/axllent/mailpit/issues/668))
- Bump docker/setup-qemu-action from 3 to 4 ([#666](https://github.com/axllent/mailpit/issues/666))
- Bump docker/build-push-action from 6 to 7 ([#665](https://github.com/axllent/mailpit/issues/665))
- Update Go dependencies
- Update node dependencies

### Fix
- Version check logic in version command and self updater ([#673](https://github.com/axllent/mailpit/issues/673))


## [v1.29.5]

### Security
- Add sandbox attribute to message iframe for extra later of security (already protected via CSP headers)

### Feature
- Add option to disable auto-VACUUMing of the SQLite database ([#661](https://github.com/axllent/mailpit/issues/661))

### Chore
- Update Go dependencies
- Update node dependencies


## [v1.29.4]

### Feature
- Add filter functionality to message headers tab

### Chore
- Update Go dependencies
- Update node dependencies

### Fix
- Refactor webhook delay & rate limit logic to ignore endpoint response times & prevent hardcoded 1000 message limit when set to 0 ([#656](https://github.com/axllent/mailpit/issues/656))


## [v1.29.3]

### Security
- Enhance CORS origin handling to respect host:port distinctions
- Limit proxy requests to 50MB to prevent OOM attacks
- Enhance HTML sanitization in message view
- Enhance HTML sanitization in screenshot generation
- Escape ContentID in HTML replacement to prevent regex injection

### Chore
- Use last release + git hash in Docker edge versions
- Bump minimatch from 10.2.2 to 10.2.4
- Refactor code with go fix
- Switch to math/rand/v2
- Refactor API send authentication logic
- Refactor events websocket middleware
- Set timeout for HTTP client in webhook Send function
- Use local hostname for EHLO/HELO in SMTP communication
- Simplify HTML decoding function in screenshot generation using DOMParser
- Set margin & padding to HTML screenshot to prevent transparent top/left border
- Replace localStorage retrieval with a dedicated function for default release addresses
- Limit subject length to 100 characters in browser notifications
- Improve transaction handling in pruneMessages and fix loop continuation in InitDB
- Update Content-Disposition header to use inline display and escape filename
- Refactor timezone handling in searchQueryBuilder
- Update Go dependencies
- Update node dependencies

### Fix
- Update SQL query to use tenant when using is:tagged filter


## [v1.29.2]

### Security
- Prevent Server-Side Request Forgery (SSRF) via Link Check API ([GHSA-mpf7-p9x7-96r3](https://github.com/axllent/mailpit/security/advisories/GHSA-mpf7-p9x7-96r3))

### Chore
- Upgrade eslint JavaScript linting
- Update Go dependencies
- Update node dependencies
- Update caniemail test database

### Fix
- Update install instructions when setting INSTALL_PATH
- Include 8BITMIME in SMTPD EHLO response ([#648](https://github.com/axllent/mailpit/issues/648))


## [v1.29.1]

### Chore
- Add CORS error logging and update error messages for failed CORS requests
- Bump axios from 1.13.4 to 1.13.5
- Update Go dependencies
- Update node dependencies

### Fix
- Enable "Mark all read" button (Inbox) when new message is received


## [v1.29.0]

### Feature
- Include message attachment checksums (MD5, SHA1 & SHA254) in API message summary
- Option to display/hide attachment information in message view in web UI including checksums, content type & disposition

### Chore
- Add support for multi-origin CORS settings and apply to events websocket ([#630](https://github.com/axllent/mailpit/issues/630))
- Add support for webhook delay ([#627](https://github.com/axllent/mailpit/issues/627))
- Update Go dependencies
- Update node dependencies

### Test
- Add CORS tests
- Add message summary attachment checksum tests


## [v1.28.4]

### Chore
- Increase allowed SMTP email address length to 1024 chars & return clearer SMTP responses for failures ([#620](https://github.com/axllent/mailpit/issues/620))
- Update Go dependencies
- Update node dependencies

### Fix
- Ensure SMTP HELO/EHLO command is issued before MAIL FROM as per RFC 5321 ([#621](https://github.com/axllent/mailpit/issues/621))
- Prevent nested MAIL command during an active SMTP transaction ([#623](https://github.com/axllent/mailpit/issues/623))
- Avoid error on image type assertion in thumbnail generation


## [v1.28.3]

### Security
- Ensure SMTP TO & FROM addresses are RFC 5322 compliant and prevent header injection ([GHSA-54wq-72mp-cq7c](https://github.com/axllent/mailpit/security/advisories/GHSA-54wq-72mp-cq7c))
- Prevent Server-Side Request Forgery (SSRF) via HTML Check API ([GHSA-6jxm-fv7w-rw5j](https://github.com/axllent/mailpit/security/advisories/GHSA-6jxm-fv7w-rw5j))

### Chore
- Fix formatting and update reporting instructions in SECURITY.md ([#614](https://github.com/axllent/mailpit/issues/614))
- Allow `@` character in message tags & set max length to 100 characters per tag
- Update Go dependencies
- Update node dependencies

### Fix
- Correctly render default addresses in release modal after settings change ([#594](https://github.com/axllent/mailpit/issues/594))
- Correctly detect macOS group in install.sh ([#619](https://github.com/axllent/mailpit/issues/619))
- Auto-tagging using SMTP username using plain auth ([#617](https://github.com/axllent/mailpit/issues/617))
- Validate maximum lengths of email addresses - RFC5321 (section 4.5.3.1)

### Test
- Update tag tests with length limits and `@` character
- Add SMTP tests for address compliancy (RFC 5322) and header injection
- Add maximum email length validation tests - RFC5321 (section 4.5.3.1)


## [v1.28.2]

### Security
- Prevent Cross-Site WebSocket Hijacking (CSWSH) allowing unauthenticated access to message data [CVE-2026-22689](https://github.com/axllent/mailpit/security/advisories/GHSA-524m-q5m7-79mm)

### Feature
- Allow default mail addresses to be set when releasing message ([#594](https://github.com/axllent/mailpit/issues/594))

### Chore
- Remove webkit warnings about missing template / render functions
- Avoid empty URL query parameter when returning to inbox from message view


## [v1.28.1]

### Security
- Restrict screenshot proxy to only support asset links contained in messages [CVE-2026-21859](https://github.com/axllent/mailpit/security/advisories/GHSA-8v65-47jx-7mfr)

### Chore
- Bump actions/checkout from 5 to 6 ([#610](https://github.com/axllent/mailpit/issues/610))
- Bump actions/cache from 4 to 5 ([#607](https://github.com/axllent/mailpit/issues/607))
- Bump actions/stale from 10.0.0 to 10.1.1 ([#604](https://github.com/axllent/mailpit/issues/604))
- Bump actions/setup-node from 5 to 6 ([#598](https://github.com/axllent/mailpit/issues/598))
- Bump esbuild from 0.25.12 to 0.27.2 ([#611](https://github.com/axllent/mailpit/issues/611))
- Update Go dependencies
- Update node dependencies

### Test
- Add inline message tests
- Increase swagger test timeout


## [v1.28.0]

### Feature
- Optionally propagate SMTP errors ([#588](https://github.com/axllent/mailpit/issues/588))

### Chore
- Update Go dependencies
- Update node dependencies
- Update caniemail test database


## [v1.27.11]

### Chore
- Update Go dependencies
- Update node dependencies
- Add type assertion for value in imaging assignment


## [v1.27.10]

### Security
- Prevent potential information disclosure via indirect expvar library (Prometheus)

### Chore
- Add tooltip to messages nav dropdown
- Update GitHub Actions
- Add tooltip to messages nav dropdown
- Update GitHub Actions
- Update Go dependencies
- Update node dependencies


## [v1.27.9]

### Chore
- UI tweaks to pagination layout for clearer navigation ([#568](https://github.com/axllent/mailpit/issues/568))
- Add margin to icons in release and delete buttons for consistent spacing
- Update navbar theme to use data-bs-theme attribute for consistency
- Update Go dependencies
- Update node dependencies


## [v1.27.8]

### Chore
- Update Go dependencies
- Update node dependencies
- Update caniemail test database


## [v1.27.7]

### Fix
- Move HELO/EHLO hostname setting to the correct position in SMTP client creation ([#558](https://github.com/axllent/mailpit/issues/558))


## [v1.27.6]

### Feature
- Add optional --no-release-check to version subcommand ([#557](https://github.com/axllent/mailpit/issues/557))

### Chore
- Set HELO/EHLO hostname when connecting to external SMTP server ([#556](https://github.com/axllent/mailpit/issues/556))
- Update Go dependencies
- Update node dependencies


## [v1.27.5]

### Chore
- Update Go dependencies
- Update node dependencies
- Update caniemail test database

### Fix
- Support optional UIDL argument in POP3 server ([#552](https://github.com/axllent/mailpit/issues/552))


## [v1.27.4]

### Feature
- Allow rejected SMTP recipients to be silently dropped ([#549](https://github.com/axllent/mailpit/issues/549))

### Chore
- Update Go dependencies
- Update node dependencies
- Update caniemail test database


## [v1.27.3]

### Fix
- Fix sendmail when using an  `--smtp-addr <ip>:<port>` ([#542](https://github.com/axllent/mailpit/issues/542))


## [v1.27.2]

### Security
- Prevent integer overflow conversion to uint64
- Add ReadHeaderTimeout to Prometheus metrics server

### Feature
- Add ability to generate self-signed (snakeoil) certificates for UI, SMTP and POP3 ([#539](https://github.com/axllent/mailpit/issues/539))

### Chore
- Allow sendmail to send to untrusted TLS server
- Update eslint config, remove neostandard
- Refactor JS functions and remove unused parameters
- Update Go dependencies
- Update node dependencies

### Fix
- Use MaxMessages to determine pruning ([#536](https://github.com/axllent/mailpit/issues/536))
- Support angle brackets for text/plain URLs with spaces ([#535](https://github.com/axllent/mailpit/issues/535))
- Do not check latest release for Prometheus statistics ([#522](https://github.com/axllent/mailpit/issues/522))


## [v1.27.1]

### Chore
- Allow unknown href link protocols in HTML view such as myapp:// ([#532](https://github.com/axllent/mailpit/issues/532))
- Update Go dependencies
- Update node dependencies


## [v1.27.0]

### Chore
- Remove unused functionality/deadcode (golangci-lint)
- Refactor error handling and resource management across multiple files (golangci-lint)
- Refactor API Swagger definitions and remove unused structs
- Bump minimum Go version to v1.24.3 for jhillyerd/enmime/v2
- Switch version checks & self-updater to use ghru/v2
- Update Go dependencies
- Update node dependencies

### Fix
- Align websocket new message values with global Message Summary (no null values) ([#526](https://github.com/axllent/mailpit/issues/526))


## [v1.26.2]

### Feature
- Store username with messages, auto-tag, and UI display ([#521](https://github.com/axllent/mailpit/issues/521))
- Allow version checking to be disabled ([#524](https://github.com/axllent/mailpit/issues/524))

### Chore
- Apply linting to all JavaScript/Vue files with eslint & prettier
- Update Go dependencies
- Update node dependencies

### Fix
- Improve version polling, add thread safety and exponential backoff ([#523](https://github.com/axllent/mailpit/issues/523))

### Test
- Add JavaScript linting tests to CI
- Add Go linting (gofmt) to CI


## [v1.26.1]

### Feature
- Add relay config to preserve (keep) original Message-IDs when relaying messages ([#515](https://github.com/axllent/mailpit/issues/515))

### Chore
- Update Go dependencies
- Update node dependencies
- Update caniemail testing database

### Fix
- Add optional message_num argument in POP3 LIST command ([#518](https://github.com/axllent/mailpit/issues/518))
- Use float64 for returned SQL value types for rqlite compatibility ([#520](https://github.com/axllent/mailpit/issues/520))

### Test
- Add small delay in POP3 test after disconnection to allow for background deletion in rqlite
- Add automated tests using the rqlite database


## [v1.26.0]

### Feature
- Send API allow separate auth ([#504](https://github.com/axllent/mailpit/issues/504))
- Add Prometheus exporter ([#505](https://github.com/axllent/mailpit/issues/505))

### Chore
- Add MP_DATA_FILE deprecation warning
- Update Go dependencies
- Update node dependencies

### Fix
- Ignore basic auth for OPTIONS requests to API when CORS is set
- Fix sendmail symlink detection for macOS ([#514](https://github.com/axllent/mailpit/issues/514))


## [v1.25.1]

### Chore
- Switch from unnecessary float64 to uint64 API values for App Information, message & attachment sizes
- Extend latest version cache expiration from 5 to 15 minutes
- Lighten outline-secondary buttons in dark mode
- Add note to swagger docs about API date formats
- Update Go dependencies
- Update node dependencies

### Fix
- Update bootstrap5-tags to fix text pasting in message release modal ([#498](https://github.com/axllent/mailpit/issues/498))


## [v1.25.0]

### Feature
- Add option to hide the "Delete all" button in web UI ([#495](https://github.com/axllent/mailpit/issues/495))

### Chore
- Upgrade to jhillyerd/enmime/v2
- Switch yaml parser to github.com/goccy/go-yaml
- Tweak UI to improve contrast between read & unread messages
- Adjust UI margin for side navigation
- Update Go dependencies
- Update node dependencies
- Update caniemail database

### Fix
- Include SMTPUTF8 capability in SMTP EHLO response ([#496](https://github.com/axllent/mailpit/issues/496))

### Documentation
- Switch to git-cliff for changelog generation
- Add Message ListUnsubscribe to swagger / API documentation ([#494](https://github.com/axllent/mailpit/issues/494))


## [v1.24.2]

### Feature
- Display unread count in app badge ([#485](https://github.com/axllent/mailpit/issues/485))

### Chore
- Install script improvements & better error handling ([#482](https://github.com/axllent/mailpit/issues/482))
- Update Go dependencies
- Update node dependencies
- Update caniemail database


## [v1.24.1]

### Feature
- Add ability to mark all search results as read ([#476](https://github.com/axllent/mailpit/issues/476))

### Chore
- Bump node version to 22 for binary releases
- Improve error message for From header parsing failure ([#477](https://github.com/axllent/mailpit/issues/477))
- Update Go dependencies
- Update node dependencies


## [v1.24.0]

### Feature
- Add TLS relay support and refactor relay function ([#471](https://github.com/axllent/mailpit/issues/471))
- Add TLS forwarding support and refactor forwarding function

### Chore
- Update Go dependencies
- Standardize error message casing
- Update Go dependencies
- Update node dependencies


## [v1.23.2]

### Chore
- Update node dependencies
- Use `Message-ID` header instead of `Message-Id` when generating new IDs (RFC 5322)
- Improve inline HTML Check style detection ([#467](https://github.com/axllent/mailpit/issues/467))
- Update Go dependencies

### Test
- Add tests for inline HTML Checks


## [v1.23.1]

### Chore
- Replace PrismJS with highlight.js for HTML syntax highlighting
- Update Go dependencies
- Update node dependencies

### Fix
- Allow searching messages using only Cyrillic characters ([#450](https://github.com/axllent/mailpit/issues/450))
- Prevent cropping bottom of label characters in web UI ([#457](https://github.com/axllent/mailpit/issues/457))


## [v1.23.0]

### Feature
- Add configuration to set message compression level in db (0-3) ([#447](https://github.com/axllent/mailpit/issues/447) & [#448](https://github.com/axllent/mailpit/issues/448))
- Add configuration to explicitly disable HTTP compression in web UI/API ([#448](https://github.com/axllent/mailpit/issues/448))
- Add configuration to disable SQLite WAL mode for NFS compatibility

### Chore
- Avoid shell in Docker health check ([#444](https://github.com/axllent/mailpit/issues/444))
- Handle BLOB storage for default database differently to rqlite to reduce memory overhead ([#447](https://github.com/axllent/mailpit/issues/447))
- Optimize ZSTD encoder for fastest compression of messages ([#447](https://github.com/axllent/mailpit/issues/447))
- Minor speed & memory improvements when storing messages
- Update Go dependencies
- Update node dependencies

### Fix
- Display the correct STARTTLS or TLS runtime option on startup ([#446](https://github.com/axllent/mailpit/issues/446))

### Test
- Add tests for message compression levels


## [v1.22.3]

### Feature
- Add dump feature to export all raw messages to a local directory ([#443](https://github.com/axllent/mailpit/issues/443))

### Chore
- Specify Docker health check start period and interval ([#439](https://github.com/axllent/mailpit/issues/439))
- Update Go dependencies
- Update node dependencies

### Fix
- Replace TrimLeft with TrimPrefix for webroot path handling ([#441](https://github.com/axllent/mailpit/issues/441))
- Include font/woff content type to embedded controller
- Update Swagger JSON to prevent overflow ([#442](https://github.com/axllent/mailpit/issues/442))
- Correctly detect maximum SMTP recipient limits, add test


## [v1.22.2]

### Chore
- Replace http.FileServer with custom controller to correctly encode gzipped error responses for embed.FS
- Enable browser cache for embedded web UI assets
- Update Go dependencies
- Update node dependencies / esbuild

### Fix
- Remove recursive HTML regeneration in embedded HTML view ([#434](https://github.com/axllent/mailpit/issues/434))
- Add missing "latest" route to message attachment API endpoint ([#437](https://github.com/axllent/mailpit/issues/437))


## [v1.22.1]

### Feature
- Add optional UI setting to skip "Delete all" & "Mark all read" confirmation dialogs([#428](https://github.com/axllent/mailpit/issues/428))
- Add optional query parameter for HTML message iframe embedding ([#434](https://github.com/axllent/mailpit/issues/434))

### Chore
- Bump actions/stale from 9.0.0 to 9.1.0 ([#432](https://github.com/axllent/mailpit/issues/432))
- Add API CORS policy to HTML preview routes ([#434](https://github.com/axllent/mailpit/issues/434))
- Update Go dependencies
- Update node dependencies


## [v1.22.0]

### Feature
- Add Chaos functionality to test integration handling of SMTP error responses ([#402](https://github.com/axllent/mailpit/issues/402), [#110](https://github.com/axllent/mailpit/issues/110), [#144](https://github.com/axllent/mailpit/issues/144) & [#268](https://github.com/axllent/mailpit/issues/268))
- Option to override the From email address in SMTP relay configuration ([#414](https://github.com/axllent/mailpit/issues/414))
- SMTP auto-forwarding option ([#414](https://github.com/axllent/mailpit/issues/414))

### Chore
- Update Go dependencies
- Update node dependencies

### Fix
- Correct date formatting in TestMakeHeaders
- Update command `npm run update-caniemail` save path ([#422](https://github.com/axllent/mailpit/issues/422))


## [v1.21.8]

### Chore
- Update Go dependencies
- Update node dependencies

### Fix
- Remove unused FOREIGN KEY REFERENCES in message_tags table ([#374](https://github.com/axllent/mailpit/issues/374))


## [v1.21.7]

### Chore
- Display "From" details in message sidebar (desktop) ([#403](https://github.com/axllent/mailpit/issues/403))
- Display "To" details in mobile messages list
- Stricter SMTP 'MAIL FROM' & 'RCPT TO' handling ([#409](https://github.com/axllent/mailpit/issues/409))
- Move smtpd & pop3 modules to internal
- Bump Go version for automated testing
- Update Go dependencies
- Update node dependencies

### Fix
- Prevent splitting multi-byte characters in message snippets ([#404](https://github.com/axllent/mailpit/issues/404))
- Ignore unsupported optional SMTP 'MAIL FROM' parameters ([#407](https://github.com/axllent/mailpit/issues/407))

### Test
- Add smtpd tests


## [v1.21.6]

### Feature
- Add support for sending inline attachments via HTTP API ([#399](https://github.com/axllent/mailpit/issues/399))
- Include Mailpit label (if set) in webhook HTTP header ([#400](https://github.com/axllent/mailpit/issues/400))

### Chore
- Update Go dependencies
- Update node dependencies
- Update caniemail database

### Fix
- Message view not updating when deleting messages from search ([#395](https://github.com/axllent/mailpit/issues/395))


## [v1.21.5]

### Chore
- Make symlink detection more specific to contain "sendmail" in the name ([#391](https://github.com/axllent/mailpit/issues/391))
- Update Go dependencies
- Update node dependencies
- Update caniemail database


## [v1.21.4]

### Bugfix
- Fix external CSS stylesheet loading in HTML preview ([#388](https://github.com/axllent/mailpit/issues/388))


## [v1.21.3]

### Chore
- Add swagger examples & API code restructure
- Upgrade Alpine packages on Docker build
- Update node dependencies
- Mute Dart Sass deprecation notices
- Minor UI tweaks
- Update Go dependencies


## [v1.21.2]

### Feature
- Add additional ignored flags to sendmail ([#384](https://github.com/axllent/mailpit/issues/384))

### Chore
- Update node dependencies
- Update Go dependencies
- Remove legacy Tags column from message DB table

### Fix
- Fix browser notification request on Edge ([#89](https://github.com/axllent/mailpit/issues/89))


## [v1.21.1]

### Feature
- Add ability to search for messages containing inline images (`has:inline`)
- Add ability to search by size smaller or larger than a value (eg: `larger:1M` / `smaller:2.5M`)

### Chore
- Separate attachments and inline images in download nav and badges ([#379](https://github.com/axllent/mailpit/issues/379))
- Update Go dependencies


## [v1.21.0]

### Feature
- Experimental Unix socket support for HTTPD & SMTPD ([#373](https://github.com/axllent/mailpit/issues/373))

### Fix
- Allow multiple item selection on macOS with Cmd-click  ([#378](https://github.com/axllent/mailpit/issues/378))


## [v1.20.7]

### Chore
- Update caniemail database

### Fix
- SQL error deleting a tag while using tenant-id ([#374](https://github.com/axllent/mailpit/issues/374))

### Test
- Add tenantIDs to tests


## [v1.20.6]

### Chore
- Update node dependencies
- Update minimum Go version (1.22.0)
- Update Go dependencies
- Code cleanup
- Update swagger file tests
- Update node dependencies
- Bump Go compile version to 1.23


## [v1.20.5]

### Chore
- Improve link detection in the HTML preview
- Improve tag detection in UI
- Use consistent margins for Mailpit label if set
- Update node dependencies

### Fix
- Use correct parameter order in SpamAssassin socket detection ([#364](https://github.com/axllent/mailpit/issues/364))


## [v1.20.4]

### Chore
- Upgrade vue-css-donut-chart & related charts
- Update node dependencies
- Update Go dependencies

### Fix
- Relax URL detection in link check tool ([#357](https://github.com/axllent/mailpit/issues/357))


## [v1.20.3]

### Chore
- Do not recenter selected messages in sidebar on every new message
- Update Go dependencies
- Update node dependencies
- Update caniemail database

### Fix
- Disable automatic HTML/Text character detection when charset is provided ([#348](https://github.com/axllent/mailpit/issues/348))


## [v1.20.2]

### Feature
- Web UI notifications of smtpd & POP3 errors ([#347](https://github.com/axllent/mailpit/issues/347))

### Chore
- Add smtpd server logging in the CLI ([#347](https://github.com/axllent/mailpit/issues/347))
- Add debug database storage logging
- Update node dependencies
- Update Go dependencies


## [v1.20.1]

### Chore
- Show icon attachment in new side navigation message listing ([#345](https://github.com/axllent/mailpit/issues/345))
- Live load up to 100 new messages in sidebar ([#336](https://github.com/axllent/mailpit/issues/336))
- Shift inbox pagination to inbox component

### Fix
- Correctly decode X-Tags message headers (RFC 2047) ([#344](https://github.com/axllent/mailpit/issues/344))


## [v1.20.0]

### Feature
- List messages in side nav when viewing message for easy navigation ([#336](https://github.com/axllent/mailpit/issues/336))
- Add option to control message retention by age ([#338](https://github.com/axllent/mailpit/issues/338))

### Chore
- Make internal tagging methods private
- Update node dependencies
- Update Go dependencies
- Update caniemail database

### Fix
- Prevent Vue race condition to initialize dayjs relativeTime plugin
- Return `text/plain` header for message delete request
- Better regexp to detect tags in search
- Prevent potential JavaScript errors caused by race condition


## [v1.19.3]

### Security
- Prevent bypass of Contend Security Policy using stored XSS, and sanitize preview HTML data (DOMPurify)

### Chore
- Display nicer noscript message when JavaScript is disabled
- Update Go dependencies


## [v1.19.2]

### Chore
- Update Go dependencies

### Fix
- Update Inbox "Delete All" count when new messages are detected ([#334](https://github.com/axllent/mailpit/issues/334))


## [v1.19.1]

### Feature
- Add optional relay recipient blocklist ([#333](https://github.com/axllent/mailpit/issues/333))

### Chore
- Bump docker/build-push-action from 5 to 6 ([#327](https://github.com/axllent/mailpit/issues/327))
- Bump esbuild from 0.21.5 to 0.22.0 ([#326](https://github.com/axllent/mailpit/issues/326))
- Bump esbuild to version 0.23.0
- Equal column widths in About modal
- Update Go dependencies


## [v1.19.0]

### Feature
- Add option to disable auto-tagging for plus-addresses & X-Tags ([#323](https://github.com/axllent/mailpit/issues/323))
- Add ability to rename and delete tags globally

### Chore
- Update Go dependencies
- Update node dependencies


## [v1.18.7]

### Feature
- Add optional label to identify Mailpit instance ([#316](https://github.com/axllent/mailpit/issues/316))

### Chore
- Handle websocket errors caused by persistent connection failures ([#319](https://github.com/axllent/mailpit/issues/319))
- Refactor JavaScript, use arrow functions instead of "self" aliasing

### Test
- Add POP3 integration tests


## [v1.18.6]

### Chore
- Handle POP3 RSET command
- Delete multiple POP3 messages in single action
- Update Go dependencies
- Update node dependencies
- Update caniemail database

### Fix
- POP3 size output to show compatible sizes ([#312](https://github.com/axllent/mailpit/issues/312))
- POP3 end of file reached error ([#315](https://github.com/axllent/mailpit/issues/315))


## [v1.18.5]

### Feature
- Add pagination & limits to URL parameters ([#303](https://github.com/axllent/mailpit/issues/303))

### Chore
- Update Go dependencies
- Update node dependencies


## [v1.18.4]

### Chore
- Clone new Docker images to ghcr.io ([#302](https://github.com/axllent/mailpit/issues/302))
- Update Go dependencies
- Update node dependencies


## [v1.18.3]

### Feature
- ICalendar (ICS) viewer ([#298](https://github.com/axllent/mailpit/issues/298))

### Chore
- Update node dependencies
- Update Go dependencies

### Fix
- Add dot stuffing for POP3 ([#300](https://github.com/axllent/mailpit/issues/300))


## [v1.18.2]

### Chore
- Update node dependencies

### Fix
- Replace invalid Windows username characters in sendmail ([#294](https://github.com/axllent/mailpit/issues/294))


## [v1.18.1]

### Feature
- Return queued Message ID in SMTP response ([#293](https://github.com/axllent/mailpit/issues/293))

### Chore
- Simplify JSON HTTP responses
- Update Go dependencies
- Update node dependencies


## [v1.18.0]

### Feature
- New search filter prefix `addressed:` includes From, To, Cc, Bcc & Reply-To
- Search filter support for auto-tagging
- Set tagging filters via a config file
- API endpoint for sending ([#278](https://github.com/axllent/mailpit/issues/278))

### Chore
- Auto-update relative received message times
- Replace moment JS library with dayjs
- Improve tag sorting in web UI, ignore casing
- Remove function duplication - use common tools.InArray()
- JSON key case-consistency for posted API data (backwards-compatible)
- Update go-release-action
- Update Go dependencies
- Update node dependencies


## [v1.17.1]

### Chore
- Clearer error messages for read/write permission failures ([#281](https://github.com/axllent/mailpit/issues/281))
- Update Go dependencies
- Update node dependencies

### Fix
- Prevent error when two identical tags are added at the exact same time ([#283](https://github.com/axllent/mailpit/issues/283))


## [v1.17.0]

### Feature
- Add UI settings screen
- Option to auto relay for matching recipient expression only ([#274](https://github.com/axllent/mailpit/issues/274))

### Chore
- Remove deprecated --disable-html-check option
- Move Link check & HTML check features out of beta
- Update API documentation regarding date/time searches & timezones
- Replace disintegration/imaging with kovidgoyal/imaging to fix CVE-2023-36308
- Auto-rotate thumbnail images based on exif data
- Update Go dependencies
- Update node dependencies
- Update caniemail database

### Fix
- Add delay to close database on fatal exit ([#280](https://github.com/axllent/mailpit/issues/280))


## [v1.16.0]

### Feature
- Option to use rqlite database storage ([#254](https://github.com/axllent/mailpit/issues/254))
- Add optional tenant ID to isolate data in shared databases ([#254](https://github.com/axllent/mailpit/issues/254))
- Search support for before: and after: dates ([#252](https://github.com/axllent/mailpit/issues/252))

### Chore
- Switch database flag/env to `--database` / `MP_DATABASE`
- Update Go dependencies
- Update node dependencies
- Update caniemail test database

### Fix
- Extract plus addresses from email addresses only, not names
- Prevent conditional JS error when global mailbox tag list is modified via auto/plus-address tagging while viewing a message
- Remove duplicated authentication check ([#276](https://github.com/axllent/mailpit/issues/276))


## [v1.15.1]

### Feature
- Add readyz subcommand for Docker healthcheck ([#270](https://github.com/axllent/mailpit/issues/270))

### Chore
- Add labels to Docker image ([#267](https://github.com/axllent/mailpit/issues/267))
- Code cleanup, remove redundant functionality


## [v1.15.0]

### Feature
- Add SMTP TLS option ([#265](https://github.com/axllent/mailpit/issues/265))

### Chore
- Update Go dependencies
- Update node dependencies

### Fix
- Enforce SMTP STARTTLS by default if authentication is set


## [v1.14.4]

### Feature
- Allow setting SMTP relay configuration values via environment variables ([#262](https://github.com/axllent/mailpit/issues/262))

### Chore
- Reorder CLI flags to group by related functionality
- Update caniemail test data


## [v1.14.3]

### Chore
- Update Go dependencies
- Update node dependencies

### Fix
- Prevent crash when calculating deleted space percentage (divide by zero)


## [v1.14.2]

### Chore
- Allow setting of multiple message tags via plus addresses ([#253](https://github.com/axllent/mailpit/issues/253))

### Fix
- Prevent runtime error when calculating total messages size of empty table ([#263](https://github.com/axllent/mailpit/issues/263))


## [v1.14.1]

### Feature
- Set message tags using plus addressing ([#253](https://github.com/axllent/mailpit/issues/253))
- Option to enforce TitleCasing for all newly created tags

### Chore
- Update Go dependencies
- Update node dependencies
- Tag names now allow `.` and must be a minimum of 1 character

### Fix
- Handle null values in Mailpit settings, set DeletedSize=0 if null


## [v1.14.0]

### Feature
- Optional POP3 server ([#249](https://github.com/axllent/mailpit/issues/249))

### Chore
- Better handling of automatic database compression (vacuuming) after deleting messages
- Switch to short uuid format for database IDs
- Security improvements (gosec)
- Refactor storage library
- Update Go dependencies
- Update node dependencies

### Documentation
- Add edge Docker images for latest unreleased features


## [v1.13.3]

### Feature
- Add reply-to:<search> search filter ([#247](https://github.com/axllent/mailpit/issues/247))

### Chore
- Update "About" modal layout when new version is available
- Compress database only when >= 1% of total message size has been deleted
- Update Go dependencies
- Update node dependencies

### API
- Include Reply-To information in message summaries for message list & websocket events


## [v1.13.2]

### Feature
- Add option to log output to file ([#246](https://github.com/axllent/mailpit/issues/246))

### Chore
- Update esbuild
- Bump actions build requirement versions
- Update Go dependencies
- Update node dependencies
- Update caniemail data


## [v1.13.1]

### Feature
- Add TLSRequired option for smtpd ([#241](https://github.com/axllent/mailpit/issues/241))

### Chore
- Only show number of messages ignored statistics if `--ignore-duplicate-ids` is set
- Update Go dependencies
- Update node dependencies

### Fix
- Workaround for specific field searches containing unicode characters ([#239](https://github.com/axllent/mailpit/issues/239))


## [v1.13.0]

### Feature
- Add optional SpamAssassin integration to display scores ([#233](https://github.com/axllent/mailpit/issues/233))
- Display List-Unsubscribe & List-Unsubscribe-Post header info with syntax validation ([#236](https://github.com/axllent/mailpit/issues/236))
- Add option to disable SMTP reverse DNS (rDNS) lookup ([#230](https://github.com/axllent/mailpit/issues/230))

### Chore
- Update node dependencies
- Update Go dependencies
- Compress compiled assets with `npm run build`

### Fix
- Sendmail support for `-f 'Name <email@example.com>'` format
- Display multiple whitespace characters in message subject & recipient names ([#238](https://github.com/axllent/mailpit/issues/238))


## [v1.12.1]

### Feature
- Add option to only allow SMTP recipients matching a regular expression (disable open-relay behaviour [#219](https://github.com/axllent/mailpit/issues/219))

### Chore
- Standardize error logging & formatting
- Update node dependencies
- Automatically refresh connected browsers if Mailpit is upgraded (version change)
- Significantly increase database performance using WAL (Write-Ahead-Log)

### Fix
- Log total deleted messages when deleting all messages from search
- Prevent rare error from websocket connection (unexpected non-whitespace character)
- Log total deleted messages when auto-pruning messages (--max)

### Test
- Run tests on Linux, Windows & Mac


## [v1.12.0]

### Chore
- Refresh search results when search resubmitted or active tag filter clicked
- Standardize error logging & formatting
- Convert to many-to-many message tag relationships
- Update Go dependencies
- Update node dependencies
- Update caniemail test data
- Use memory pointer for internal message parsing & storage
- Include runtime statistics in API (info) & UI (About)


## [v1.11.1]

### Chore
- Allow multiple tags  to be searched using Ctrl-click ([#216](https://github.com/axllent/mailpit/issues/216))
- Update Go dependencies
- Update node dependencies

### Fix
- Fix regression to support for search query params to all `/latest` endpoints ([#206](https://github.com/axllent/mailpit/issues/206))

### Test
- Add new `ingest` subcommand to import an email file or maildir folder over SMTP


## [v1.11.0]

### Feature
- Add configuration option to set maximum SMTP recipients ([#205](https://github.com/axllent/mailpit/issues/205))

### Chore
- Update Go dependencies
- Update node dependencies

### API
- Allow ID "latest" for message summary, headers, raw version & HTML/link checks


## [v1.10.4]

### Fix
- Remove JS debug information for favicon


## [v1.10.3]

### Feature
- Add @ as valid character for webroot ([#215](https://github.com/axllent/mailpit/issues/215))

### Chore
- Update caniemail library & add `hr` element test
- Update Go dependencies
- Update node dependencies

### Fix
- New favicon notification badge to fix rendering issues ([#210](https://github.com/axllent/mailpit/issues/210))


## [v1.10.2]

### Feature
- Allow port binding using hostname

### Chore
- Clearer log messages for bound SMTP & HTTP addresses
- Add favicon fallback font (sans-serif) for unread count
- Update Go dependencies
- Update node dependencies
- Enable tag colors by default


## [v1.10.1]

### Chore
- Use NextReader() instead of ReadMessage() for websocket reading ([#207](https://github.com/axllent/mailpit/issues/207))
- Update Go dependencies
- Update node dependencies

### Fix
- Prevent JavaScript error if message is missing `From` header ([#209](https://github.com/axllent/mailpit/issues/209))

### Documentation
- Revert BinaryResponse type to string


## [v1.10.0]

### Feature
- Add URL redirect (`/view/latest`) to view latest message in web UI ([#166](https://github.com/axllent/mailpit/issues/166))
- Option to allow untrusted HTTPS certificates for screenshots & link checking ([#204](https://github.com/axllent/mailpit/issues/204))
- Support search query params to /latest endpoints ([#206](https://github.com/axllent/mailpit/issues/206))

### Chore
- Update Go dependencies
- Update node dependencies

### Fix
- Correctly close websockets on client disconnect ([#207](https://github.com/axllent/mailpit/issues/207))


## [v1.9.10]

### Chore
- Fix column width in search view
- Update caniemail test data
- Update Go dependencies
- Update node dependencies

### Fix
- Correctly display "About" modal when update check fails (resolves [#199](https://github.com/axllent/mailpit/issues/199))

### Documentation
- Update documentation links


## [v1.9.9]

### Feature
- Reset message date on release ([#194](https://github.com/axllent/mailpit/issues/194))
- Set optional webhook for received messages ([#195](https://github.com/axllent/mailpit/issues/195))

### Chore
- Move html2text module to internal/html2text
- Update Go dependencies
- Update node dependencies


## [v1.9.8]

### Chore
- Replace html2text modules with simplified internal function
- Replace satori/go.uuid with github.com/google/uuid ([#190](https://github.com/axllent/mailpit/issues/190))
- Update Go dependencies
- Update node dependencies

### Documentation
- Update swagger documentation

### Test
- Add html2text tests
- Add test to validate swagger.json


## [v1.9.7]

### Chore
- Update Go dependencies & minimum Go version (1.21)
- Downgrade microcosm-cc/bluemonday, revert to Go 1.20
- Update node dependencies

### Fix
- Enable delete button when new messages arrive


## [v1.9.6]

### Chore
- Display message previews on separate line ([#175](https://github.com/axllent/mailpit/issues/175))
- Update Go dependencies
- Update node dependencies


## [v1.9.5]

### Feature
- Display email previews ([#175](https://github.com/axllent/mailpit/issues/175))
- Add `reindex` subcommand to reindex all messages

### Fix
- Correctly detect tags in search (UI)
- HTML message preview background color when switching themes in Chrome

### Test
- Add snippet tests
- Add message summary tests


## [v1.9.4]

### Feature
- Set auth credentials directly from environment variables

### Chore
- Add option to delete a message after release
- Remove some flags deprecated 08/2022
- Update Go dependencies
- Update node dependencies


## [v1.9.3]

### Chore
- Only queue broadcast events if clients are connected
- Move utils/* packages to internal/*
- Update internal import paths
- Move storage package to internal/storage
- Update internal/storage import paths
- Display "Loading messages" instead of "No results" while loading results
- Do not show excluded search tags as "current" in nav

### Test
- Add tests for ArgsParser & CleanTag
- Add more API tests
- Add endpoints for integration tests


## [v1.9.2]

### Chore
- Reset pagination when returning to inbox from search
- Update node dependencies

### Fix
- Delete all messages matching search when more than 1000 results

### Test
- Add search delete tests
- Add message tag tests


## [v1.9.1]

### Chore
- Better support for mobile screen sizes
- Link email addresses in message summary to search
- Update Go dependencies
- Update caniemail data
- Set 404 page when loading a non-existent message


## [v1.9.0]

### Feature
- New search filter `[!]is:tagged`
- Improved search parser

### Chore
- Update node dependencies
- Rewrite web UI, add URL routing and components
- Update Go dependencies
- Update minimum Go version to 1.20

### API
- Add endpoint to return all tags in use
- Delete by search filter
- Remove redundant `Read` status from message (always true)

### Fix
- Correctly escape certain characters in search (eg: `'`)

### Test
- Bump Go version to 1.21


## [v1.8.4]

### Fix
- Correctly decode proxy links containing HTML entities (screenshots)


## [v1.8.3]

### Feature
- HTML screenshots

### Chore
- Group message tabs on mobile
- Update node dependencies


## [v1.8.2]

### Feature
- Workaround for non-RFC-compliant message headers containing <CR><CR><LF>
- Link check to test message links

### Chore
- Set hostname in page meta title to identify Mailpit instance
- Update Go libs

### Build
- Update wangyoucao577/go-release-action@v1.39


## [v1.8.1]

### Chore
- Update Go dependencies
- Update node dependencies

### Fix
- Exclude <script type="application/json"> from HTML check tests
- Exclude "sendmail" from recipients list when using `mailpit sendmail <options>`
- Check/set message Reply-To using SMTP FROM

### Documentation
- Add pagination to swagger search documentation


## [v1.8.0]

### Feature
- HTML check to test & score mail client compatibility with HTML emails

### Chore
- Pagination support for search, all results
- Remove `<base />` tag if set in HTML preview
- Add flag to block all access to remote CSS and fonts (CSP)
- Update Go dependencies
- Update node dependencies

### Fix
- Add basePath to swagger.json if webroot is specified

### Documentation
- Update swagger docs
- Update brew installation instructions


## [v1.7.1]

### Chore
- Update node dependencies
- Update dark mode loading background color
- Dark mode color adjustments
- Wrap HTML source lines
- Update Go dependencies


## [v1.7.0]

### Chore
- Theme toggler - auto, light and dark themes
- Update Go dependencies
- Update node dependencies

### API
- Set raw message Content-Type to UTF-8
- Ignore SMTP relay error when one of multiple recipients doesn't exist

### Build
- Define Vue build options in esbuild


## [v1.6.22]

### Feature
- Clearer SMTP error messages

### Chore
- Upgrade node dependencies
- Update Go dependencies


## [v1.6.21]

### Chore
- More accurate clickable hyperlink logic in plain text messages


## [v1.6.20]

### Feature
- Convert links into clickable hyperlinks in plain text message content

### Chore
- Update node dependencies


## [v1.6.19]

### Fix
- Only display sendmail help when sendmail subcommand is invoked


## [v1.6.18]

### Chore
- Display message tags below subject in message overview
- Add option to enable tag colors based on tag name hash

### API
- Sort tags before saving


## [v1.6.17]

### Fix
- Add single dash arguments support to sendmail command ([#123](https://github.com/axllent/mailpit/issues/123))


## [v1.6.16]

### Bugfix
- Fix sendmail/startup panic


## [v1.6.15]

### Feature
- Add `sendmail -bs` functionality


## [v1.6.14]

### Feature
- Set tags via X-Tags message header
- Add ability to delete or mark search results read

### Chore
- Update node dependencies


## [v1.6.13]

### Feature
- Add SMTP LOGIN authentication method for message relay


## [v1.6.12]

### Feature
- Add Message-Id to MessageSummary ([#116](https://github.com/axllent/mailpit/issues/116))

### Documentation
- Update swagger field descriptions, add MessageID


## [v1.6.11]

### Chore
- Check for secure context instead of HTTPS ([#114](https://github.com/axllent/mailpit/issues/114))
- Update Go dependencies
- Update node dependencies


## [v1.6.10]

### Chore
- Remove "Noto Color Emoji" from default bootstrap font list
- Update Go dependencies
- Update node dependencies


## [v1.6.9]

### Chore
- Update Go dependencies
- Update node dependencies

### API
- Return blank 200 response for OPTIONS requests (CORS)

### Bugfix
- Correctly escape JS cid regex


## [v1.6.8]

### Feature
- Add `-S` short flag for sendmail `--smtp-addr`
- Add allowlist to filter recipients before relaying messages ([#109](https://github.com/axllent/mailpit/issues/109))

### Bugfix
- Fix Date display when message doesn't contain a Date header


## [v1.6.7]

### Bugfix
- Fix auto-deletion cron


## [v1.6.6]

### Feature
- Option to ignore duplicate Message-IDs

### Chore
- Style Undisclosed recipients in message view
- Update Go dependencies
- Update node dependencies

### API
- Include correct start value in search response
- Set Access-Control-Allow-Headers when --api-cors is set

### Documentation
- Update swagger field descriptions


## [v1.6.5]

### Feature
- Add Access-Control-Allow-Methods methods when CORS origin is set


## [v1.6.4]

### Bugfix
- Fix UI images not displaying when multiple cid names overlap


## [v1.6.3]

### Feature
- Display clickable toast notifications for new messages


## [v1.6.2]

### Bugfix
- If set use return-path address as SMTP from address


## [v1.6.1]

### Bugfix
- Add API release route again (bad merge)


## [v1.6.0]

### Feature
- Inject/update Bcc header for missing addresses when SMTP recipients do not match message headers

### Chore
- Update node dependencies
- Update Go dependencies
- Message release functionality
- Display Return-Path if different to the From address

### API
- Include Return-Path in message summary data
- Message relay / release
- Enable cross-origin resource sharing (CORS) configuration


## [v1.5.5]

### Feature
- Update listen regex to allow IPv6 addresses ([#85](https://github.com/axllent/mailpit/issues/85))

### Documentation
- Add Docker image tag for major/minor version


## [v1.5.4]

### Feature
- Mobile and tablet HTML preview toggle in desktop mode


## [v1.5.3]

### Bugfix
- Enable SMTP auth flags to be set via env


## [v1.5.2]

### Chore
- Tab to view formatted message headers

### API
- Include Reply-To in message summary (including Web UI)


## [v1.5.1]

### Feature
- Add 'o', 'b' & 's'  ignored flags for sendmail

### Chore
- Update node dependencies
- Update Go dependencies


## [v1.5.0]

### Feature
- Option to use message dates as received dates (new messages only)
- Options to support auth without STARTTLS, and accept any login
- Rename SSL to TLS, add deprecation warnings to flags & ENV variables referring to SSL
- Download raw message, HTML/text body parts or attachments via single button
- OpenAPI / Swagger schema

### API
- Return received datetime when message does not contain a date header

### Bugfix
- Fix JavaScript error when adding the first tag manually


## [v1.4.0]

### Feature
- Option to use message dates as received dates (new messages only)
- Options to support auth without STARTTLS, and accept any login
- Rename SSL to TLS, add deprecation warnings to flags & ENV variables referring to SSL

### API
- Return received datetime when message does not contain a date header


## [v1.3.11]

### Feature
- Expand custom webroot path to include a-z A-Z 0-9 _ . - and /

### Documentation
- Expose default ports (1025/tcp 8025/tcp)


## [v1.3.10]

### Chore
- Update node dependencies

### Bugfix
- Fix search with existing emails


## [v1.3.9]

### Feature
- Add Cc and Bcc search filters

### Chore
- Update Go dependencies
- Update node dependencies


## [v1.3.8]

### Chore
- Compress SVG icons

### Bugfix
- Restore notification icon


## [v1.3.7]

### Feature
- Add Kubernetes API health (livez/readyz) endpoints

### Chore
- Upgrade to esbuild 0.17.5


## [v1.3.6]

### Chore
- Update Go dependencies
- Update node dependencies

### Bugfix
- Correctly index missing 'From' header in database


## [v1.3.5]

### Bugfix
- Include HTML link text in search data


## [v1.3.4]

### Bugfix
- Allow tags to be set from MP_TAG environment


## [v1.3.3]

### Bugfix
- Allow tags to be set from MP_TAG environment


## [v1.3.2]

### Build
- Temporarily disable arm (32) Docker build


## [v1.3.1]

### Chore
- Rename "results" to "result" when singular message returned
- Upgrade esbuild & axios

### Bugfix
- Append trailing slash to custom webroot for UI & API


## [v1.3.0]

### Chore
- Update node dependencies
- Update Go dependencies

### Build
- Remove duplicate bootstrap CSS


## [v1.2.9]

### Bugfix
- Delay 200ms to set `target="_blank"` for all rendered email links


## [v1.2.8]

### Feature
- Message tags and auto-tagging

### Bugfix
- Return empty arrays rather than null for message To, CC, BCC, Inlines & Attachments


## [v1.2.7]

### Feature
- Allow custom webroot


## [v1.2.6]

### Chore
- Update node dependencies
- Update Go dependencies

### API
- Provide structs of API v1 responses for use in client code


## [1.2.5]

### Chore
- Bump build action to use node 18
- Theme changes
- Load first page if paginated list returns 0 results
- Broadcast "delete all" action to reload all connected clients


## [1.2.4]

### Bugfix
- Fix mail download link


## [1.2.3]

### Chore
- Prevent double message index request on websocket connect

### API
- Add limit and start parameters to search


## [1.2.2]

### Chore
- Update Go dependencies

### API
- Add API endpoint to return message headers

### Test
- Add API test for raw & message headers


## [1.2.1]

### Chore
- Add about app modal with version update notification
- Update frontend modules


## [1.2.0]

### Feature
- Add REST API

### Chore
- Hide delete all / mark all read in message view
- Changes to use new data API

### Test
- Add API tests


## [1.1.7]

### Chore
- Add documentation link (wiki)

### Fix
- Workaround for Safari source matching bug blocking event listener
- Normalize running binary name detection (Windows)


## [1.1.5]

### Chore
- Support for inline images using filenames instead of cid

### Build
- Switch to esbuild-sass-plugin


## [1.1.4]

### Security
- Add restrictive HTTP Content-Security-Policy

### Feature
- Add --quiet flag to display only errors

### Chore
- Remove left & right borders (message list)
- Add favicon unread message counter
- Minor UI color change & unread count position adjustment


## [1.1.3]

### Fix
- Update message download link


## [1.1.2]

### Chore
- Allow reverse proxy subdirectories


## [1.1.1]

### Chore
- Attachment icons and image thumbnails


## [1.1.0]

### Chore
- Add previous/next message links
- HTML source & highlighting


## [1.0.0]

### Feature
- Search parser improvements
- Search parser improvements
- Multiple message selection for group actions using shift/ctrl click

### Chore
- Update frontend modules & esbuild
- Update frontend modules & esbuild
- Display unknown recipients as as `Undisclosed recipients`
- Post data using 'application/json'


## [1.0.0-beta1]

### Feature
- Switch backend storage to use SQLite

### Chore
- Resize preview iframe on load


## [0.1.5]

### Feature
- Improved message search - any order & phrase quoting

### Chore
- Resize iframes with viewport resize
- Change breakpoints for mobile view of messages


## [0.1.4]

### Feature
- Email compression in storage

### Chore
- Mobile compatibility improvements & functionality

### Test
- Database total/unread statistics tests
- Enable testing on feature branches


## [0.1.3]

### Feature
- Mark all messages as read

### Chore
- Update pagination values when new mail arrives when not on first page
- Minor UI tweaks
- Add reset search button
- Better error handling when connection to server is broken


## [0.1.2]

### Security
- Use strconv.Atoi() for safe string to int conversions
- Sanitize mailbox names
- Don't allow tar files containing a ".."

### Feature
- Optional browser notifications (HTTPS only)


## [0.1.1]

### Bugfix
- Fix env variable for MP_UI_SSL_KEY


## [0.1.0]

### Feature
- SMTP STARTTLS & SMTP authentication support


## [0.0.9]

### Feature
- HTTPS option for web UI

### Test
- Memory & physical database tests

### Bugfix
- Include read status in search results


## [0.0.8]

### Chore
- Add project links to help in CLI

### Bugfix
- Fix total/unread count after failed message inserts


## [0.0.7]

### Feature
- : Add multi-arch docker image

### Bugfix
- Command flag should be `--auth-file`


## [0.0.6]

### Bugfix
- Disable CGO when building multi-arch binaries


## [0.0.5]

### Feature
- Basic authentication support


## [0.0.4]

### Chore
- Cater for messages without From email address
- Add space in To fields
- Minor UI & logging changes
- Cater for messages without From email address
- Add space in To fields
- Add date to console log

### Test
- Add search tests

### Bugfix
- Update to clover-v2.0.0-alpha.2 to fix sorting


## [0.0.3]

### Bugfix
- Update to clover-v2.0.0-alpha.2 to fix sorting


## [0.0.2]

### Feature
- Unread statistics


## [0.0.1-beta]


