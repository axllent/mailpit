<script>
export default {
	props: {
		message: { type: Object, required: true },
	},

	data() {
		return { copied: "", timer: null };
	},

	beforeUnmount() {
		clearTimeout(this.timer);
	},

	methods: {
		async copy(field) {
			const value = this.message[field];
			try {
				await navigator.clipboard.writeText(value);
				this.copied = field;
				clearTimeout(this.timer);
				this.timer = setTimeout(() => (this.copied = ""), 2000);
			} catch {
				// The Clipboard API can be unavailable on plain HTTP or denied by the browser.
				window.prompt(field === "OTP" ? "Copy this one-time code" : "Copy this URL", value);
			}
		},
	},
};
</script>

<template>
	<div v-if="message.OTP || message.URL" class="float-end d-flex gap-1 ms-2 flex-wrap justify-content-end">
		<button
			v-if="message.OTP"
			type="button"
			class="btn btn-sm btn-outline-primary font-monospace text-nowrap privacy"
			:aria-label="(copied === 'OTP' ? 'Copied ' : 'Copy one-time code ') + message.OTP"
			:title="copied === 'OTP' ? 'Copied' : 'Copy one-time code'"
			@click.stop.prevent="copy('OTP')"
			@keydown.stop
		>
			<i class="bi" :class="copied === 'OTP' ? 'bi-check-lg' : 'bi-clipboard'" aria-hidden="true"></i>
			{{ message.OTP }}
		</button>
		<button
			v-if="message.URL"
			type="button"
			class="btn btn-sm btn-outline-secondary text-nowrap"
			:aria-label="copied === 'URL' ? 'URL copied' : 'Copy URL'"
			:title="copied === 'URL' ? 'URL copied' : 'Copy URL: ' + message.URL"
			@click.stop.prevent="copy('URL')"
			@keydown.stop
		>
			<i class="bi" :class="copied === 'URL' ? 'bi-check-lg' : 'bi-link-45deg'" aria-hidden="true"></i>
			URL
		</button>
	</div>
</template>
