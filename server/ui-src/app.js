import App from "./App.vue";
import router from "./router";
import { createApp } from "vue";
import mitt from "mitt";
import axios from "axios";
import { isSessionExpired, loginURL } from "./utils/session";

import "./assets/styles.scss";
import "bootstrap-icons/font/bootstrap-icons.scss";
import "bootstrap";
import "vue-css-donut-chart/src/styles/main.css";

// return to the sign-in page once an account session has ended
axios.interceptors.response.use(null, (error) => {
	if (isSessionExpired(error)) {
		window.location.assign(loginURL(document.getElementById("app").dataset.webroot, window.location));
		// leave the request pending, as the page is being replaced
		return new Promise(() => {});
	}

	return Promise.reject(error);
});

const app = createApp(App);

// Global event bus used to subscribe to websocket events
// such as message deletes, updates & truncation.
const eventBus = mitt();
app.provide("eventBus", eventBus);

app.use(router);
app.mount("#app");
