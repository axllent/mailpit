import { expect, test } from "@playwright/test";
import { PNG_BASE64, clearMailbox, row, sendMessage } from "./helpers.js";

// HTML screenshots use the light or dark mode the email is previewed in, not that of the OS (#828).

const block = '<div id="block" style="height: 100px"></div>';
const styles = `<style>
	#block { background: rgb(10, 20, 30) }
	@media (prefers-color-scheme: dark) { #block { background: rgb(200, 100, 50) } }
</style>`;
const THEMED = `<html><head><meta name="color-scheme" content="light dark">${styles}</head><body>${block}<p>Hi</p></body></html>`;
const NO_DARK_BACKGROUND = `<html><head>${styles}</head><body>${block}<p>Hi</p></body></html>`;
const ROOT_BACKGROUND = `<html style="background: rgb(1, 2, 3)"><head>${styles}</head><body>${block}<p>Hi</p></body></html>`;

const LIGHT_BLOCK = "10,20,30";
const DARK_BLOCK = "200,100,50";
const WHITE = "255,255,255";

const open = async (page, request, html) => {
	// keep the image rather than downloading it
	await page.addInitScript(() => {
		const click = HTMLAnchorElement.prototype.click;
		HTMLAnchorElement.prototype.click = function () {
			if (this.download.endsWith(".png")) {
				window.screenshotURL = this.href;
			} else {
				click.call(this);
			}
		};
	});
	await sendMessage(request, { subject: "Screenshot", html });
	await page.goto("./");
	await row(page, "Screenshot").click();
	await expect(page.frameLocator("#preview-html").getByText("Hi")).toBeVisible();
};

// takes a screenshot, and returns the color of the block and that behind the email
const screenshot = async (page) => {
	await page.evaluate(() => delete window.screenshotURL);
	await page.getByRole("button", { name: "Download" }).click();
	await page.getByRole("button", { name: "HTML screenshot" }).click();
	await page.waitForFunction(() => window.screenshotURL);
	return page.evaluate(async () => {
		const img = new Image();
		img.src = window.screenshotURL;
		await img.decode();
		const canvas = document.createElement("canvas");
		canvas.width = img.width;
		canvas.height = img.height;
		const ctx = canvas.getContext("2d");
		ctx.drawImage(img, 0, 0);
		const at = (x, y) => [...ctx.getImageData(x, y, 1, 1).data].slice(0, 3).join(",");
		return { block: at(Math.floor(img.width / 2), 50), background: at(3, 3) };
	});
};

const bodyColor = (page) =>
	page.evaluate(() => getComputedStyle(document.body).backgroundColor.match(/\d+/g).slice(0, 3).join(","));

test.beforeEach(async ({ request }) => {
	await clearMailbox(request);
});

for (const os of ["light", "dark"]) {
	test.describe(`with the OS in ${os} mode`, () => {
		test.use({ colorScheme: os });

		test("the screenshot matches the preview", async ({ page, request }) => {
			await open(page, request, THEMED);
			const light = { block: LIGHT_BLOCK, background: WHITE };

			if (os === "light") {
				expect(await screenshot(page)).toEqual(light);
				await page.getByTestId("toggle-email-scheme").click();
				const dark = await screenshot(page);
				expect(dark.block).toBe(DARK_BLOCK);
				expect(Math.max(...dark.background.split(",").map(Number))).toBeLessThan(64);
			} else {
				expect(await screenshot(page)).toEqual({ block: DARK_BLOCK, background: await bodyColor(page) });
				await page.getByTestId("toggle-email-scheme").click();
				expect(await screenshot(page)).toEqual(light);
			}
		});

		test("the background is white unless the email supports dark mode or sets one", async ({ page, request }) => {
			const block = os === "dark" ? DARK_BLOCK : LIGHT_BLOCK;
			await open(page, request, NO_DARK_BACKGROUND);
			expect(await screenshot(page)).toEqual({ block, background: WHITE });

			await clearMailbox(request);
			await open(page, request, ROOT_BACKGROUND);
			expect(await screenshot(page)).toEqual({ block, background: "1,2,3" });
		});
	});
}

// Images are solid colors by name. Any address which is not proxied is blocked by the content security policy.
const routeImages = async (page) => {
	const colors = { "dark.png": DARK_BLOCK, "light.png": LIGHT_BLOCK, "narrow.png": "1,1,1", "wide.png": "2,2,2" };
	const image = (url) => ({
		contentType: "image/svg+xml",
		body: `<svg xmlns="http://www.w3.org/2000/svg" width="900" height="100"><rect width="900" height="100" fill="rgb(${colors[url.split("/").pop()]})"/></svg>`,
	});
	await page.route("http://img.test/**", (route) => route.fulfill(image(route.request().url())));
	await page.route("**/proxy?*", (route) =>
		route.fulfill(image(atob(new URL(route.request().url()).searchParams.get("data")))),
	);
};

const img = (attributes) => `<img style="display: block; width: 100%; height: 100px" ${attributes}>`;
const email = (content) =>
	`<html><head><meta name="color-scheme" content="light dark"></head><body>${content}<p>Hi</p></body></html>`;

test("images for light and dark mode are included", async ({ page, request }) => {
	await routeImages(page);
	const source = '<source srcset="http://img.test/w_1,h_1/dark.png 1x" media="(prefers-color-scheme: dark)">';
	await open(page, request, email(`<picture>${source}${img('src="http://img.test/light.png"')}</picture>`));
	expect((await screenshot(page)).block).toBe(LIGHT_BLOCK);
	await page.getByTestId("toggle-email-scheme").click();
	expect((await screenshot(page)).block).toBe(DARK_BLOCK);
});

test("images chosen by width match the preview", async ({ page, request }) => {
	await routeImages(page);
	const source = '<source srcset="http://img.test/narrow.png" media="(max-width: 480px)">';
	await open(page, request, email(`<picture>${source}${img('src="http://img.test/wide.png"')}</picture>`));
	expect((await screenshot(page)).block).toBe("2,2,2");
	await page.getByTitle("Switch to phone view").click();
	await expect(page.locator("#responsive-view")).toHaveCSS("width", "376px");
	expect((await screenshot(page)).block).toBe("1,1,1");
});

for (const [name, content] of [
	["srcset images", img('src="http://img.test/light.png" srcset="http://img.test/dark.png 1x"')],
	...["", "'", "&quot;"].map((quote) => [
		`inline background images (quote: ${quote || "none"})`,
		`<div style="height: 100px; background: url(${quote}http://img.test/dark.png${quote})"></div>`,
	]),
]) {
	test(`${name} are included`, async ({ page, request }) => {
		await routeImages(page);
		await open(page, request, email(content));
		expect((await screenshot(page)).block).toBe(DARK_BLOCK);
	});
}

test("image addresses are not changed", async ({ page, request }) => {
	// "&copy" is also an HTML entity, and must not become a copyright sign
	const names = ["img", "style", "background", "inline"];
	const url = (name) => `http://img.test/${name}.png?a=1&copy=2`;
	const attribute = (name) => url(name).replaceAll("&", "&amp;");

	const proxied = new Set();
	const image = { contentType: "image/png", body: Buffer.from(PNG_BASE64, "base64") };
	await page.route("http://img.test/**", (route) => route.fulfill(image));
	await page.route("**/proxy?*", (route) => {
		const data = Buffer.from(new URL(route.request().url()).searchParams.get("data"), "base64").toString();
		proxied.add(data.slice(data.indexOf(":") + 1));
		return route.fulfill(image);
	});

	await open(
		page,
		request,
		`<html><head><style>p { background: url("${url("style")}") }</style></head><body><img src="${attribute("img")}">
		<table><tr><td background="${attribute("background")}"><p>Hi</p></td></tr></table>
		<div style="background: url(&quot;${attribute("inline")}&quot;)">x</div></body></html>`,
	);
	await screenshot(page);
	expect([...proxied].sort()).toEqual(names.map(url).sort());
});
