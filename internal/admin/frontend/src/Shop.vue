<script setup>
	import { computed, onMounted, ref } from "vue";
	import WebNav from "./WebNav.vue";
	import RecipientPicker from "./RecipientPicker.vue";
	import ConfirmDialog from "./ConfirmDialog.vue";
	import {
		webState,
		loadMe,
		webRequest,
		webMutate,
		applyBalances,
		newIdempotencyKey,
		loginRedirect,
	} from "./web.js";
	import "./wonderland.css";

	const user = computed(() => webState.user);
	const loading = ref(true);
	const pageError = ref("");

	// ---- Item Mall ----
	const currency = ref("points"); // "points" | "bonus" for /api/web/mall
	const items = ref([]);
	const loadingItems = ref(false);
	const itemsError = ref("");
	const category = ref("all");
	const search = ref("");
	let mallGeneration = 0;

	const balance = computed(() =>
		currency.value === "points" ? (user.value?.im ?? 0) : (user.value?.im_bonus ?? 0),
	);
	const currencyName = computed(() =>
		currency.value === "points" ? "IM Points" : "Bonus Points",
	);
	const categories = computed(() => {
		const seen = new Map();
		for (const item of items.value) {
			if (!seen.has(item.category_id))
				seen.set(item.category_id, item.category || `Category ${item.category_id}`);
		}
		return [...seen].map(([id, name]) => ({ id, name }));
	});
	const filteredItems = computed(() => {
		const term = search.value.trim().toLowerCase();
		return items.value.filter(
			(item) =>
				(category.value === "all" || String(item.category_id) === String(category.value)) &&
				(!term || item.name.toLowerCase().includes(term)),
		);
	});

	async function loadItems() {
		const generation = ++mallGeneration;
		loadingItems.value = true;
		itemsError.value = "";
		try {
			const data = await webRequest(`/api/web/mall?currency=${currency.value}`);
			if (generation !== mallGeneration) return;
			items.value = [...(data.items ?? [])].sort((a, b) => (a.order ?? 0) - (b.order ?? 0));
		} catch (e) {
			if (generation !== mallGeneration) return;
			if (e.status === 401) loginRedirect("/shop");
			else itemsError.value = e.message || "Could not load the Item Mall. Please try again.";
		} finally {
			if (generation === mallGeneration) loadingItems.value = false;
		}
	}

	function switchCurrency(next) {
		if (currency.value === next || submitting.value) return;
		currency.value = next;
		category.value = "all";
		selected.value = null;
		confirmOpen.value = false;
		loadItems();
	}

	// ---- item purchase ----
	const selected = ref(null);
	const quantity = ref(1);
	const selection = ref(null);
	const checkoutEl = ref(null);
	const confirmOpen = ref(false);
	const submitting = ref(false);
	const purchaseError = ref("");
	const successMessage = ref("");
	let purchaseKey = "";

	const totalCost = computed(() => (selected.value?.point_cost ?? 0) * quantity.value);
	const quantityValid = computed(
		() => Number.isInteger(quantity.value) && quantity.value >= 1 && quantity.value <= 99,
	);
	const insufficient = computed(() => totalCost.value > balance.value);
	const canReview = computed(
		() =>
			!!selected.value &&
			quantityValid.value &&
			!!selection.value?.valid &&
			!insufficient.value,
	);

	function selectItem(item) {
		selected.value = item;
		quantity.value = 1;
		purchaseError.value = "";
		successMessage.value = "";
		requestAnimationFrame(() => {
			try {
				checkoutEl.value?.scrollIntoView?.({ behavior: "smooth", block: "nearest" });
			} catch {
				// Scrolling is a nicety only.
			}
		});
	}

	function recipientFields(sel) {
		return sel.mode === "own"
			? { character_id: sel.character_id }
			: { recipient_name: sel.recipient_name };
	}

	function openConfirm() {
		if (!canReview.value) return;
		purchaseError.value = "";
		purchaseKey = newIdempotencyKey();
		confirmOpen.value = true;
	}

	async function submitPurchase() {
		if (submitting.value || !selected.value || !selection.value?.valid) return;
		submitting.value = true;
		purchaseError.value = "";
		const item = selected.value;
		const qty = quantity.value;
		try {
			const data = await webMutate("/api/web/purchase", {
				...recipientFields(selection.value),
				currency: currency.value,
				item_id: item.item_id,
				category_id: item.category_id,
				order: item.order,
				quantity: qty,
				idempotency_key: purchaseKey,
			});
			applyBalances(data);
			purchaseKey = "";
			confirmOpen.value = false;
			selected.value = null;
			successMessage.value =
				`Order #${data.order_id}: ${qty} × ${item.name} sent to ` +
				`${data.recipient_character_name} by in-game mail.`;
		} catch (e) {
			// Keep the dialog (and the idempotency key) so a retry of this
			// same attempt cannot double-charge.
			if (e.status === 401) loginRedirect("/shop");
			else purchaseError.value = e.message || "Purchase failed. Please try again.";
		} finally {
			submitting.value = false;
		}
	}

	// ---- buy gold ----
	const goldCurrency = ref("im"); // "im" | "bonus" for /api/web/gold
	const goldPoints = ref(10);
	const goldSelection = ref(null);
	const goldConfirmOpen = ref(false);
	const goldSubmitting = ref(false);
	const goldError = ref("");
	const goldSuccess = ref("");
	let goldKey = "";

	const goldBalance = computed(() =>
		goldCurrency.value === "im" ? (user.value?.im ?? 0) : (user.value?.im_bonus ?? 0),
	);
	const goldCurrencyName = computed(() =>
		goldCurrency.value === "im" ? "IM Points" : "Bonus Points",
	);
	const goldReceived = computed(() =>
		Number.isFinite(goldPoints.value) ? goldPoints.value * 10 : 0,
	);
	const goldValidation = computed(() => {
		if (!Number.isInteger(goldPoints.value) || goldPoints.value < 10)
			return "Enter at least 10 points.";
		if (goldPoints.value % 10 !== 0)
			return "Points must be a multiple of 10 (10 points = 100 gold).";
		if (goldPoints.value > goldBalance.value)
			return `You only have ${goldBalance.value.toLocaleString()} ${goldCurrencyName.value}.`;
		return "";
	});
	const canReviewGold = computed(() => !goldValidation.value && !!goldSelection.value?.valid);

	function stepGold(delta) {
		const current = Number.isInteger(goldPoints.value) ? goldPoints.value : 10;
		goldPoints.value = Math.max(10, current + delta);
	}
	function openGoldConfirm() {
		if (!canReviewGold.value) return;
		goldError.value = "";
		goldKey = newIdempotencyKey();
		goldConfirmOpen.value = true;
	}
	async function submitGold() {
		if (goldSubmitting.value || !goldSelection.value?.valid) return;
		goldSubmitting.value = true;
		goldError.value = "";
		const points = goldPoints.value;
		try {
			const data = await webMutate("/api/web/gold", {
				...recipientFields(goldSelection.value),
				currency: goldCurrency.value,
				points,
				idempotency_key: goldKey,
			});
			applyBalances(data);
			goldKey = "";
			goldConfirmOpen.value = false;
			goldSuccess.value =
				`Order #${data.order_id}: ${(points * 10).toLocaleString()} gold sent to ` +
				`${data.recipient_character_name} by in-game mail.`;
			loadMe(true).catch(() => {});
		} catch (e) {
			if (e.status === 401) loginRedirect("/shop");
			else goldError.value = e.message || "Gold purchase failed. Please try again.";
		} finally {
			goldSubmitting.value = false;
		}
	}

	onMounted(async () => {
		try {
			if (!(await loadMe())) {
				loginRedirect("/shop");
				return;
			}
		} catch (e) {
			pageError.value = e.message || "Could not load your account. Please try again.";
		} finally {
			loading.value = false;
		}
		if (!user.value) return;
		await loadItems();
		if (window.location.hash === "#gold") {
			try {
				document.getElementById("buy-gold")?.scrollIntoView?.();
			} catch {
				// Scrolling is a nicety only.
			}
		}
	});
</script>
<template>
	<main class="wlo-page">
		<div class="wlo-wrap">
			<WebNav current="shop" />
			<section class="wlo-panel">
				<div class="wlo-sign">
					<a href="/" class="wlo-eyebrow">WONDERLAND GONLINE</a>
					<h1>Item Mall</h1>
				</div>
				<p v-if="loading" role="status" class="wlo-muted" style="text-align: center">
					Loading the Item Mall…
				</p>
				<p v-else-if="pageError" role="alert" class="wlo-error">{{ pageError }}</p>
				<template v-else-if="user">
					<p class="wlo-tagline">Treasures for your next adventure!</p>
					<div class="wlo-row wlo-row-between">
						<p class="wlo-muted" style="margin: 0">
							<strong>{{ user.im.toLocaleString() }}</strong> IM Points ·
							<strong>{{ user.im_bonus.toLocaleString() }}</strong> Bonus Points
						</p>
						<a href="#buy-gold" class="wlo-ghost">Buy gold ↓</a>
					</div>
					<p class="wlo-note" style="margin-top: 0.9rem">
						Points are granted by the server admin — there is no payment page.
						Everything you buy here is delivered by in-game mail, to your own character
						or as a gift.
					</p>
					<p v-if="successMessage" role="status" class="wlo-success">
						{{ successMessage }}
					</p>

					<div class="wlo-tabs" role="tablist" aria-label="Currency">
						<button
							type="button"
							role="tab"
							:aria-selected="currency === 'points'"
							class="wlo-ghost"
							:class="{ active: currency === 'points' }"
							@click="switchCurrency('points')"
						>
							IM Points ({{ user.im.toLocaleString() }})
						</button>
						<button
							type="button"
							role="tab"
							:aria-selected="currency === 'bonus'"
							class="wlo-ghost"
							:class="{ active: currency === 'bonus' }"
							@click="switchCurrency('bonus')"
						>
							Bonus Points ({{ user.im_bonus.toLocaleString() }})
						</button>
					</div>

					<div class="wlo-row" style="margin-bottom: 1rem">
						<label style="flex: 1; min-width: 12rem">
							<span>Search items</span>
							<input v-model="search" type="search" placeholder="Search by name…" />
						</label>
					</div>
					<div v-if="categories.length" class="wlo-chips" aria-label="Categories">
						<button
							type="button"
							class="wlo-chip"
							:class="{ active: category === 'all' }"
							@click="category = 'all'"
						>
							All
						</button>
						<button
							v-for="c in categories"
							:key="c.id"
							type="button"
							class="wlo-chip"
							:class="{ active: String(category) === String(c.id) }"
							@click="category = c.id"
						>
							{{ c.name }}
						</button>
					</div>

					<p v-if="loadingItems" role="status" class="wlo-muted">Loading items…</p>
					<p v-else-if="itemsError" role="alert" class="wlo-error">{{ itemsError }}</p>
					<p v-else-if="!filteredItems.length" class="wlo-muted">
						No items match — try another search or category.
					</p>
					<div v-else class="wlo-grid">
						<article
							v-for="item in filteredItems"
							:key="`${item.category_id}-${item.order}-${item.item_id}`"
							class="wlo-card"
						>
							<div class="wlo-row" style="gap: 0.35rem; margin-bottom: 0.45rem">
								<span v-if="item.hot" class="wlo-badge wlo-badge-hot">Hot</span>
								<span v-if="item.new" class="wlo-badge wlo-badge-new">New</span>
								<span v-if="item.limited" class="wlo-badge wlo-badge-limited"
									>Limited</span
								>
								<span v-if="item.discount" class="wlo-badge wlo-badge-sale">
									-{{ item.discount }}%
								</span>
								<span v-if="item.badge" class="wlo-badge wlo-badge-plain">{{
									item.badge
								}}</span>
							</div>
							<h3>{{ item.name }}</h3>
							<p class="wlo-muted wlo-small" style="margin: 0 0 0.6rem">
								{{ item.category
								}}<template v-if="item.count > 1">
									· pack of {{ item.count }}</template
								>
							</p>
							<p style="margin: 0 0 0.8rem">
								<span class="wlo-price">{{
									item.point_cost.toLocaleString()
								}}</span>
								<span class="wlo-muted wlo-small"> {{ currencyName }}</span>
								<span
									v-if="
										item.original_price && item.original_price > item.point_cost
									"
									class="wlo-price-was"
									>{{ item.original_price.toLocaleString() }}</span
								>
							</p>
							<button
								type="button"
								class="wlo-button wlo-button-small wlo-button-block"
								@click="selectItem(item)"
							>
								Buy
							</button>
						</article>
					</div>

					<section
						v-if="selected"
						ref="checkoutEl"
						class="wlo-card wlo-section"
						aria-label="Checkout"
					>
						<div class="wlo-row wlo-row-between">
							<h2 style="margin: 0">{{ selected.name }}</h2>
							<button type="button" class="wlo-ghost" @click="selected = null">
								Close
							</button>
						</div>
						<p class="wlo-muted">
							{{ selected.point_cost.toLocaleString() }}
							{{ currencyName }} each<template v-if="selected.count > 1">
								· pack of {{ selected.count }}</template
							>
						</p>
						<div
							class="wlo-grid"
							style="grid-template-columns: repeat(auto-fit, minmax(15rem, 1fr))"
						>
							<RecipientPicker
								id-prefix="item-recipient"
								:characters="user.characters"
								:disabled="submitting"
								@update:selection="selection = $event"
							/>
							<div>
								<label>
									<span>Quantity</span>
									<input
										v-model.number="quantity"
										type="number"
										min="1"
										max="99"
										step="1"
									/>
								</label>
								<p
									v-if="!quantityValid"
									role="alert"
									class="wlo-error"
									style="margin-top: 0.7rem"
								>
									Quantity must be between 1 and 99.
								</p>
								<p style="font-weight: 800">
									Total: {{ totalCost.toLocaleString() }} {{ currencyName }}
									<span class="wlo-muted wlo-small">
										(balance {{ balance.toLocaleString() }} →
										{{ (balance - totalCost).toLocaleString() }})
									</span>
								</p>
								<p v-if="insufficient" role="alert" class="wlo-error">
									Not enough {{ currencyName }} for this purchase.
								</p>
								<p v-else-if="!selection?.valid" class="wlo-muted wlo-small">
									Choose who receives it to continue.
								</p>
								<button
									type="button"
									class="wlo-button wlo-button-block"
									:disabled="!canReview"
									@click="openConfirm"
								>
									Review purchase
								</button>
							</div>
						</div>
					</section>

					<section id="buy-gold" class="wlo-section" aria-label="Buy gold">
						<h2>Buy gold</h2>
						<p class="wlo-muted">
							10 points = 100 gold, with either IM Points or Bonus Points. Gold is
							delivered by in-game mail.
						</p>
						<p v-if="goldSuccess" role="status" class="wlo-success">
							{{ goldSuccess }}
						</p>
						<div class="wlo-card">
							<div
								class="wlo-grid"
								style="grid-template-columns: repeat(auto-fit, minmax(15rem, 1fr))"
							>
								<div>
									<div
										class="wlo-radio-row"
										role="radiogroup"
										aria-label="Gold currency"
									>
										<label>
											<input
												v-model="goldCurrency"
												type="radio"
												name="gold-currency"
												value="im"
											/>
											IM Points ({{ user.im.toLocaleString() }})
										</label>
										<label>
											<input
												v-model="goldCurrency"
												type="radio"
												name="gold-currency"
												value="bonus"
											/>
											Bonus Points ({{ user.im_bonus.toLocaleString() }})
										</label>
									</div>
									<label style="margin-top: 1rem">
										<span>Points to spend (multiples of 10)</span>
										<span class="wlo-inline">
											<button
												type="button"
												class="wlo-ghost"
												aria-label="Spend 10 fewer points"
												@click="stepGold(-10)"
											>
												−10
											</button>
											<input
												v-model.number="goldPoints"
												type="number"
												min="10"
												step="10"
												aria-label="Points to spend"
											/>
											<button
												type="button"
												class="wlo-ghost"
												aria-label="Spend 10 more points"
												@click="stepGold(10)"
											>
												+10
											</button>
										</span>
									</label>
									<p style="font-weight: 800">
										You receive: {{ goldReceived.toLocaleString() }} gold
										<span class="wlo-muted wlo-small">
											(balance {{ goldBalance.toLocaleString() }} →
											{{
												(
													goldBalance -
													(Number.isInteger(goldPoints) ? goldPoints : 0)
												).toLocaleString()
											}}
											{{ goldCurrencyName }})
										</span>
									</p>
									<p v-if="goldValidation" role="alert" class="wlo-error">
										{{ goldValidation }}
									</p>
									<p
										v-else-if="!goldSelection?.valid"
										class="wlo-muted wlo-small"
									>
										Choose who receives the gold to continue.
									</p>
									<button
										type="button"
										class="wlo-button wlo-button-block"
										:disabled="!canReviewGold"
										@click="openGoldConfirm"
									>
										Review gold purchase
									</button>
								</div>
								<RecipientPicker
									id-prefix="gold-recipient"
									:characters="user.characters"
									:disabled="goldSubmitting"
									@update:selection="goldSelection = $event"
								/>
							</div>
						</div>
					</section>

					<ConfirmDialog
						v-if="confirmOpen && selected"
						title="Confirm purchase"
						confirm-label="Confirm purchase"
						:busy="submitting"
						:error="purchaseError"
						@confirm="submitPurchase"
						@cancel="confirmOpen = false"
					>
						<dl class="wlo-summary">
							<div>
								<dt>Item</dt>
								<dd>{{ quantity }} × {{ selected.name }}</dd>
							</div>
							<div>
								<dt>Send to</dt>
								<dd>{{ selection?.label }}</dd>
							</div>
							<div>
								<dt>Total cost</dt>
								<dd>{{ totalCost.toLocaleString() }} {{ currencyName }}</dd>
							</div>
							<div>
								<dt>Balance</dt>
								<dd>
									{{ balance.toLocaleString() }} →
									{{ (balance - totalCost).toLocaleString() }}
								</dd>
							</div>
						</dl>
						<p class="wlo-note">Delivered by in-game mail to {{ selection?.label }}.</p>
					</ConfirmDialog>

					<ConfirmDialog
						v-if="goldConfirmOpen"
						title="Confirm gold purchase"
						confirm-label="Confirm gold purchase"
						:busy="goldSubmitting"
						:error="goldError"
						@confirm="submitGold"
						@cancel="goldConfirmOpen = false"
					>
						<dl class="wlo-summary">
							<div>
								<dt>Gold</dt>
								<dd>{{ goldReceived.toLocaleString() }} gold</dd>
							</div>
							<div>
								<dt>Send to</dt>
								<dd>{{ goldSelection?.label }}</dd>
							</div>
							<div>
								<dt>Total cost</dt>
								<dd>{{ goldPoints.toLocaleString() }} {{ goldCurrencyName }}</dd>
							</div>
							<div>
								<dt>Balance</dt>
								<dd>
									{{ goldBalance.toLocaleString() }} →
									{{ (goldBalance - goldPoints).toLocaleString() }}
								</dd>
							</div>
						</dl>
						<p class="wlo-note">
							Delivered by in-game mail to {{ goldSelection?.label }}.
						</p>
					</ConfirmDialog>
				</template>
			</section>
		</div>
	</main>
</template>
