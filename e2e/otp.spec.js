import { test, expect } from "@playwright/test";
import { apiMessages, clearMailbox, messageRows, sendMessage } from "./helpers.js";

test("copy a code from the inbox without opening or reading the email", async ({ page, request, context }) => {
	await clearMailbox(request);
	await context.grantPermissions(["clipboard-read", "clipboard-write"]);
	await sendMessage(request, { subject: "Sign in", html: "<p>Your OTP is <b>001234</b>.</p>" });
	await sendMessage(request, { subject: "Invoice 123456" });
	await page.goto("./");
	await expect(messageRows(page)).toHaveCount(2);
	await expect(messageRows(page).getByRole("button")).toHaveCount(1);
	await page.getByRole("button", { name: "Copy one-time code 001234" }).click();
	await expect(page.getByRole("button", { name: "Copied 001234" })).toBeVisible();
	expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("001234");
	expect((await apiMessages(request)).unread).toBe(2);
});

test("copy a link from the inbox without following it", async ({ page, request, context }) => {
	await clearMailbox(request);
	await context.grantPermissions(["clipboard-read", "clipboard-write"]);
	await sendMessage(request, {
		subject: "Confirm",
		html: '<a href="https://example.test/Confirm?token=AbC&amp;part=2">Click here</a>',
	});
	await page.goto("./");
	await messageRows(page).getByRole("button", { name: "Copy URL" }).click();
	await expect(page.getByRole("button", { name: "URL copied" })).toBeVisible();
	expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
		"https://example.test/Confirm?token=AbC&part=2",
	);
	expect((await apiMessages(request)).unread).toBe(1);
});
