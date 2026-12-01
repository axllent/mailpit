import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { runInNewContext } from "node:vm";
import { parse } from "@vue/compiler-sfc";
import { transform } from "esbuild";

async function loadMethods(path, imports, globals) {
	const source = readFileSync(new URL(path, import.meta.url), "utf8");
	const script = path.endsWith(".vue") ? parse(source).descriptor.script.content : source;
	const { code } = await transform(script, { format: "cjs" });
	const context = {
		module: { exports: {} },
		require: (id) => imports[id] || {},
		...globals,
	};
	runInNewContext(code, context);
	return context.module.exports.default.methods;
}

test("new messages refresh search results after a failed refresh", async () => {
	const previousMessage = { ID: "old" };
	const newMessage = { ID: "new" };
	const mailbox = { autoPaginating: true, messages: [previousMessage] };
	const pagination = { start: 0, limit: 50 };
	const error = new Error("request failed");
	const reportedErrors = [];
	const requests = [];
	const timers = [];
	const commonMethods = await loadMethods(
		"../mixins/CommonMixins.js",
		{
			axios: {
				get: (url) => {
					requests.push(url);
					return requests.length === 1
						? Promise.reject(error)
						: Promise.resolve({ data: { messages: [newMessage, previousMessage], start: 0 } });
				},
			},
			"color-hash": class {},
		},
		{},
	);
	const messageMethods = await loadMethods(
		"../mixins/MessagesMixins.js",
		{ "../stores/mailbox.js": { mailbox }, "../stores/pagination.js": { pagination } },
		{ window: {}, document: { getElementById: () => null } },
	);
	const searchMethods = await loadMethods(
		"./SearchView.vue",
		{ "../stores/pagination": { pagination } },
		{ setTimeout: (callback) => timers.push(callback) },
	);
	const search = {
		...commonMethods,
		...messageMethods,
		...searchMethods,
		apiURI: "/api/v1/search?query=subject%3Atest",
		loading: 0,
		newMessageTimer: null,
		newMessagesPending: false,
		handleError: (err) => reportedErrors.push(err),
	};

	search.handleWSNew();
	assert.equal(timers.length, 1);
	timers.shift()();
	await new Promise(setImmediate);
	assert.deepEqual(reportedErrors, [error]);
	assert.deepEqual(mailbox.messages, [previousMessage]);

	search.handleWSNew();
	assert.equal(timers.length, 1, "the next new-message event schedules another refresh");
	timers.shift()();
	await new Promise(setImmediate);
	assert.equal(requests.length, 2);
	assert.deepEqual(mailbox.messages, [newMessage, previousMessage]);
});
