import assert from "node:assert/strict";
import test from "node:test";
import { replaceSrcset, screenshotProxyURL } from "./screenshotProxyURL.js";

test("screenshotProxyURL preserves a plus sign in standard Base64", () => {
	const id = "1234567890123456789012";
	const asset = "https://example.test/~asset.png";
	const proxy = new URL("http://localhost:8025/mailpit/proxy");
	const url = new URL(screenshotProxyURL(proxy, id, asset));

	assert.equal(url.pathname, "/mailpit/proxy");
	assert.match(url.search, /%2B/);
	assert.equal(atob(url.searchParams.get("data")), id + ":" + asset);
});

test("screenshotProxyURL encodes any character as UTF-8", () => {
	const asset = "https://example.test/caf\u00e9/\u753b\u50cf.png";
	const url = new URL(screenshotProxyURL("http://localhost:8025/proxy", "id", asset));
	const bytes = Uint8Array.from(atob(url.searchParams.get("data")), (c) => c.charCodeAt(0));
	assert.equal(new TextDecoder().decode(bytes), "id:" + asset);
});

// the same cases are tested in server/handlers/proxy_srcset_test.go, as both must find the same addresses
test("replaceSrcset replaces each address and keeps the sizes", () => {
	const cases = [
		["https://e.test/a.png", "<https://e.test/a.png>"],
		["https://e.test/a.png 1x, https://e.test/b.png 2x", "<https://e.test/a.png> 1x, <https://e.test/b.png> 2x"],
		["https://e.test/a.png 1x,https://e.test/b.png 2x", "<https://e.test/a.png> 1x,<https://e.test/b.png> 2x"],
		["https://e.test/a.png, https://e.test/b.png 2x", "<https://e.test/a.png>, <https://e.test/b.png> 2x"],
		[
			"\n\thttps://e.test/a.png 100w,\n\thttps://e.test/b.png 200w\n",
			"\n\t<https://e.test/a.png> 100w,\n\t<https://e.test/b.png> 200w\n",
		],
		["https://e.test/w_1,h_2/a.png 1x", "<https://e.test/w_1,h_2/a.png> 1x"],
		["https://e.test/w_1,https://f.test/a.png 1x", "<https://e.test/w_1,https://f.test/a.png> 1x"],
		["", ""],
		[" , ", " , "],
	];
	for (const [srcset, expected] of cases) {
		assert.equal(
			replaceSrcset(srcset, (url) => `<${url}>`),
			expected,
		);
	}
});
