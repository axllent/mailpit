import { test } from "node:test";
import assert from "node:assert/strict";
import { isSessionExpired, loginURL } from "./session.js";

test("an ended account session is recognised", () => {
	const error = (status, header) => ({ response: { status, headers: { "www-authenticate": header } } });

	assert.equal(isSessionExpired(error(401, 'Bearer realm="Mailpit"')), true);
	assert.equal(isSessionExpired(error(401, 'Basic realm="Login"')), false);
	assert.equal(isSessionExpired(error(403, 'Bearer realm="Mailpit"')), false);
	assert.equal(isSessionExpired({ request: {} }), false);
});

test("the sign-in URL returns to the current page", () => {
	assert.equal(
		loginURL("/mail/", { pathname: "/mail/search", search: "?q=a&b" }),
		"/mail/login?next=%2Fmail%2Fsearch%3Fq%3Da%26b",
	);
});
