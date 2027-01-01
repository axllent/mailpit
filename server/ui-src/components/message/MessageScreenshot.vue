<script>
import AjaxLoader from "../AjaxLoader.vue";
import CommonMixins from "../../mixins/CommonMixins";
import { domToPng } from "modern-screenshot";
import DOMPurify from "dompurify";
import { applyColorScheme } from "../../utils/colorScheme";
import { replaceSrcset, screenshotProxyURL } from "../../utils/screenshotProxyURL";

export default {
	components: {
		AjaxLoader,
	},

	mixins: [CommonMixins],

	props: {
		message: {
			type: Object,
			default: () => ({}),
		},
	},

	data() {
		return {
			html: false,
			scheme: "light", // light or dark mode of the email
			width: 0, // width of the iframe
			// Body padding added to the left and right of the email, so the content does not touch the edge.
			padding: 8,
			loading: 0,
		};
	},

	methods: {
		initScreenshot(scheme = "light") {
			this.loading = 1;
			this.scheme = scheme;
			this.width = this.screenshotWidth();
			const baseUrl = `${location.protocol}//${location.host}/`;
			// absolute proxy URL
			const proxy = new URL(this.resolve("/proxy"), baseUrl);
			const proxyURL = (src) => screenshotProxyURL(proxy, this.message.ID, src);
			const urlRegex = /(url\(('|")?(https?:\/\/[^)'"]+)('|")?\))/gim;
			// replace any url(...) links in CSS
			const proxyCSS = (css) =>
				css.replaceAll(urlRegex, (match, _url, quote = "", src) =>
					src.indexOf(window.location.origin + window.location.pathname) !== 0
						? `url(${quote}${proxyURL(src)}${quote})`
						: match,
				);

			// remove base tag, if set
			let h = this.message.HTML.replace(/<base .*>/im, "");

			// Outlook hacks - else screenshot returns blank image.
			// Outlook's xmlns:* attributes on the html element are removed by DOMPurify below, so its other
			// attributes such as style (root font-size, used by rem units) and lang are kept.
			h = h.replace(/<o:p><\/o:p>/gm, ""); // remove empty `<o:p></o:p>` tags
			h = h.replace(/<o:/gm, "<"); // replace `<o:p>` tags with `<p>`
			h = h.replace(/<\/o:/gm, "</"); // replace `</o:p>` tags with `</p>`

			// Sanitize HTML before writing to the temporary document.
			// This removes <script>, <noscript>, inline event handlers (on*),
			// SVG <animate>/<set> with xlink:href and other active content
			// that manual tag removal would miss.
			h = DOMPurify.sanitize(h, {
				WHOLE_DOCUMENT: true,
				FORCE_BODY: false,
				ADD_TAGS: ["link", "meta", "o:p", "style"],
				ADD_ATTR: [
					"bordercolor",
					"charset",
					"content",
					"hspace",
					"http-equiv",
					"itemprop",
					"itemscope",
					"itemtype",
					"vertical-align",
					"vlink",
					"vspace",
					"xml:lang",
					"background", // needed for background= URL replacement below
				],
				FORBID_TAGS: ["script", "noscript", "form"],
			});

			// create temporary document to manipulate
			const doc = document.implementation.createHTMLDocument();
			doc.open();
			doc.writeln(h);
			doc.close();

			// remove <meta http-equiv="refresh">, which would navigate the screenshot iframe
			for (const m of doc.querySelectorAll("meta[http-equiv]")) {
				if ((m.getAttribute("http-equiv") || "").trim().toLowerCase() === "refresh") {
					m.remove();
				}
			}

			// replace any url(...) links in <style> blocks
			const styles = doc.getElementsByTagName("style");
			for (const i of styles) {
				i.innerHTML = proxyCSS(i.innerHTML);
			}

			// replace any url(...) links in style attributes
			for (const i of doc.querySelectorAll('[style*="url(" i]')) {
				i.setAttribute("style", proxyCSS(i.getAttribute("style")));
			}

			// replace stylesheet links with proxy links
			const stylesheets = doc.getElementsByTagName("link");
			for (const i of stylesheets) {
				const src = i.getAttribute("href");
				if (
					src &&
					src.match(/^https?:\/\//i) &&
					src.indexOf(window.location.origin + window.location.pathname) !== 0
				) {
					i.setAttribute("href", proxyURL(src));
				}
			}

			// replace images with proxy links
			const images = doc.getElementsByTagName("img");
			for (const i of images) {
				const src = i.getAttribute("src");
				if (
					src &&
					src.match(/^https?:\/\//i) &&
					src.indexOf(window.location.origin + window.location.pathname) !== 0
				) {
					i.setAttribute("src", proxyURL(src));
				}
			}

			// replace responsive images with proxy links
			for (const i of doc.querySelectorAll("img[srcset], source[srcset]")) {
				i.setAttribute(
					"srcset",
					replaceSrcset(i.getAttribute("srcset"), (src) =>
						src.match(/^https?:\/\//i) &&
						src.indexOf(window.location.origin + window.location.pathname) !== 0
							? proxyURL(src)
							: src,
					),
				);
			}

			// replace background="" attributes with proxy links
			const backgrounds = doc.querySelectorAll("[background]");
			for (const i of backgrounds) {
				const src = i.getAttribute("background");

				if (
					src &&
					src.match(/^https?:\/\//i) &&
					src.indexOf(window.location.origin + window.location.pathname) !== 0
				) {
					// replace with proxy link
					i.setAttribute("background", proxyURL(src));
				}
			}

			// Set this before the HTML is loaded, so the browser only loads the <picture> images it needs.
			// The styles are done once loaded, as changes to those are not part of the serialized HTML.
			applyColorScheme(doc, this.scheme);

			// set html with manipulated document content
			this.html = new XMLSerializer().serializeToString(doc);
		},

		// The color behind the email, which is not part of the screenshot as that is of the body only.
		backgroundColor(doc) {
			const root = doc.defaultView.getComputedStyle(doc.documentElement).backgroundColor;
			if (root.startsWith("rgb(")) {
				return root; // set by the email (a transparent color is rgba)
			}

			// what the browser uses, which is dark if the email supports dark mode and is shown in it
			const probe = doc.createElement("div");
			probe.style.setProperty("background-color", "Canvas", "important");
			doc.documentElement.appendChild(probe);
			const canvas = doc.defaultView.getComputedStyle(probe).backgroundColor;
			probe.remove();

			// the preview is transparent if both the email and Mailpit are dark
			if (canvas !== "rgb(255, 255, 255)" && document.documentElement.getAttribute("data-bs-theme") === "dark") {
				return window.getComputedStyle(document.body).backgroundColor;
			}
			return canvas;
		},

		// The width is set before the iframe loads, as the email may use different images depending on it.
		screenshotWidth() {
			let width = document.getElementById("message-view").getBoundingClientRect().width;

			const prev = document.getElementById("preview-html");
			if (prev && prev.getBoundingClientRect().width) {
				width = prev.getBoundingClientRect().width;
			}

			if (width < 300) {
				width = 300;
			}

			// Add the body padding, so the content keeps the intended viewport width.
			// The phone & tablet previews already include this padding in their width.
			const rv = document.getElementById("responsive-view");
			if (!rv || !(rv.classList.contains("phone") || rv.classList.contains("tablet"))) {
				width += this.padding * 2;
			}

			return width;
		},

		doScreenshot() {
			const i = document.getElementById("screenshot-html");

			applyColorScheme(i.contentWindow.document, this.scheme);

			const body = i.contentWindow.document.querySelector("body");

			body.style.padding = this.padding + "px";

			// take screenshot of iframe
			domToPng(body, {
				backgroundColor: this.backgroundColor(i.contentWindow.document),
				height: i.contentWindow.document.body.scrollHeight,
				width: this.width,
				// Safari does not run event listeners in the sandboxed iframe, so the library would wait 30 seconds
				// for its final image to load there. This makes it create that image in this document instead.
				onCreateForeignObjectSvg: (svg) => {
					Object.defineProperty(svg, "ownerDocument", { value: document });
				},
				// the image which the browser chose is used, so it must not choose again from the sources
				filter: (node) => node.nodeName !== "SOURCE" || node.parentNode?.nodeName !== "PICTURE",
				// remove the transparent 8px top and left gap from html object (default browser margins).
				style: {
					margin: "0",
				},
			}).then((dataUrl) => {
				const link = document.createElement("a");
				link.download = this.message.ID + ".png";
				link.href = dataUrl;
				link.click();
				this.loading = 0;
				this.html = false;
			});
		},
	},
};
</script>

<template>
	<iframe
		v-if="html"
		id="screenshot-html"
		:srcdoc="html"
		sandbox="allow-same-origin"
		frameborder="0"
		style="position: absolute; margin-left: -100000px"
		:style="{ width: width + 'px' }"
		@load="doScreenshot"
	>
	</iframe>

	<AjaxLoader :loading="loading" />
</template>
