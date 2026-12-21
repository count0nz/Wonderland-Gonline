<script setup>
	import { computed, ref } from "vue";
	import { webState, webLogout, navigate } from "./web.js";
	import "./wonderland.css";

	const props = defineProps({ current: { type: String, default: "" } });
	const links = [
		["register", "/register", "Register"],
		["login", "/login", "Log in"],
		["account", "/account", "My account"],
		["shop", "/shop", "Item Mall"],
	];
	const user = computed(() => webState.user);
	const loggingOut = ref(false);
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
</script>
<template>
	<nav class="wlo-nav" aria-label="Player pages">
		<a
			v-for="[key, href, label] in links"
			:key="key"
			:href="href"
			:class="{ active: props.current === key }"
			:aria-current="props.current === key ? 'page' : undefined"
			>{{ label }}</a
		>
		<span class="wlo-nav-spacer" />
		<template v-if="user">
			<span class="wlo-nav-user"
				>{{ user.username }} · {{ user.im.toLocaleString() }} IM ·
				{{ user.im_bonus.toLocaleString() }} bonus</span
			>
			<button type="button" class="wlo-ghost" :disabled="loggingOut" @click="logout">
				{{ loggingOut ? "Logging out…" : "Log out" }}
			</button>
		</template>
	</nav>
</template>
