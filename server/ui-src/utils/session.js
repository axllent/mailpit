// Account sign-in handling, only relevant when Mailpit runs with accounts enabled.

// Whether an Axios error means that the account session has ended. The server asks for a
// "Bearer" token only when accounts are enabled, so password file (basic) auth is not affected.
export const isSessionExpired = (error) =>
	error?.response?.status === 401 && String(error.response.headers?.["www-authenticate"] || "").startsWith("Bearer");

// The sign-in page URL, which returns to the current page afterwards.
export const loginURL = (webroot, location) =>
	webroot + "login?next=" + encodeURIComponent(location.pathname + location.search);
