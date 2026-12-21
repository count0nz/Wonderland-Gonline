<script setup>
	import { reactive, ref } from "vue";
	const values = reactive({ username: "", password: "", confirmation: "", email: "" });
	const busy = ref(false),
		complete = ref(false),
		error = ref(""),
		result = ref("");
	async function register() {
		if (busy.value) return;
		error.value = "";
		if (values.password !== values.confirmation) {
			error.value = "Passwords do not match.";
			return;
		}
		if (!/^[\x20-\x7e]+$/.test(values.password)) {
			error.value = "Use printable ASCII characters for the game client.";
			return;
		}
		busy.value = true;
		try {
			const response = await fetch("/register", {
				method: "POST",
				headers: { "Content-Type": "application/json" },
				body: JSON.stringify({
					username: values.username,
					password: values.password,
					email: values.email,
				}),
			});
			if (!response.ok) {
				let text = "Could not create your account. Please try again.";
				if (response.status === 409)
					text = "That username is already taken. Choose another.";
				else if (response.status === 429)
					text = "Registration is busy. Please try again shortly.";
				else if (response.status === 400) {
					const data = await response.json();
					text = data.error || text;
				}
				throw Error(text);
			}
			result.value = `Account ${values.username} created. Open the game and log in with your username and password.`;
			complete.value = true;
			values.password = "";
			values.confirmation = "";
		} catch (e) {
			error.value =
				e instanceof TypeError
					? "Could not confirm account creation. Check your connection and try logging in before submitting again."
					: e.message;
		} finally {
			busy.value = false;
		}
	}
</script>
<template>
	<main class="wlo-register">
		<section class="wlo-panel">
			<div class="wlo-sign">
				<a href="/" class="wlo-eyebrow">WONDERLAND GONLINE</a>
				<h1>Create your account</h1>
			</div>
			<p class="wlo-tagline">Your next adventure starts here.</p>
			<p v-if="complete" role="status" class="wlo-success">{{ result }}</p>
			<form v-else @submit.prevent="register" class="wlo-form">
				<fieldset :disabled="busy" class="wlo-fields">
					<label
						><span>Username</span
						><input
							v-model="values.username"
							minlength="8"
							maxlength="10"
							pattern="[A-Za-z0-9_]+"
							autocomplete="username"
							required
						/><small>8–10 letters, numbers or underscores.</small></label
					><label
						><span>Password</span
						><input
							v-model="values.password"
							type="password"
							minlength="8"
							maxlength="10"
							autocomplete="new-password"
							required
						/><small>8–10 printable ASCII characters.</small></label
					><label
						><span>Confirm password</span
						><input
							v-model="values.confirmation"
							type="password"
							minlength="8"
							maxlength="10"
							autocomplete="new-password"
							required /></label
					><label
						><span>Email (optional)</span
						><input
							v-model="values.email"
							type="email"
							maxlength="254"
							autocomplete="email"
					/></label>
					<p v-if="error" role="alert" class="wlo-error">{{ error }}</p>
					<button class="wlo-button" :disabled="busy">
						{{ busy ? "Creating account…" : "Create account" }}
					</button>
				</fieldset>
			</form>
			<p class="wlo-footer">Already registered? Open the game and log in.</p>
		</section>
	</main>
</template>

<style scoped>
	.wlo-register {
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		min-height: 100vh;
		min-height: 100dvh;
		padding: 3.5rem 1rem 2.5rem;
		overflow: hidden;
		font-family: ui-rounded, "Trebuchet MS", "Segoe UI", Verdana, system-ui, sans-serif;
		/* Hayden's Wonderland Online wallpaper: anchored to the top so the
		   logo (top-left) and angel stay in frame when cover crops. */
		background:
			url("./assets/wonderland-wallpaper.jpg") 50% 0% / cover no-repeat,
			#1d4fd7;
	}

	/* ---- parchment panel with wooden sign ---- */
	.wlo-panel {
		position: relative;
		z-index: 1;
		width: 100%;
		max-width: 31rem;
		padding: 3.4rem 2.2rem 1.9rem;
		border: 0.32rem solid #8a5a2b;
		border-radius: 1.6rem;
		background:
			radial-gradient(
				ellipse 120% 90% at 50% 0%,
				rgba(255, 253, 242, 0.96) 0%,
				rgba(255, 253, 242, 0) 55%
			),
			linear-gradient(
				180deg,
				rgba(255, 246, 217, 0.94) 0%,
				rgba(251, 238, 196, 0.93) 58%,
				rgba(246, 223, 168, 0.94) 100%
			);
		box-shadow:
			inset 0 0 0 0.22rem #e9c46a,
			inset 0 0 0 0.42rem #fff3cf,
			0 1.4rem 2.6rem rgba(46, 92, 140, 0.38),
			0 0.35rem 0 rgba(110, 72, 38, 0.55);
		color: #5b3a17;
	}
	.wlo-sign {
		position: absolute;
		top: -2.35rem;
		left: 50%;
		transform: translateX(-50%) rotate(-1.2deg);
		width: min(26rem, 92%);
		padding: 0.85rem 1.2rem 1rem;
		text-align: center;
		border: 0.26rem solid #6e4520;
		border-radius: 1.1rem;
		background:
			repeating-linear-gradient(
				93deg,
				rgba(0, 0, 0, 0.07) 0 0.14rem,
				transparent 0.14rem 2.6rem
			),
			linear-gradient(180deg, #b57e42 0%, #9a6530 52%, #7f5125 100%);
		box-shadow:
			inset 0 0 0 0.18rem rgba(255, 214, 140, 0.55),
			0 0.55rem 1.1rem rgba(74, 47, 18, 0.45);
	}
	.wlo-sign::before,
	.wlo-sign::after {
		content: "";
		position: absolute;
		top: 50%;
		width: 0.62rem;
		height: 0.62rem;
		border-radius: 50%;
		background: radial-gradient(circle at 35% 30%, #ffe9a8, #c98f1f 75%);
		box-shadow: 0 1px 2px rgba(0, 0, 0, 0.45);
		transform: translateY(-50%);
	}
	.wlo-sign::before {
		left: 0.65rem;
	}
	.wlo-sign::after {
		right: 0.65rem;
	}
	.wlo-eyebrow {
		display: block;
		font-size: 0.68rem;
		font-weight: 800;
		letter-spacing: 0.34em;
		color: #ffe9a8;
		text-decoration: none;
		text-shadow: 0 1px 0 rgba(74, 47, 18, 0.8);
	}
	.wlo-eyebrow:hover {
		color: #fff6d9;
		text-decoration: underline;
	}
	.wlo-sign h1 {
		margin: 0.3rem 0 0;
		font-size: clamp(1.55rem, 6vw, 2.05rem);
		font-weight: 900;
		letter-spacing: 0.01em;
		line-height: 1.12;
		color: #fff8e1;
		text-shadow:
			0 2px 0 #6e4520,
			0 3px 0 rgba(74, 47, 18, 0.55),
			0 0.35rem 0.7rem rgba(74, 47, 18, 0.45);
	}
	.wlo-tagline {
		margin: 0.4rem 0 1.35rem;
		text-align: center;
		font-size: 1rem;
		font-weight: 700;
		color: #a15c1f;
	}
	.wlo-tagline::before,
	.wlo-tagline::after {
		content: "✦";
		margin: 0 0.55rem;
		color: #e9a13b;
		font-size: 0.85em;
	}

	/* ---- form ---- */
	.wlo-fields {
		display: grid;
		gap: 1rem;
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	.wlo-fields label {
		display: block;
		font-size: 0.92rem;
		font-weight: 800;
		color: #6e4520;
	}
	.wlo-fields label > span {
		display: block;
		margin-bottom: 0.38rem;
	}
	.wlo-fields label > span::before {
		content: "◆";
		margin-right: 0.45rem;
		font-size: 0.62em;
		vertical-align: 0.18em;
		color: #ef7fae;
	}
	.wlo-fields input {
		display: block;
		width: 100%;
		padding: 0.72rem 0.95rem;
		border: 0.16rem solid #d9b878;
		border-radius: 0.85rem;
		background: linear-gradient(180deg, #fffef8, #fff8e3);
		box-shadow:
			inset 0 2px 5px rgba(138, 90, 43, 0.16),
			0 1px 0 rgba(255, 255, 255, 0.9);
		font: inherit;
		font-size: 1rem;
		font-weight: 600;
		color: #4a2f10;
	}
	.wlo-fields input:focus {
		outline: none;
		border-color: #ef7fae;
		box-shadow:
			0 0 0 0.24rem rgba(239, 127, 174, 0.35),
			inset 0 2px 5px rgba(138, 90, 43, 0.12);
	}
	.wlo-fields small {
		display: block;
		margin-top: 0.34rem;
		font-size: 0.8rem;
		font-weight: 600;
		color: #97703c;
	}
	.wlo-button {
		width: 100%;
		margin-top: 0.35rem;
		padding: 0.9rem 1.2rem;
		border: 0.2rem solid #a33d68;
		border-radius: 999px;
		background: linear-gradient(180deg, #ffb3cd 0%, #f97dab 46%, #ec5b93 100%);
		box-shadow:
			inset 0 0.22rem 0 rgba(255, 255, 255, 0.55),
			inset 0 0 0 0.16rem rgba(255, 233, 168, 0.65),
			0 0.42rem 0 #a33d68,
			0 0.8rem 1.2rem rgba(163, 61, 104, 0.35);
		font: inherit;
		font-size: 1.12rem;
		font-weight: 900;
		letter-spacing: 0.02em;
		color: #fff;
		text-shadow: 0 2px 0 rgba(163, 61, 104, 0.75);
		cursor: pointer;
		transition:
			transform 0.12s ease,
			box-shadow 0.12s ease,
			filter 0.12s ease;
	}
	.wlo-button:hover:not(:disabled) {
		filter: brightness(1.06);
		transform: translateY(-2px);
		box-shadow:
			inset 0 0.22rem 0 rgba(255, 255, 255, 0.55),
			inset 0 0 0 0.16rem rgba(255, 233, 168, 0.65),
			0 0.55rem 0 #a33d68,
			0 1rem 1.4rem rgba(163, 61, 104, 0.38);
	}
	.wlo-button:active:not(:disabled) {
		transform: translateY(3px);
		box-shadow:
			inset 0 0.22rem 0 rgba(255, 255, 255, 0.45),
			inset 0 0 0 0.16rem rgba(255, 233, 168, 0.65),
			0 0.14rem 0 #a33d68,
			0 0.4rem 0.8rem rgba(163, 61, 104, 0.35);
	}
	.wlo-button:focus-visible {
		outline: 0.24rem solid rgba(79, 168, 232, 0.75);
		outline-offset: 0.2rem;
	}
	.wlo-button:disabled {
		cursor: not-allowed;
		filter: saturate(0.55) brightness(1.05);
		opacity: 0.75;
	}
	.wlo-error {
		margin: 0;
		padding: 0.75rem 1rem;
		border: 0.16rem solid #e58a8a;
		border-radius: 0.85rem;
		background: #fff0f0;
		font-size: 0.92rem;
		font-weight: 700;
		color: #a12626;
		white-space: pre-wrap;
	}
	.wlo-success {
		margin: 0;
		padding: 1rem 1.1rem;
		border: 0.16rem solid #7cc46a;
		border-radius: 0.85rem;
		background: linear-gradient(180deg, #f2ffe9, #e2f7d2);
		font-weight: 700;
		color: #2f6b1e;
		white-space: pre-wrap;
	}
	.wlo-footer {
		margin: 1.4rem 0 0;
		text-align: center;
		font-size: 0.9rem;
		font-weight: 600;
		color: #97703c;
	}

	@media (min-width: 64rem) {
		.wlo-register {
			justify-content: flex-start;
			padding-left: clamp(2rem, 6vw, 7rem);
		}
	}

	@media (max-width: 36rem) {
		.wlo-register {
			padding: 3.2rem 0.7rem 1.6rem;
			align-items: flex-start;
			/* keep the angel's face in frame when cover crops the sides */
			background-position: 66% 0%;
		}
		.wlo-panel {
			padding: 3.1rem 1.15rem 1.5rem;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.wlo-button {
			transition: none;
		}
	}
</style>
