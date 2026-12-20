import { createRouter, createWebHistory } from "vue-router";
import MailboxView from "../views/MailboxView.vue";
import MessageView from "../views/MessageView.vue";
import NotFoundView from "../views/NotFoundView.vue";
import SearchView from "../views/SearchView.vue";

const d = document.getElementById("app");
let webroot = "/";
if (d) {
	webroot = d.dataset.webroot;
}

// paths are relative to webroot
const router = createRouter({
	history: createWebHistory(webroot),
	routes: [
		{
			path: "/",
			component: MailboxView,
		},
		{
			path: "/search",
			component: SearchView,
		},
		{
			path: "/view/:id",
			component: MessageView,
		},
		{
			path: "/:pathMatch(.*)*",
			name: "NotFound",
			component: NotFoundView,
		},
	],
});

// Keep channel selection separate from free text. Search, tags, pagination
// and message navigation can then use their existing URLs within a channel.
const channelKey = "mp-channel:" + webroot;
const enabled = d?.dataset.sms === "true";
router.beforeEach((to, from) => {
	if (!enabled || (to.path !== "/" && to.path !== "/search" && !to.path.startsWith("/view/"))) return;
	const saved = !from.matched.length && to.path === "/" ? localStorage.getItem(channelKey) : null;
	const selected = to.query.channel ?? from.query.channel ?? saved;
	const channel = selected === "email" || selected === "sms" ? selected : "all";
	if (channel === "all" && to.path.startsWith("/view/")) return;
	const path = to.path === "/" && channel !== "all" ? "/search" : to.path;
	if (path !== to.path || to.query.channel !== channel) {
		return { path, query: { ...to.query, channel }, hash: to.hash };
	}
});

router.afterEach((to, from, failure) => {
	if (!enabled || failure || (to.path !== "/" && to.path !== "/search")) return;
	const channel = to.query.channel;
	if (channel === "sms" || channel === "email") localStorage.setItem(channelKey, channel);
	else localStorage.removeItem(channelKey);
});

export default router;
