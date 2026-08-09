<script setup>
import { ref } from 'vue'

const props = defineProps({
  label: { type: String, required: true },
  hint: { type: String, default: '' },
  accept: { type: String, default: '' },
  selectedName: { type: String, default: '' },
})

const emit = defineEmits(['select'])
const input = ref(null)
const dragging = ref(false)
let dragDepth = 0

function pick() {
  input.value?.click()
}

function selected(event) {
  const file = event.target.files?.[0] || null
  if (file) emit('select', file)
  // Permit selecting the same file again after an import/upload.
  event.target.value = ''
}

function dragEnter() {
  dragDepth += 1
  dragging.value = true
}

function dragLeave() {
  dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) dragging.value = false
}

function dropped(event) {
  dragDepth = 0
  dragging.value = false
  const file = event.dataTransfer?.files?.[0] || null
  if (file) emit('select', file)
}

function keydown(event) {
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    pick()
  }
}
</script>

<template>
  <div
    class="file-drop"
    :class="{ 'is-dragging': dragging, 'has-file': selectedName }"
    role="button"
    tabindex="0"
    @click="pick"
    @keydown="keydown"
    @dragenter.prevent="dragEnter"
    @dragover.prevent="dragging = true"
    @dragleave.prevent="dragLeave"
    @drop.prevent="dropped"
  >
    <input ref="input" class="file-drop-input" type="file" :accept="accept" @change="selected">
    <span class="file-drop-label">{{ label }}</span>
    <strong v-if="selectedName" class="file-drop-name">{{ selectedName }}</strong>
    <span v-else class="file-drop-action">drop file here or click to choose</span>
    <small v-if="hint">{{ hint }}</small>
  </div>
</template>
