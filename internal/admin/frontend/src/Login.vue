<script setup>
	import { onMounted, reactive, ref } from "vue";
	import WebNav from "./WebNav.vue";
	import { loadMe, webLogin, safeNext, navigate } from "./web.js";
	import "./wonderland.css";

	const values = reactive({ username: "", password: "" });
	const busy = ref(false);
	const checking = ref(true);
	const error = ref("");
	const next = safeNext(new URLSearchParams(window.location.search).get("next"));

	onMounted(async () => {
		try {
			if (await loadMe()) navigate(next);
		} catch {
			// Stay on the form; the login attempt will surface any real error.
		} finally {
			checking.value = false;
		}
	});

	async function login() {
		if (busy.value) return;
		error.value = "";
		busy.value = true;
		try {
			await webLogin(values.username.trim(), values.password);
			values.password = "";
			navigate(next);
		} catch (e) {
			if (e.status === 401) error.value = "Invalid username or password.";
			else if (e.status === 429)
				error.value = "Too many login attempts. Please wait a moment and try again.";
			else if (e instanceof TypeError)
				error.value = "Could not reach the server. Check your connection and try again.";
			else error.value = e.message || "Could not log in. Please try again.";
		} finally {
			busy.value = false;
		}
	}
</script>
<template>
	<main class="wlo-page">
		<div class="wlo-wrap wlo-wrap-narrow">
			<WebNav current="login" />
			<section class="wlo-panel">
				<div class="wlo-sign">
					<a href="/" class="wlo-eyebrow">WONDERLAND GONLINE</a>
					<h1>Welcome back</h1>
				</div>
				<p class="wlo-tagline">Log in to your account.</p>
				<p v-if="checking" role="status" class="wlo-muted" style="text-align: center">
					Checking your session…
				</p>
				<form v-else @submit.prevent="login">
					<fieldset :disabled="busy" class="wlo-fields">
						<label>
							<span>Username</span>
							<input
								v-model="values.username"
								autocomplete="username"
								maxlength="14"
								required
							/>
						</label>
						<label>
							<span>Password</span>
							<input
								v-model="values.password"
								type="password"
								autocomplete="current-password"
								maxlength="14"
								required
							/>
						</label>
						<p v-if="error" role="alert" class="wlo-error">{{ error }}</p>
						<button class="wlo-button wlo-button-block" :disabled="busy">
							{{ busy ? "Logging in…" : "Log in" }}
						</button>
					</fieldset>
				</form>
				<p class="wlo-footer">
					New to Wonderland? <a href="/register" class="wlo-link">Create your account</a>
				</p>
			</section>
		</div>
	</main>
</template>
