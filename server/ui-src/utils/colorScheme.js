// Light / dark mode of the message preview iframe

// Conditions which are always true or false, to replace a prefers-color-scheme condition with.
const ALWAYS = "(min-width: 0px)";
const NEVER = "(min-width: 9999999px)";

// document => Map of media lists, attributes & styles => their original value
const originals = new WeakMap();

/**
 * Resolves the prefers-color-scheme conditions in a media query to the given scheme ("light" or "dark").
 * The rest of the query is unchanged.
 */
export const resolveMedia = (media, scheme) =>
	media.replace(/\(\s*prefers-color-scheme\s*:\s*(light|dark)\s*\)/gi, (_, wanted) =>
		wanted.toLowerCase() === scheme ? ALWAYS : NEVER,
	);

/**
 * Resolves a color-scheme value to the given scheme if it supports both light and dark, otherwise
 * the value is unchanged (the email only supports the one, or does not say).
 */
export const resolveColorScheme = (value, scheme) => {
	const supported = value.toLowerCase().split(/\s+/);
	return supported.includes("light") && supported.includes("dark") ? scheme : value;
};

/**
 * Makes an email document use its own light or dark styles, regardless of the OS / browser preference.
 * There is no browser API for this: an iframe's color-scheme does not change prefers-color-scheme in all
 * browsers. Emails without any light or dark styles are not changed.
 *
 * This can be called repeatedly on the same document, either to change the scheme or to include stylesheets
 * which have loaded since. Rules in remote stylesheets cannot be read, so those keep following the OS.
 *
 * Returns whether the email has any light or dark styles which can be switched.
 */
export const applyColorScheme = (doc, scheme) => {
	if (!originals.has(doc)) {
		originals.set(doc, new Map());
	}
	const seen = originals.get(doc);

	// always resolve from the original value, as the current one may be resolved already
	const update = (target, current, resolve, write) => {
		const original = seen.get(target) ?? current;
		const value = resolve(original, scheme);
		if (!seen.has(target)) {
			if (value === original) {
				return; // nothing to resolve
			}
			seen.set(target, original);
		}
		if (value !== current) {
			write(value);
		}
	};

	const updateMediaList = (list) =>
		update(list, list.mediaText, resolveMedia, (v) => {
			list.mediaText = v;
		});

	const updateAttribute = (el, name, resolve) =>
		update(el, el.getAttribute(name) || "", resolve, (v) => el.setAttribute(name, v));

	const updateStyle = (style) =>
		update(style, style.getPropertyValue("color-scheme"), resolveColorScheme, (v) =>
			style.setProperty("color-scheme", v, style.getPropertyPriority("color-scheme")),
		);

	for (const el of doc.querySelectorAll('meta[name="color-scheme" i]')) {
		updateAttribute(el, "content", resolveColorScheme);
	}
	for (const el of doc.querySelectorAll("source[media]")) {
		updateAttribute(el, "media", resolveMedia);
	}
	for (const el of doc.querySelectorAll('[style*="color-scheme" i]')) {
		updateStyle(el.style);
	}

	// stylesheets and grouping rules still to look at (not recursive, as an email can nest rules deeply)
	const pending = [...doc.styleSheets];
	while (pending.length) {
		const item = pending.pop();
		if (item.media) {
			updateMediaList(item.media);
		}
		if (item.style) {
			updateStyle(item.style);
		}
		if (item.styleSheet) {
			pending.push(item.styleSheet); // @import
		}
		let rules;
		try {
			rules = item.cssRules;
		} catch {
			continue; // remote stylesheet, which browsers do not allow reading
		}
		for (const rule of rules || []) {
			pending.push(rule);
		}
	}

	return seen.size > 0;
};
