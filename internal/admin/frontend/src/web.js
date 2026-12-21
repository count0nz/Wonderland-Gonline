import { reactive } from "vue";

// Shared player web-session state for /login, /account and /shop.
// The session itself lives in the server-set cookie; only the CSRF token
// and the last known account snapshot are kept, in memory only.
export const webState = reactive({ loaded: false, user: null, csrfToken: "" });

export class WebAPIError extends Error {
	constructor(message, status, data) {
		super(message);
		this.name = "WebAPIError";
		this.status = status;
		this.data = data;
	}
}

function setSession(data) {
	webState.user = data
		? {
				username: data.username,
				im: data.im ?? 0,
				im_bonus: data.im_bonus ?? 0,
				characters: data.characters ?? [],
			}
		: null;
	webState.csrfToken = data?.csrf_token ?? "";
	webState.loaded = true;
}

export function resetWebState() {
	webState.loaded = false;
	webState.user = null;
	webState.csrfToken = "";
}

export async function webRequest(path, { method = "GET", body, csrf = false } = {}) {
	const headers = { Accept: "application/json" };
	if (body !== undefined) headers["Content-Type"] = "application/json";
	if (csrf && webState.csrfToken) headers["X-CSRF-Token"] = webState.csrfToken;
	const response = await fetch(path, {
		method,
		headers,
		credentials: "same-origin",
		body: body === undefined ? undefined : JSON.stringify(body),
	});
	const text = await response.text();
	let data = null;
	try {
		data = text ? JSON.parse(text) : null;
	} catch {
		throw new WebAPIError(
			`Invalid server response (${response.status}).`,
			response.status,
			null,
		);
	}
	if (!response.ok) {
		throw new WebAPIError(
			data?.error || `Request failed (${response.status}).`,
			response.status,
			data,
		);
	}
	return data;
}

// Fetch the current session once per page load; pass force to refresh
// balances/characters after a purchase. Resolves to the user or null.
export async function loadMe(force = false) {
	if (webState.loaded && !force) return webState.user;
	try {
		setSession(await webRequest("/api/web/me"));
	} catch (e) {
		if (e.status === 401) setSession(null);
		else {
			webState.loaded = true;
			throw e;
		}
	}
	return webState.user;
}

export async function webLogin(username, password) {
	const data = await webRequest("/api/web/login", {
		method: "POST",
		body: { username, password },
	});
	setSession(data);
	return webState.user;
}

export async function webLogout() {
	try {
		await webRequest("/api/web/logout", { method: "POST", body: {}, csrf: true });
	} finally {
		setSession(null);
	}
}

// Mutating call carrying the in-memory CSRF token.
export function webMutate(path, body) {
	return webRequest(path, { method: "POST", body, csrf: true });
}

export function applyBalances(data) {
	if (!webState.user || !data) return;
	if (data.im !== undefined) webState.user.im = data.im;
	if (data.im_bonus !== undefined) webState.user.im_bonus = data.im_bonus;
}

// One key per purchase attempt: generated when the attempt is confirmed,
// reused if that attempt is retried, replaced for the next attempt.
export function newIdempotencyKey() {
	if (globalThis.crypto?.randomUUID) return globalThis.crypto.randomUUID();
	const bytes = new Uint8Array(16);
	globalThis.crypto.getRandomValues(bytes);
	bytes[6] = (bytes[6] & 0x0f) | 0x40;
	bytes[8] = (bytes[8] & 0x3f) | 0x80;
	const hex = [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("");
	return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

// Only allow same-site web pages as a post-login destination.
export function safeNext(value) {
	if (!value || typeof value !== "string") return "/account";
	const path = value.split(/[?#]/)[0].replace(/\/$/, "") || "/";
	if (["/account", "/shop", "/login", "/register"].includes(path)) return value;
	return "/account";
}

export function navigate(path) {
	window.location.assign(path);
}

export function loginRedirect(next) {
	navigate(`/login?next=${encodeURIComponent(next)}`);
}
