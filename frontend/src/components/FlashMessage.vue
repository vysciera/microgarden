<script setup>
defineProps({ message: { type: String, default: '' }, kind: { type: String, default: 'info' } })
</script>
<template><p v-if="message" class="flash" :class="`flash-${kind}`">{{ message }}</p></template>
