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

function searchPage(start, messages, count = messages.length) {
	return {
		count,
		start,
		total: count,
		unread: 0,
		tags: [],
		messages,
		messages_count: count,
		messages_unread: 0,
	};
}

// Page 1 schedules a refresh, then the user moves to a later page before the debounce fires.
async function refreshFromLaterPage(responses) {
	const mailbox = { autoPaginating: true, messages: [{ ID: "old" }] };
	const pagination = { start: 0, limit: 50 };
	const requests = [];
	const timers = [];
	const commonMethods = await loadMethods(
		"../mixins/CommonMixins.js",
		{
			axios: {
				get: (url, config) => {
					requests.push({ url, params: { ...config.params } });
					return Promise.resolve({ data: responses[requests.length - 1] });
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
		handleError: () => {},
	};

	search.handleWSNew();
	assert.equal(timers.length, 1);
	pagination.start = 50;
	timers.shift()();
	await new Promise(setImmediate);
	return { search, mailbox, pagination, requests, timers };
}

test("an empty later page releases the search debounce for the next event", async () => {
	const kept = { ID: "page1" };
	const { search, mailbox, pagination, requests, timers } = await refreshFromLaterPage([
		searchPage(50, [], 0),
		searchPage(0, [kept]),
	]);

	assert.equal(requests.length, 2);
	assert.equal(requests[0].params.start, 50);
	assert.equal(requests[1].params.start, undefined);
	assert.equal(pagination.start, 0);
	assert.deepEqual(mailbox.messages, [kept]);
	assert.equal(search.newMessageTimer, null);

	search.handleWSNew();
	assert.equal(timers.length, 1, "the next new-message event schedules another refresh");
});

test("a non-empty later page does not retry and still releases the search debounce", async () => {
	const kept = { ID: "page2" };
	const { search, mailbox, pagination, requests, timers } = await refreshFromLaterPage([searchPage(50, [kept])]);

	assert.equal(requests.length, 1);
	assert.equal(requests[0].params.start, 50);
	assert.equal(pagination.start, 50);
	assert.deepEqual(mailbox.messages, [kept]);
	assert.equal(search.newMessageTimer, null);

	search.handleWSNew();
	assert.equal(timers.length, 0, "a later page does not schedule a live refresh");
});
