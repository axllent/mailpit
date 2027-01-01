import { expect, test } from "@playwright/test";
import { clearMailbox, row, sendMessage } from "./helpers.js";

const html = (page) => page.locator("html");

test.use({ colorScheme: "light" });

test("the auto theme follows the OS when it changes", async ({ page, request }) => {
	await clearMailbox(request);
	await sendMessage(request, {
		subject: "Theme",
		html: '<html><head><meta name="color-scheme" content="light dark"></head><body><p>Hi</p></body></html>',
	});
	await page.goto("./");
	await expect(html(page)).not.toHaveAttribute("data-bs-theme", "dark");
	await row(page, "Theme").click();

	const text = page.frameLocator("#preview-html").getByText("Hi");
	await expect(text).toHaveCSS("color", "rgb(0, 0, 0)");

	// the email follows as well
	await page.emulateMedia({ colorScheme: "dark" });
	await expect(html(page)).toHaveAttribute("data-bs-theme", "dark");
	await expect(text).not.toHaveCSS("color", "rgb(0, 0, 0)");

	await page.emulateMedia({ colorScheme: "light" });
	await expect(html(page)).not.toHaveAttribute("data-bs-theme", "dark");
	await expect(text).toHaveCSS("color", "rgb(0, 0, 0)");
});

test("a selected theme does not change with the OS", async ({ page }) => {
	for (const [theme, os] of [
		["light", "dark"],
		["dark", "light"],
	]) {
		await page.goto("./");
		await page.locator("#theme").selectOption(theme, { force: true });
		await page.emulateMedia({ colorScheme: os });
		await page.waitForTimeout(200); // a change would be immediate
		await expect(html(page)).toHaveAttribute("data-bs-theme", theme);
	}
});
