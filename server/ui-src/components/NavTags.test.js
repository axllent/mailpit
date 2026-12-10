import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { runInNewContext } from "node:vm";
import { parse } from "@vue/compiler-sfc";
import { transform } from "esbuild";

const { descriptor } = parse(readFileSync(new URL("./NavTags.vue", import.meta.url), "utf8"));
const { code } = await transform(descriptor.script.content, { format: "cjs" });

const setup = (query) => {
	const pushed = [];
	const imports = {
		"../mixins/CommonMixins": { default: {} },
		"../stores/mailbox": { mailbox: {} },
		"../stores/pagination": { pagination: { start: 0, limit: 50 } },
	};
	const context = {
		module: { exports: {} },
		require: (id) => imports[id],
		window: { location: { search: "?" + new URLSearchParams({ q: query }) } },
		URLSearchParams,
	};
	runInNewContext(code, context);
	const instance = {
		...context.module.exports.default.methods,
		$router: { push: (url) => pushed.push(url) },
	};
	const toggle = (tag) => {
		instance.toggleTag({ preventDefault: () => {} }, tag);
		return new URL(pushed.at(-1), "http://localhost").searchParams.get("q");
	};
	return { instance, toggle };
};

test("only highlights the tags named in the search", () => {
	const { instance } = setup("tag:qaXprod");
	assert.ok(instance.inSearch("qaXprod"));
	assert.ok(!instance.inSearch("qa.prod"));
});

test("does not highlight a tag which is a prefix of the searched tag", () => {
	const { instance } = setup("tag:qa.prod");
	assert.ok(instance.inSearch("qa.prod"));
	assert.ok(!instance.inSearch("qa"));
});

test("highlights quoted tags and tags followed by other terms", () => {
	const { instance } = setup('TAG:qa.prod tag:"my tag" hello');
	assert.ok(instance.inSearch("qa.prod"));
	assert.ok(instance.inSearch("my tag"));
});

test("toggling a tag does not remove a different tag from the search", () => {
	const { toggle } = setup("tag:qaXprod");
	assert.equal(toggle("qa.prod"), "tag:qaXprod tag:qa.prod");
});

test("toggling a searched tag containing a dot removes it", () => {
	const { toggle } = setup("tag:qa.prod hello");
	assert.equal(toggle("qa.prod"), "hello");
});

test("escapeTag escapes backslashes and dots", () => {
	const { instance } = setup("");
	assert.equal(instance.escapeTag("\\"), "\\\\");
	assert.equal(instance.escapeTag("."), "\\.");
});
