<script setup>
	import { computed, ref, watch } from "vue";
	import { webRequest } from "./web.js";
	import "./wonderland.css";

	const props = defineProps({
		characters: { type: Array, default: () => [] },
		idPrefix: { type: String, required: true },
		disabled: { type: Boolean, default: false },
	});
	const emit = defineEmits(["update:selection"]);

	const mode = ref(props.characters.length ? "own" : "gift");
	const characterId = ref(props.characters[0]?.id ?? "");
	const giftName = ref("");
	// idle | loading | found | choices | error
	const lookupState = ref("idle");
	const found = ref(null);
	const choices = ref([]);
	const lookupError = ref("");
	let lookupGeneration = 0;

	const selection = computed(() => {
		if (mode.value === "own") {
			const character = props.characters.find(
				(c) => String(c.id) === String(characterId.value),
			);
			return character
				? { mode: "own", character_id: character.id, label: character.name, valid: true }
				: { mode: "own", label: "", valid: false };
		}
		return found.value
			? {
					mode: "gift",
					recipient_name: found.value.character_name,
					label: found.value.character_name,
					valid: true,
				}
			: { mode: "gift", label: "", valid: false };
	});
	watch(selection, (value) => emit("update:selection", value), { immediate: true });

	function giftEdited() {
		lookupGeneration++;
		lookupState.value = "idle";
		found.value = null;
		choices.value = [];
		lookupError.value = "";
	}

	async function lookup(name = giftName.value.trim()) {
		if (props.disabled || lookupState.value === "loading") return;
		if (!name) {
			lookupState.value = "error";
			lookupError.value = "Enter a character or account name first.";
			return;
		}
		const generation = ++lookupGeneration;
		lookupState.value = "loading";
		lookupError.value = "";
		found.value = null;
		choices.value = [];
		try {
			const data = await webRequest(`/api/web/recipient?name=${encodeURIComponent(name)}`);
			if (generation !== lookupGeneration) return;
			found.value = { character_name: data.character_name, level: data.level };
			lookupState.value = "found";
		} catch (e) {
			if (generation !== lookupGeneration) return;
			if (e.status === 409 && Array.isArray(e.data?.characters) && e.data.characters.length) {
				choices.value = e.data.characters;
				lookupError.value = e.message;
				lookupState.value = "choices";
			} else if (e.status === 404) {
				lookupError.value = e.message || "No character found with that name.";
				lookupState.value = "error";
			} else {
				lookupError.value = e.message || "Could not look up that name. Please try again.";
				lookupState.value = "error";
			}
		}
	}

	function pickChoice(name) {
		giftName.value = name;
		lookup(name);
	}
</script>
<template>
	<fieldset class="wlo-fields" :disabled="disabled">
		<legend class="wlo-muted" style="font-weight: 800; margin-bottom: 0.5rem">
			Deliver to
		</legend>
		<div class="wlo-radio-row" role="radiogroup" aria-label="Recipient type">
			<label>
				<input
					v-model="mode"
					type="radio"
					:name="`${idPrefix}-mode`"
					value="own"
					:disabled="!characters.length"
				/>
				One of my characters
			</label>
			<label>
				<input v-model="mode" type="radio" :name="`${idPrefix}-mode`" value="gift" />
				Gift to another player
			</label>
		</div>
		<label v-if="mode === 'own'">
			<span>Character</span>
			<select v-model="characterId" :id="`${idPrefix}-character`">
				<option v-for="c in characters" :key="c.id" :value="c.id">
					{{ c.name }} — Lv {{ c.level }}
				</option>
			</select>
		</label>
		<div v-else>
			<label :for="`${idPrefix}-gift`"><span>Character or account name</span></label>
			<div class="wlo-inline">
				<input
					:id="`${idPrefix}-gift`"
					v-model="giftName"
					type="text"
					autocomplete="off"
					placeholder="e.g. their character name"
					@input="giftEdited"
					@keydown.enter.prevent="lookup()"
				/>
				<button
					type="button"
					class="wlo-ghost"
					:disabled="lookupState === 'loading'"
					@click="lookup()"
				>
					{{ lookupState === "loading" ? "Looking up…" : "Look up" }}
				</button>
			</div>
			<p
				v-if="lookupState === 'found'"
				role="status"
				class="wlo-success"
				style="margin-top: 0.8rem"
			>
				Send to {{ found.character_name }} (Lv {{ found.level }})
			</p>
			<div v-else-if="lookupState === 'choices'" style="margin-top: 0.8rem">
				<p role="alert" class="wlo-note">{{ lookupError }}</p>
				<p class="wlo-muted wlo-small">Choose which character receives it:</p>
				<div class="wlo-row">
					<button
						v-for="name in choices"
						:key="name"
						type="button"
						class="wlo-ghost"
						@click="pickChoice(name)"
					>
						{{ name }}
					</button>
				</div>
			</div>
			<p
				v-else-if="lookupState === 'error'"
				role="alert"
				class="wlo-error"
				style="margin-top: 0.8rem"
			>
				{{ lookupError }}
			</p>
		</div>
		<small class="wlo-hint">Delivered by in-game mail to the character above.</small>
	</fieldset>
</template>
