import { expect, test } from "@playwright/test";
import { PNG_BASE64, clearMailbox, row, sendMessage } from "./helpers.js";

// The HTML preview has no background of its own. Browsers paint it white in dark mode unless the email declares
// dark mode support, in which case its default text is light and needs the dark page behind it (#828, #182).

const PLAIN = '<html><head></head><body><p style="color: #222">Hi</p></body></html>';
const DARK_CAPABLE = '<html><head><meta name="color-scheme" content="light dark"></head><body><p>Hi</p></body></html>';

const WHITE = "255,255,255";

// Colour painted near the bottom of the preview, below the email content.
const paintedColor = async (page) => {
	const png = (await page.locator("#preview-html").screenshot()).toString("base64");
	return page.evaluate(async (data) => {
		const bytes = Uint8Array.from(atob(data), (c) => c.charCodeAt(0));
		const img = await createImageBitmap(new Blob([bytes], { type: "image/png" }));
		const canvas = new OffscreenCanvas(img.width, img.height);
		const ctx = canvas.getContext("2d");
		ctx.drawImage(img, 0, 0);
		return [...ctx.getImageData(Math.floor(img.width / 2), img.height - 20, 1, 1).data].slice(0, 3).join(",");
	}, png);
};

const bodyColor = (page) =>
	page.evaluate(() => getComputedStyle(document.body).backgroundColor.match(/\d+/g).slice(0, 3).join(","));

const expectColor = (page, color) => expect.poll(() => paintedColor(page)).toBe(color);

const open = async (page, request, html) => {
	await sendMessage(request, { subject: "Preview", html });
	await page.goto("./");
	await row(page, "Preview").click();
	await expect(page.frameLocator("#preview-html").getByText("Hi")).toBeVisible();
};

// changes the theme without reloading the page
const setTheme = async (page, theme) => {
	await page.locator("#theme").selectOption(theme, { force: true });
	await expect(page.locator("html")).toHaveAttribute("data-bs-theme", theme);
};

test.use({ colorScheme: "dark" });

test.beforeEach(async ({ request }) => {
	await clearMailbox(request);
});

test("an email without dark mode support stays white in the dark theme", async ({ page, request }) => {
	await open(page, request, PLAIN);
	expect(await bodyColor(page)).not.toBe(WHITE);
	await expectColor(page, WHITE);

	await page.getByTitle("Switch to phone view").click();
	await expectColor(page, WHITE);
});

test("an email with dark mode support shows the dark page behind it", async ({ page, request }) => {
	await open(page, request, DARK_CAPABLE);
	const dark = await bodyColor(page);
	expect(dark).not.toBe(WHITE);
	await expectColor(page, dark);

	// not the grey of the device frame
	await page.getByTitle("Switch to phone view").click();
	await expectColor(page, dark);
});

test("an email without dark mode support stays white when switching themes", async ({ page, request }) => {
	await open(page, request, PLAIN);
	for (const theme of ["light", "dark", "light", "dark"]) {
		await setTheme(page, theme);
		await expectColor(page, WHITE);
	}
});

// every way an email can have light and dark styles
const THEMED = `<html><head><meta name="color-scheme" content="light dark">
<style>
	#media, #attr { color: rgb(1, 1, 1) }
	@media (prefers-color-scheme: dark) { #media { color: rgb(2, 2, 2) } }
	@supports (color: red) { @media screen and (prefers-color-scheme: light) { #nested { color: rgb(1, 1, 1) } } }
	@media screen and (prefers-color-scheme: dark) { @media (min-width: 1px) { #nested { color: rgb(2, 2, 2) } } }
	#scheme { color-scheme: light dark; color: CanvasText }
	#lightonly { color-scheme: light; color: CanvasText }
</style>
<style media="(prefers-color-scheme: dark)">#attr { color: rgb(2, 2, 2) }</style>
</head><body>
<p>Hi</p><p id="media">a</p><p id="nested">b</p><p id="attr">c</p><p id="scheme">d</p><p id="lightonly">e</p>
<picture><source srcset="http://img.test/dark.png" media="(prefers-color-scheme: dark)"><img src="http://img.test/light.png"></picture>
</body></html>`;

const emailMode = (page) =>
	page.locator("#preview-html").evaluate((iframe) => {
		const win = iframe.contentWindow;
		const doc = win.document;
		const color = (id) => win.getComputedStyle(doc.getElementById(id)).color;
		const styled = (id) => ({ "rgb(1, 1, 1)": "light", "rgb(2, 2, 2)": "dark" })[color(id)];
		// default text is black, or near-white in dark mode
		const text = (c) => (c === "rgb(0, 0, 0)" ? "light" : "dark");
		return {
			media: styled("media"),
			nested: styled("nested"),
			attr: styled("attr"),
			scheme: text(color("scheme")),
			lightOnly: text(color("lightonly")),
			body: text(win.getComputedStyle(doc.body).color),
			picture: doc.querySelector("img").currentSrc.includes("dark.png") ? "dark" : "light",
		};
	});

const mode = (m) => ({ media: m, nested: m, attr: m, scheme: m, lightOnly: "light", body: m, picture: m });

const schemeToggle = (page) => page.getByTestId("toggle-email-scheme");

test("the light/dark button is only shown for emails with light or dark styles", async ({ page, request }) => {
	await open(page, request, PLAIN);
	await page.waitForTimeout(500); // the button would be added once the email has loaded
	await expect(schemeToggle(page)).toHaveCount(0);

	await clearMailbox(request);
	await open(page, request, DARK_CAPABLE);
	await expect(schemeToggle(page)).toBeVisible();
	await page.locator("#nav-html-source-tab").click();
	await expect(schemeToggle(page)).toHaveCount(0);
});

for (const os of ["light", "dark"]) {
	test.describe(`with the OS in ${os} mode`, () => {
		test.use({ colorScheme: os });

		test.beforeEach(({ page }) =>
			page.route("http://img.test/*", (route) =>
				route.fulfill({ contentType: "image/png", body: Buffer.from(PNG_BASE64, "base64") }),
			),
		);

		test("the email follows the Mailpit theme, also when it changes", async ({ page, request }) => {
			await open(page, request, THEMED);
			await expect.poll(() => emailMode(page)).toEqual(mode(os)); // "auto" theme
			for (const theme of ["dark", "light", "dark", "light"]) {
				await setTheme(page, theme);
				await expect.poll(() => emailMode(page)).toEqual(mode(theme));
				await expectColor(page, await bodyColor(page));
			}
		});

		test("the email can be switched without changing the Mailpit theme", async ({ page, request }) => {
			const other = os === "dark" ? "light" : "dark";
			await open(page, request, THEMED);
			const mailpit = await bodyColor(page);

			await expect(schemeToggle(page)).toHaveAttribute("title", `Show this email in ${other} mode`);
			await schemeToggle(page).click();
			await expect.poll(() => emailMode(page)).toEqual(mode(other));
			await expect(schemeToggle(page)).toHaveAttribute("title", `Show this email in ${os} mode`);
			expect(await bodyColor(page)).toBe(mailpit);
			// browsers paint a background which suits the email, not the page behind it
			if (other === "light") {
				await expectColor(page, WHITE);
			} else {
				await expect
					.poll(async () => Math.max(...(await paintedColor(page)).split(",").map(Number)))
					.toBeLessThan(64);
			}

			await schemeToggle(page).click();
			await expect.poll(() => emailMode(page)).toEqual(mode(os));

			// changing the Mailpit theme resets it
			await schemeToggle(page).click();
			await expect.poll(() => emailMode(page)).toEqual(mode(other));
			await setTheme(page, other);
			await setTheme(page, os);
			await expect.poll(() => emailMode(page)).toEqual(mode(os));

			// and so does opening the message again
			await schemeToggle(page).click();
			await expect.poll(() => emailMode(page)).toEqual(mode(other));
			await page.goto("./");
			await row(page, "Preview").click();
			await expect(schemeToggle(page)).toHaveAttribute("title", `Show this email in ${other} mode`);
			await expect.poll(() => emailMode(page)).toEqual(mode(os));
		});

		test("remote stylesheets with a media attribute follow the Mailpit theme", async ({ page, request }) => {
			await page.route("http://css.test/*", (route) =>
				route.fulfill({ contentType: "text/css", body: "#remote { color: rgb(2, 2, 2) }" }),
			);
			const link = '<link rel="stylesheet" href="http://css.test/a.css" media="(prefers-color-scheme: dark)">';
			const style = "<style>#remote { color: rgb(1, 1, 1) }</style>";
			await open(page, request, `<html><head>${style}${link}</head><body>Hi<p id="remote">a</p></body></html>`);
			for (const theme of ["dark", "light", "dark", "light"]) {
				await setTheme(page, theme);
				await expect(page.frameLocator("#preview-html").locator("#remote")).toHaveCSS(
					"color",
					theme === "dark" ? "rgb(2, 2, 2)" : "rgb(1, 1, 1)",
				);
			}
		});

		test("the email follows the Mailpit theme before its images have loaded", async ({ page, request }) => {
			const theme = os === "dark" ? "light" : "dark";
			await page.addInitScript((t) => localStorage.setItem("mp-theme", t), theme);
			await page.route("**/slow.png", () => {}); // never answered
			await open(page, request, THEMED.replace("</body>", '<img src="http://slow.test/slow.png"></body>'));
			await expect.poll(() => emailMode(page)).toEqual(mode(theme));
		});
	});
}
