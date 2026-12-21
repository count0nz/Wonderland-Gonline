import { mount, flushPromises } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App.vue";
import Login from "./Login.vue";
import Account from "./Account.vue";
import Shop from "./Shop.vue";
import RecipientPicker from "./RecipientPicker.vue";
import { webState, resetWebState, loadMe, webMutate, safeNext } from "./web.js";

const assign = vi.fn();
function stubLocation(pathname = "/login", search = "", hash = "") {
	assign.mockClear();
	Object.defineProperty(window, "location", {
		configurable: true,
		value: {
			pathname,
			search,
			hash,
			assign,
			href: `http://localhost${pathname}${search}${hash}`,
		},
	});
}
function json(data, status = 200) {
	return new Response(JSON.stringify(data), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}
const me = {
	username: "Player0001",
	im: 500,
	im_bonus: 100,
	characters: [{ id: 7, name: "Hero", level: 42, gold: 1000 }],
	csrf_token: "csrf-test",
};
function seedUser() {
	resetWebState();
	webState.loaded = true;
	webState.csrfToken = "csrf-test";
	webState.user = {
		username: me.username,
		im: me.im,
		im_bonus: me.im_bonus,
		characters: me.characters,
	};
}
const mallItems = [
	{
		item_id: 101,
		name: "Angel Wing",
		category: "Travel",
		category_id: 3,
		point_cost: 50,
		count: 5,
		order: 2,
		hot: true,
		new: false,
		limited: false,
		badge: "",
		original_price: 100,
		discount: 50,
	},
	{
		item_id: 102,
		name: "Health Potion",
		category: "Recovery",
		category_id: 4,
		point_cost: 10,
		count: 1,
		order: 1,
		hot: false,
		new: true,
		limited: true,
		badge: "Sale",
		original_price: 0,
		discount: 0,
	},
];
function button(wrapper, text) {
	return wrapper.findAll("button").find((b) => b.text() === text);
}
function callsTo(fetch, path) {
	return fetch.mock.calls.filter(([url]) => String(url).startsWith(path));
}

beforeEach(() => {
	resetWebState();
	stubLocation();
});
afterEach(() => {
	vi.unstubAllGlobals();
	resetWebState();
});

describe("web session module", () => {
	it("loads /me once, caches it, and sends the CSRF token on mutations", async () => {
		const fetch = vi
			.fn()
			.mockResolvedValueOnce(json(me))
			.mockResolvedValueOnce(json({ ok: true }));
		vi.stubGlobal("fetch", fetch);
		expect((await loadMe()).username).toBe("Player0001");
		expect((await loadMe()).username).toBe("Player0001");
		expect(callsTo(fetch, "/api/web/me")).toHaveLength(1);
		await webMutate("/api/web/logout", {});
		const [, options] = callsTo(fetch, "/api/web/logout")[0];
		expect(options.headers["X-CSRF-Token"]).toBe("csrf-test");
		expect(options.credentials).toBe("same-origin");
	});
	it("treats a 401 from /me as logged out and sanitizes next destinations", async () => {
		vi.stubGlobal("fetch", vi.fn().mockResolvedValue(json({ error: "no" }, 401)));
		expect(await loadMe()).toBeNull();
		expect(safeNext("/shop")).toBe("/shop");
		expect(safeNext("//evil.example/shop")).toBe("/account");
		expect(safeNext("https://evil.example")).toBe("/account");
		expect(safeNext(null)).toBe("/account");
	});
});

describe("login page", () => {
	it("logs in, stores the session in memory and redirects to next", async () => {
		stubLocation("/login", "?next=/shop");
		const fetch = vi.fn(async (url) =>
			url === "/api/web/me" ? json({ error: "no" }, 401) : json(me),
		);
		vi.stubGlobal("fetch", fetch);
		const wrapper = mount(Login);
		await flushPromises();
		const inputs = wrapper.findAll("input");
		await inputs[0].setValue("Player0001");
		await inputs[1].setValue("Secret1234");
		await wrapper.get("form").trigger("submit");
		await flushPromises();
		const [url, options] = callsTo(fetch, "/api/web/login")[0];
		expect(url).toBe("/api/web/login");
		expect(JSON.parse(options.body)).toEqual({
			username: "Player0001",
			password: "Secret1234",
		});
		expect(webState.user.username).toBe("Player0001");
		expect(webState.csrfToken).toBe("csrf-test");
		expect(assign).toHaveBeenCalledWith("/shop");
		expect(wrapper.find('a[href="/register"]').exists()).toBe(true);
		expect(localStorage.length).toBe(0);
		wrapper.unmount();
	});
	it("shows a generic error on 401 and a rate-limit message on 429", async () => {
		let status = 401;
		const fetch = vi.fn(async (url) =>
			url === "/api/web/me" ? json({ error: "no" }, 401) : json({ error: "nope" }, status),
		);
		vi.stubGlobal("fetch", fetch);
		const wrapper = mount(Login);
		await flushPromises();
		const inputs = wrapper.findAll("input");
		await inputs[0].setValue("Player0001");
		await inputs[1].setValue("wrong");
		await wrapper.get("form").trigger("submit");
		await flushPromises();
		expect(wrapper.text()).toContain("Invalid username or password.");
		expect(assign).not.toHaveBeenCalled();
		status = 429;
		await wrapper.get("form").trigger("submit");
		await flushPromises();
		expect(wrapper.text()).toContain("Too many login attempts.");
		wrapper.unmount();
	});
});

describe("account page", () => {
	it("shows balances, characters and orders, then logs out with CSRF", async () => {
		stubLocation("/account");
		seedUser();
		const fetch = vi.fn(async (url) =>
			url === "/api/web/orders"
				? json({
						orders: [
							{
								id: 9,
								kind: "item",
								currency: "points",
								item_id: 101,
								item_name: "Angel Wing",
								quantity: 2,
								points_cost: 100,
								gold: 0,
								recipient_character_name: "Hero",
								created_at: "2026-12-21T10:00:00Z",
							},
							{
								id: 10,
								kind: "gold",
								currency: "bonus",
								item_id: 0,
								item_name: "",
								quantity: 1,
								points_cost: 10,
								gold: 100,
								recipient_character_name: "Hero",
								created_at: "2026-12-21T11:00:00Z",
							},
						],
					})
				: json({ ok: true }),
		);
		vi.stubGlobal("fetch", fetch);
		const wrapper = mount(Account);
		await flushPromises();
		expect(wrapper.text()).toContain("Player0001");
		expect(wrapper.text()).toContain("500");
		expect(wrapper.text()).toContain("Hero");
		expect(wrapper.text()).toContain("Angel Wing");
		expect(wrapper.text()).toContain("100 gold");
		expect(wrapper.text()).toContain("granted by the server admin");
		const logoutButtons = wrapper.findAll("button").filter((b) => b.text() === "Log out");
		await logoutButtons[logoutButtons.length - 1].trigger("click");
		await flushPromises();
		const [, options] = callsTo(fetch, "/api/web/logout")[0];
		expect(options.headers["X-CSRF-Token"]).toBe("csrf-test");
		expect(webState.user).toBeNull();
		expect(assign).toHaveBeenCalledWith("/login");
		wrapper.unmount();
	});
	it("redirects to login when the session is missing", async () => {
		stubLocation("/account");
		vi.stubGlobal("fetch", vi.fn().mockResolvedValue(json({ error: "no" }, 401)));
		const wrapper = mount(Account);
		await flushPromises();
		expect(assign).toHaveBeenCalledWith("/login?next=%2Faccount");
		wrapper.unmount();
	});
});

describe("shop page", () => {
	function shopFetch(handlers = {}) {
		return vi.fn(async (url, options = {}) => {
			const path = String(url);
			if (path.startsWith("/api/web/mall")) return json({ items: mallItems });
			if (path === "/api/web/purchase") return handlers.purchase(options);
			if (path === "/api/web/gold") return handlers.gold(options);
			if (path === "/api/web/me") return json(me);
			throw new Error(`unexpected fetch ${path}`);
		});
	}
	async function mountShop(fetch) {
		stubLocation("/shop");
		seedUser();
		vi.stubGlobal("fetch", fetch);
		const wrapper = mount(Shop);
		await flushPromises();
		return wrapper;
	}

	it("lists items with badges/discount and guards duplicate purchase submits", async () => {
		let resolvePurchase;
		const fetch = shopFetch({
			purchase: () => new Promise((resolve) => (resolvePurchase = resolve)),
		});
		const wrapper = await mountShop(fetch);
		expect(wrapper.text()).toContain("Angel Wing");
		expect(wrapper.text()).toContain("Hot");
		expect(wrapper.text()).toContain("-50%");
		expect(wrapper.text()).toContain("pack of 5");
		await wrapper
			.findAll("button")
			.filter((b) => b.text() === "Buy")[0]
			.trigger("click");
		await flushPromises();
		await button(wrapper, "Review purchase").trigger("click");
		expect(wrapper.text()).toContain("Confirm purchase");
		expect(wrapper.text()).toContain("Delivered by in-game mail to Hero.");
		const confirm = button(wrapper, "Confirm purchase");
		await confirm.trigger("click");
		// Second click lands while the first request is still in flight
		// (button relabels to "Sending…" and disables); it must not re-send.
		expect(confirm.text()).toBe("Sending…");
		await confirm.trigger("click");
		await flushPromises();
		const purchases = callsTo(fetch, "/api/web/purchase");
		expect(purchases).toHaveLength(1);
		const payload = JSON.parse(purchases[0][1].body);
		expect(payload).toMatchObject({
			character_id: 7,
			currency: "points",
			item_id: 102,
			category_id: 4,
			order: 1,
			quantity: 1,
		});
		expect(payload.idempotency_key).toBeTruthy();
		expect(purchases[0][1].headers["X-CSRF-Token"]).toBe("csrf-test");
		resolvePurchase(
			json({ order_id: 9, recipient_character_name: "Hero", im: 490, im_bonus: 100 }),
		);
		await flushPromises();
		expect(wrapper.text()).toContain("Order #9");
		expect(wrapper.text()).toContain("490");
		expect(webState.user.im).toBe(490);
		wrapper.unmount();
	});

	it("reuses the idempotency key on retry and regenerates it after success", async () => {
		let attempt = 0;
		const fetch = shopFetch({
			purchase: async () =>
				++attempt === 1
					? json({ error: "Server hiccup." }, 500)
					: json({
							order_id: attempt,
							recipient_character_name: "Hero",
							im: 480,
							im_bonus: 100,
						}),
		});
		const wrapper = await mountShop(fetch);
		async function buyOnce() {
			await wrapper
				.findAll("button")
				.filter((b) => b.text() === "Buy")[0]
				.trigger("click");
			await flushPromises();
			await button(wrapper, "Review purchase").trigger("click");
			await button(wrapper, "Confirm purchase").trigger("click");
			await flushPromises();
		}
		await buyOnce();
		expect(wrapper.text()).toContain("Server hiccup.");
		await button(wrapper, "Confirm purchase").trigger("click");
		await flushPromises();
		expect(wrapper.text()).toContain("Order #2");
		await buyOnce();
		const keys = callsTo(fetch, "/api/web/purchase").map(
			([, o]) => JSON.parse(o.body).idempotency_key,
		);
		expect(keys).toHaveLength(3);
		expect(keys[1]).toBe(keys[0]);
		expect(keys[2]).not.toBe(keys[0]);
		wrapper.unmount();
	});

	it("validates gold amounts and submits a gold purchase", async () => {
		const fetch = shopFetch({
			gold: async () =>
				json({
					order_id: 11,
					recipient_character_name: "Hero",
					gold: 200,
					im: 480,
					im_bonus: 100,
				}),
		});
		const wrapper = await mountShop(fetch);
		const goldInput = wrapper.get('input[aria-label="Points to spend"]');
		await goldInput.setValue(15);
		expect(wrapper.text()).toContain("multiple of 10");
		expect(button(wrapper, "Review gold purchase").attributes("disabled")).toBeDefined();
		await goldInput.setValue(9990);
		expect(wrapper.text()).toContain("You only have 500 IM Points.");
		await goldInput.setValue(20);
		expect(wrapper.text()).toContain("You receive: 200 gold");
		await button(wrapper, "Review gold purchase").trigger("click");
		await button(wrapper, "Confirm gold purchase").trigger("click");
		await flushPromises();
		const payload = JSON.parse(callsTo(fetch, "/api/web/gold")[0][1].body);
		expect(payload).toMatchObject({ character_id: 7, currency: "im", points: 20 });
		expect(payload.idempotency_key).toBeTruthy();
		expect(wrapper.text()).toContain("200 gold sent to Hero by in-game mail.");
		wrapper.unmount();
	});
});

describe("recipient picker gift lookup", () => {
	it("handles 404, 409 character choices and a confirmed recipient", async () => {
		const fetch = vi.fn(async (url) => {
			const name = new URLSearchParams(String(url).split("?")[1]).get("name");
			if (name === "Nobody") return json({ error: "No character found." }, 404);
			if (name === "Guild")
				return json(
					{
						error: "That account has several characters.",
						characters: ["Alpha", "Beta"],
					},
					409,
				);
			if (name === "Beta") return json({ character_name: "Beta", level: 12 });
			throw new Error(`unexpected lookup ${name}`);
		});
		vi.stubGlobal("fetch", fetch);
		const wrapper = mount(RecipientPicker, {
			props: { characters: me.characters, idPrefix: "test-recipient" },
		});
		expect(wrapper.emitted("update:selection").at(-1)[0]).toMatchObject({
			mode: "own",
			character_id: 7,
			valid: true,
		});
		const radios = wrapper.findAll('input[type="radio"]');
		await radios[1].setValue(true);
		const input = wrapper.get("#test-recipient-gift");
		await input.setValue("Nobody");
		await button(wrapper, "Look up").trigger("click");
		await flushPromises();
		expect(wrapper.text()).toContain("No character found.");
		expect(wrapper.emitted("update:selection").at(-1)[0].valid).toBe(false);
		await input.setValue("Guild");
		await button(wrapper, "Look up").trigger("click");
		await flushPromises();
		expect(wrapper.text()).toContain("several characters");
		await button(wrapper, "Beta").trigger("click");
		await flushPromises();
		expect(wrapper.text()).toContain("Send to Beta (Lv 12)");
		expect(wrapper.emitted("update:selection").at(-1)[0]).toMatchObject({
			mode: "gift",
			recipient_name: "Beta",
			valid: true,
		});
		wrapper.unmount();
	});
});

describe("app routing", () => {
	it("renders login and shop pages by pathname without the admin UI", async () => {
		stubLocation("/login");
		vi.stubGlobal("fetch", vi.fn().mockResolvedValue(json({ error: "no" }, 401)));
		const login = mount(App);
		await flushPromises();
		expect(login.text()).toContain("Welcome back");
		expect(login.text()).not.toContain("Connect to your server");
		login.unmount();

		stubLocation("/shop");
		seedUser();
		vi.stubGlobal(
			"fetch",
			vi.fn(async () => json({ items: mallItems })),
		);
		const shop = mount(App);
		await flushPromises();
		expect(shop.text()).toContain("Item Mall");
		expect(shop.text()).toContain("Angel Wing");
		shop.unmount();
	});
});
