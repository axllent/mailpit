// Encode the message ID and asset URL in the query format used by the proxy handler.
export function screenshotProxyURL(proxy, messageID, assetURL) {
	const url = new URL(proxy);
	// btoa() only accepts bytes, and the URL may contain any character
	const bytes = new TextEncoder().encode(messageID + ":" + assetURL);
	url.searchParams.set("data", btoa(Array.from(bytes, (b) => String.fromCharCode(b)).join("")));
	return url.href;
}

// Each address of a srcset attribute, and its optional size. An address may contain commas, but does not start
// or end with one. This must match the same addresses as srcsetRe in server/handlers/proxy.go.
const srcsetRe = /([^\t\n\f\r ,][^\t\n\f\r ]*[^\t\n\f\r ,]|[^\t\n\f\r ,])([\t\n\f\r ][^,]*)?(,|$)/g;

// Replace each address of a srcset attribute using the callback, keeping the sizes.
export function replaceSrcset(srcset, replace) {
	return srcset.replace(srcsetRe, (_match, url, size = "", end) => replace(url) + size + end);
}
