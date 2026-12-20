import { expect, test } from "@playwright/test";
import { apiMessages, clearMailbox, messageRows, row, sendMessage } from "./helpers.js";

// Runs against an instance started with `--webroot /mailpit/`. The routing, API calls, static assets
// and websocket must all honour the prefix, which the Go tests cannot verify from the browser's side.

test.beforeEach(async ({ request }) => {
	await clearMailbox(request);
});

test("the UI works end to end under a webroot", async ({ page, request }) => {
	const failed = [];
	page.on("response", (r) => {
		if (r.status() >= 400) failed.push(`${r.status()} ${r.url()}`);
	});

	await page.goto("./");
	await expect(page.getByText("No messages in your mailbox")).toBeVisible();

	// live update proves the websocket connected on the prefixed path
	await sendMessage(request, { subject: "Under webroot", html: "<p>webroot body</p>" });
	const message = row(page, "Under webroot");
	await expect(message).toBeVisible();

	// client-side routing and the message API keep the prefix
	await message.click();
	await expect(page).toHaveURL(/\/mailpit\/view\/[^/]+$/);
	await expect(page.frameLocator("#preview-html").locator("p")).toHaveText("webroot body");

	// the raw source is loaded through a prefixed API URL inside an iframe
	await page.locator("#nav-raw-tab").click();
	await expect(page.frameLocator("#nav-raw iframe").locator("body")).toContainText("Under webroot");

	// a reload on a deep link must be served by the server under the prefix
	await page.reload();
	await expect(page.frameLocator("#preview-html").locator("p")).toHaveText("webroot body");

	expect(failed).toEqual([]);
});

const sendSMS = async (request, body, from = "+15550199") => {
	const res = await request.post("2010-04-01/Accounts/AC123/Messages.json", {
		form: { To: "+15550100", From: from, Body: body },
	});
	expect(res.status()).toBe(201);
};

test("live SMS capture and OTP copy under a webroot", async ({ page, request, context }) => {
	await context.grantPermissions(["clipboard-read", "clipboard-write"]);
	await page.goto("./");
	await expect(page.getByText("No messages in your mailbox")).toBeVisible();
	await sendSMS(request, "Verification code: 004321", "MyApp");
	const sms = row(page, "Text message");
	await expect(sms).toContainText("MyApp");
	await expect(sms).toContainText("To: +15550100");
	await sms.getByRole("button", { name: "Copy one-time code 004321" }).click();
	await expect(sms.getByRole("button", { name: "Copied 004321" })).toBeVisible();
	expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("004321");
	await sms.getByRole("link", { name: "SMS", exact: true }).click();
	await expect(page).toHaveURL((url) => url.pathname.endsWith("/search") && url.searchParams.get("q") === "tag:SMS");
	await expect(sms.getByRole("button", { name: "Copy one-time code 004321" })).toBeVisible();
	expect((await (await request.get("api/v1/messages")).json()).unread).toBe(1);
});

test("channel tabs remember the inbox, preserve searches and scope bulk actions", async ({
	page,
	request,
	context,
}) => {
	await context.grantPermissions(["clipboard-read", "clipboard-write"]);
	const link = "https://example.test/Confirm?token=AbC&part=2";
	await sendMessage(request, {
		subject: "Confirm email",
		html: '<a href="https://example.test/Confirm?token=AbC&amp;part=2">Click here</a>',
		tags: ["SMS"],
	});
	await sendSMS(request, "Confirm 123456 is your OTP. " + link);
	await page.goto("./");
	const all = page.getByTestId("channel-all");
	const email = page.getByTestId("channel-email");
	const sms = page.getByTestId("channel-sms");
	await expect(all).toHaveAccessibleName("All, 2 unread");
	await expect(email).toHaveAccessibleName("Email, 1 unread");
	await expect(sms).toHaveAccessibleName("SMS, 1 unread");
	await email.click();
	await expect(messageRows(page)).toHaveCount(1);
	await row(page, "Confirm email").getByRole("button", { name: "Copy URL" }).click();
	await expect(page.getByRole("button", { name: "URL copied" })).toBeVisible();
	expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(link);
	await sms.click();
	await expect(row(page, "Confirm email")).toHaveCount(0);
	await expect(messageRows(page)).toHaveCount(1);
	await messageRows(page).getByRole("button", { name: "Copy URL" }).click();
	await expect(page.getByRole("button", { name: "URL copied" })).toBeVisible();
	expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(link);
	expect((await apiMessages(request)).unread).toBe(2);
	await page.goto("./");
	await expect(sms).toHaveClass(/active/);
	await sendSMS(request, "Another message");
	await expect(messageRows(page)).toHaveCount(2);
	await expect(sms).toHaveAccessibleName("SMS, 2 unread");
	const search = page.getByLabel("Search mailbox");
	await search.fill("Confirm");
	await search.press("Enter");
	await expect(messageRows(page)).toHaveCount(1);
	await email.click();
	await expect(search).toHaveValue("Confirm");
	await expect(row(page, "Confirm email")).toBeVisible();
	await sms.click();
	await expect(row(page, "Confirm email")).toHaveCount(0);
	await page.getByRole("button", { name: "Mark all read" }).click();
	await page.locator("#MarkAllReadModal").getByRole("button", { name: "Confirm" }).click();
	await expect(sms).toHaveAccessibleName("SMS, 1 unread");
	await expect(email).toHaveAccessibleName("Email, 1 unread");
	await all.click();
	await expect(messageRows(page)).toHaveCount(2);
	await search.fill("");
	await search.press("Enter");
	await expect(messageRows(page)).toHaveCount(3);
	await sms.click();
	await expect(messageRows(page)).toHaveCount(2);
	await page.getByRole("button", { name: "Delete all" }).click();
	await page.locator("#DeleteAllModal").getByRole("button", { name: "Delete" }).click();
	await expect(page.getByText("No SMS messages")).toBeVisible();
	expect((await apiMessages(request)).messages.map((message) => message.Subject)).toEqual(["Confirm email"]);
});

test("mobile tabs support browser history and returning from a message", async ({ page, request }) => {
	await page.setViewportSize({ width: 360, height: 740 });
	await sendMessage(request, { subject: "Email only" });
	await sendSMS(request, "Code: 003456 https://example.test/login");
	await page.goto("./");
	await expect(messageRows(page)).toHaveCount(2);
	await page.getByTestId("channel-sms").click();
	await expect(messageRows(page)).toHaveCount(1);
	await expect(page.getByRole("button", { name: "Copy URL" })).toBeInViewport();
	await expect(page.getByRole("button", { name: "Copy one-time code 003456" })).toBeInViewport();
	await page.goBack();
	await expect(messageRows(page)).toHaveCount(2);
	await page.goForward();
	await expect(messageRows(page)).toHaveCount(1);
	await messageRows(page).getByTestId("message-subject").click();
	await expect(page).toHaveURL(/\/view\//);
	await page.goBack();
	await expect(page.getByTestId("channel-sms")).toHaveClass(/active/);
	await expect(messageRows(page)).toHaveCount(1);
});

test("a refresh queued by a tab does not replace the list after leaving it", async ({ page, request }) => {
	await sendMessage(request, { subject: "Email only" });
	await sendSMS(request, "Delete me");
	await page.goto("./?channel=sms");
	await expect(messageRows(page)).toHaveCount(1);
	const id = (await apiMessages(request)).messages.find((message) => message.SMS).ID;
	await request.delete("api/v1/messages", { data: { IDs: [id] } });
	await expect(messageRows(page)).toHaveCount(0);
	await page.getByTestId("channel-all").click();
	await expect(row(page, "Email only")).toBeVisible();
	// longer than the delay before a deletion refreshes the list
	await page.waitForTimeout(1000);
	await expect(row(page, "Email only")).toBeVisible();
});
