<script setup>
	import { onBeforeUnmount, onMounted } from "vue";
	import "./wonderland.css";

	const props = defineProps({
		title: { type: String, required: true },
		confirmLabel: { type: String, default: "Confirm" },
		busy: { type: Boolean, default: false },
		error: { type: String, default: "" },
	});
	const emit = defineEmits(["confirm", "cancel"]);
	function cancel() {
		if (!props.busy) emit("cancel");
	}
	function keydown(event) {
		if (event.key === "Escape") cancel();
	}
	onMounted(() => window.addEventListener("keydown", keydown));
	onBeforeUnmount(() => window.removeEventListener("keydown", keydown));
</script>
<template>
	<div class="wlo-overlay" @click.self="cancel">
		<div class="wlo-dialog" role="dialog" aria-modal="true" :aria-label="title">
			<h2>{{ title }}</h2>
			<slot />
			<p v-if="error" role="alert" class="wlo-error">{{ error }}</p>
			<div class="wlo-dialog-actions">
				<button type="button" class="wlo-ghost" :disabled="busy" @click="cancel">
					Cancel
				</button>
				<button
					type="button"
					class="wlo-button wlo-button-small"
					:disabled="busy"
					@click="emit('confirm')"
				>
					{{ busy ? "Sending…" : confirmLabel }}
				</button>
			</div>
		</div>
	</div>
</template>
