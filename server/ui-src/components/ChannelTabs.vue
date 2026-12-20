<script>
import { mailbox } from "../stores/mailbox";

export default {
	computed: {
		tabs() {
			return [
				{ id: "all", label: "All", icon: "inbox", unread: mailbox.unread },
				{
					id: "email",
					label: "Email",
					icon: "envelope",
					unread: Math.max(0, mailbox.unread - mailbox.smsUnread),
				},
				{ id: "sms", label: "SMS", icon: "chat-left-text", unread: mailbox.smsUnread },
			];
		},
	},

	methods: {
		target(channel) {
			const query = { ...this.$route.query, channel };
			delete query.start;
			return { path: channel === "all" && !query.q ? "/" : "/search", query };
		},
	},
};
</script>

<template>
	<nav class="nav nav-underline flex-shrink-0 border-bottom px-2 pt-1 gap-3 gap-sm-4" aria-label="Message channels">
		<RouterLink
			v-for="tab in tabs"
			:key="tab.id"
			:to="target(tab.id)"
			class="nav-link d-inline-flex align-items-center gap-1 gap-sm-2"
			:class="{ active: ($route.query.channel || 'all') === tab.id }"
			:aria-current="($route.query.channel || 'all') === tab.id ? 'page' : 'false'"
			:aria-label="tab.label + ', ' + tab.unread + ' unread'"
			:data-testid="'channel-' + tab.id"
		>
			<i class="bi d-none d-sm-inline" :class="'bi-' + tab.icon" aria-hidden="true"></i>
			{{ tab.label }}
			<span v-if="tab.unread" class="badge rounded-pill text-bg-secondary">{{ tab.unread }}</span>
		</RouterLink>
	</nav>
</template>
