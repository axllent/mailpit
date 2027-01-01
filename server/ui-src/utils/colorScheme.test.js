import assert from "node:assert/strict";
import test from "node:test";
import { resolveColorScheme, resolveMedia } from "./colorScheme.js";

// Applying these to a document needs a real browser, see e2e/previewbackground.spec.js

const ALWAYS = "(min-width: 0px)";
const NEVER = "(min-width: 9999999px)";

test("prefers-color-scheme is resolved to the scheme", () => {
	assert.equal(resolveMedia("(prefers-color-scheme: dark)", "dark"), ALWAYS);
	assert.equal(resolveMedia("(prefers-color-scheme: dark)", "light"), NEVER);
	assert.equal(resolveMedia("(prefers-color-scheme: light)", "light"), ALWAYS);
	assert.equal(resolveMedia("( Prefers-Color-Scheme:DARK )", "dark"), ALWAYS);
});

test("the rest of the media query is kept", () => {
	assert.equal(
		resolveMedia("screen and (prefers-color-scheme: dark) and (max-width: 480px), print", "dark"),
		`screen and ${ALWAYS} and (max-width: 480px), print`,
	);
	assert.equal(resolveMedia("not (prefers-color-scheme: dark)", "light"), `not ${NEVER}`);
	// control
	for (const media of ["", "print", "(max-width: 480px)", "(prefers-reduced-motion: reduce)"]) {
		assert.equal(resolveMedia(media, "dark"), media);
	}
});

test("color-scheme is only resolved when both schemes are supported", () => {
	assert.equal(resolveColorScheme("light dark", "dark"), "dark");
	assert.equal(resolveColorScheme("dark light", "light"), "light");
	// control
	for (const value of ["", "normal", "light", "dark", "only light"]) {
		assert.equal(resolveColorScheme(value, "dark"), value);
		assert.equal(resolveColorScheme(value, "light"), value);
	}
});
