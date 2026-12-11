import { expect, test } from "@playwright/test";
import { clearMailbox, messageRows, row, sendMessage } from "./helpers.js";

const search = async (page, query) => {
	await page.goto("./search?" + new URLSearchParams({ q: query }));
};

const activeTags = (page) => page.locator(".list-group-item.active:visible");
const tagLink = (page, name) =>
	page.locator(`.list-group-item[href="/search?${new URLSearchParams({ q: "tag:" + name })}"]:visible`);
const expectQuery = async (page, query) => {
	await expect(page).toHaveURL((url) => url.searchParams.get("q") === query);
};

test.beforeEach(async ({ request }) => {
	await clearMailbox(request);
	await sendMessage(request, { subject: "Dotted tag", tags: ["qa.prod", "Build42"] });
	await sendMessage(request, { subject: "Similar tag", tags: ["qaXprod", "team @ops"] });
	await sendMessage(request, { subject: "Trailing dot", tags: ["qa.prod."] });
});

for (const { query, tags, subject } of [
	{ query: "tag:qaXprod", tags: ["qaXprod"], subject: "Similar tag" },
	{ query: "tag:qa.prod", tags: ["qa.prod"], subject: "Dotted tag" },
	{ query: "tag:build42", tags: ["Build42"], subject: "Dotted tag" },
	{ query: 'tag:"team @ops"', tags: ["team @ops"], subject: "Similar tag" },
	{ query: 'tag:qaXprod tag:"team @ops"', tags: ["qaXprod", "team @ops"], subject: "Similar tag" },
	{ query: "tag:qa.prod.", tags: ["qa.prod."], subject: "Trailing dot" },
]) {
	test(`sidebar highlights only the tags selected by ${query}`, async ({ page }) => {
		await search(page, query);
		await expect(row(page, subject)).toBeVisible();
		await expect(messageRows(page)).toHaveCount(1);
		await expect(activeTags(page)).toHaveText(tags);
	});
}

test("Ctrl-click adds a dotted tag without removing its lookalike", async ({ page }) => {
	await search(page, "tag:qaXprod");
	await tagLink(page, "qa.prod").click({ modifiers: ["Control"] });
	await expectQuery(page, "tag:qaXprod tag:qa.prod");
	await expect(activeTags(page)).toHaveText(["qa.prod", "qaXprod"]);
});

test("Cmd-click removes only the selected dotted tag", async ({ page }) => {
	await search(page, "tag:qaXprod tag:qa.prod");
	await tagLink(page, "qa.prod").click({ modifiers: ["Meta"] });
	await expectQuery(page, "tag:qaXprod");
	await expect(activeTags(page)).toHaveText(["qaXprod"]);
});

for (const negation of ["!", "-"]) {
	test(`Ctrl-click clears the ${negation} exclusion for the matching tag`, async ({ page }) => {
		await search(page, `tag:qaXprod ${negation}tag:"qa.prod"`);
		await expect(activeTags(page)).toHaveText(["qaXprod"]);
		await tagLink(page, "qa.prod").click({ modifiers: ["Control"] });
		await expectQuery(page, "tag:qaXprod");
		await expect(activeTags(page)).toHaveText(["qaXprod"]);
	});
}
