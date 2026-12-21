<script setup>
	import { computed, onMounted, ref } from "vue";
	import WebNav from "./WebNav.vue";
	import { webState, loadMe, webRequest, webLogout, navigate, loginRedirect } from "./web.js";
	import "./wonderland.css";

	const loading = ref(true);
	const error = ref("");
	const orders = ref([]);
	const ordersError = ref("");
	const loggingOut = ref(false);
	const user = computed(() => webState.user);

	onMounted(async () => {
		try {
			if (!(await loadMe())) {
				loginRedirect("/account");
				return;
			}
		} catch (e) {
			error.value = e.message || "Could not load your account. Please try again.";
		} finally {
			loading.value = false;
		}
		if (!user.value) return;
		try {
			const data = await webRequest("/api/web/orders");
			orders.value = data.orders ?? [];
		} catch (e) {
			if (e.status === 401) loginRedirect("/account");
			else ordersError.value = e.message || "Could not load your order history.";
		}
	});

	async function logout() {
		if (loggingOut.value) return;
		loggingOut.value = true;
		try {
			await webLogout();
		} catch {
			// Session is cleared locally either way; still leave the page.
		} finally {
			loggingOut.value = false;
			navigate("/login");
		}
	}

	function currencyLabel(currency) {
		return currency === "bonus" ? "Bonus Points" : "IM Points";
	}
	function orderLabel(order) {
		if (order.kind === "gold") return `${(order.gold ?? 0).toLocaleString()} gold`;
		return order.item_name || `Item ${order.item_id}`;
	}
	function formatDate(value) {
		const date = new Date(value);
		return Number.isNaN(date.getTime()) ? String(value ?? "") : date.toLocaleString();
	}
</script>
<template>
	<main class="wlo-page">
		<div class="wlo-wrap">
			<WebNav current="account" />
			<section class="wlo-panel">
				<div class="wlo-sign">
					<a href="/" class="wlo-eyebrow">WONDERLAND GONLINE</a>
					<h1>My account</h1>
				</div>
				<p v-if="loading" role="status" class="wlo-muted" style="text-align: center">
					Loading your account…
				</p>
				<p v-else-if="error" role="alert" class="wlo-error">{{ error }}</p>
				<template v-else-if="user">
					<p class="wlo-tagline">Hello, {{ user.username }}!</p>
					<div
						class="wlo-grid"
						style="grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr))"
					>
						<div class="wlo-card">
							<p class="wlo-muted" style="margin: 0">IM Points</p>
							<p class="wlo-balance">{{ user.im.toLocaleString() }}</p>
						</div>
						<div class="wlo-card">
							<p class="wlo-muted" style="margin: 0">Bonus Points</p>
							<p class="wlo-balance">{{ user.im_bonus.toLocaleString() }}</p>
						</div>
						<div class="wlo-card">
							<p class="wlo-muted" style="margin: 0 0 0.6rem">Spend your points</p>
							<div class="wlo-row">
								<a
									href="/shop"
									class="wlo-button wlo-button-small"
									style="text-decoration: none"
									>Item Mall</a
								>
								<a href="/shop#gold" class="wlo-ghost">Buy gold</a>
							</div>
						</div>
					</div>
					<p class="wlo-note" style="margin-top: 1rem">
						Points are granted by the server admin — there is no payment page. Ask the
						admin if you need a top-up. Purchases are delivered by in-game mail.
					</p>

					<section class="wlo-section">
						<h2>My characters</h2>
						<p v-if="!user.characters.length" class="wlo-muted">
							No characters yet — create one in the game, then come back to shop for
							them.
						</p>
						<div v-else class="wlo-table-wrap">
							<table>
								<thead>
									<tr>
										<th>Character</th>
										<th>Level</th>
										<th>Gold</th>
									</tr>
								</thead>
								<tbody>
									<tr v-for="c in user.characters" :key="c.id">
										<td>{{ c.name }}</td>
										<td>{{ c.level }}</td>
										<td>{{ (c.gold ?? 0).toLocaleString() }}</td>
									</tr>
								</tbody>
							</table>
						</div>
					</section>

					<section class="wlo-section">
						<h2>Order history</h2>
						<p v-if="ordersError" role="alert" class="wlo-error">{{ ordersError }}</p>
						<p v-else-if="!orders.length" class="wlo-muted">
							No orders yet. Your Item Mall and gold purchases will appear here.
						</p>
						<div v-else class="wlo-table-wrap">
							<table>
								<thead>
									<tr>
										<th>Order</th>
										<th>Item</th>
										<th>Qty</th>
										<th>Cost</th>
										<th>Sent to</th>
										<th>Date</th>
									</tr>
								</thead>
								<tbody>
									<tr v-for="order in orders" :key="order.id">
										<td>#{{ order.id }}</td>
										<td>{{ orderLabel(order) }}</td>
										<td>{{ order.quantity ?? 1 }}</td>
										<td>
											{{ (order.points_cost ?? 0).toLocaleString() }}
											{{ currencyLabel(order.currency) }}
										</td>
										<td>{{ order.recipient_character_name }}</td>
										<td>{{ formatDate(order.created_at) }}</td>
									</tr>
								</tbody>
							</table>
						</div>
					</section>

					<div class="wlo-row" style="margin-top: 1.8rem">
						<button
							type="button"
							class="wlo-ghost"
							:disabled="loggingOut"
							@click="logout"
						>
							{{ loggingOut ? "Logging out…" : "Log out" }}
						</button>
					</div>
				</template>
			</section>
		</div>
	</main>
</template>
