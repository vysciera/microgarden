<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate, routeClick } from '../state/router.js'
import FlashMessage from '../components/FlashMessage.vue'

const applications = ref([])
const summary = ref(null)
const runtimeAgent = ref({ status: 'unknown' })
const error = ref('')
const message = ref('')
let timer = null

async function load() {
  try {
    const [apps, stats] = await Promise.all([api('/api/applications'), api('/api/summary')])
    applications.value = apps.applications
    summary.value = stats.summary
    runtimeAgent.value = stats.runtime_agent || { status: 'unknown' }
  } catch (caught) { error.value = caught.message }
}

async function refreshAgent() {
  try {
    const data = await api('/api/runtime-agent')
    runtimeAgent.value = data.runtime_agent || { status: 'unknown' }
  } catch (caught) {
    runtimeAgent.value = { status: 'disconnected', error: caught.message }
  }
}


async function cleanupRuntime() {
  try {
    const data = await api('/api/runtime-agent/cleanup', { method: 'POST' })
    const report = data.cleanup || {}
    message.value = `cleanup complete · ${report.removed_containers || 0} containers · ${report.removed_networks || 0} networks · ${report.removed_images || 0} images · ${report.removed_snapshots || 0} snapshots`
    await refreshAgent()
  } catch (caught) { error.value = caught.message }
}
onMounted(async () => {
  await load()
  timer = window.setInterval(refreshAgent, 5000)
})
onUnmounted(() => { if (timer) window.clearInterval(timer) })
</script>

<template>
  <section class="page">
    <header class="page-header">
      <div><p class="eyebrow">control plane</p><h1>applications</h1><p class="muted">Public works live on their own domains. Microgarden manages releases, runtime state, and routing.</p></div>
      <div class="header-actions"><button class="secondary" @click="cleanupRuntime">cleanup runtime</button><button @click="navigate('/applications/new')">new application</button></div>
    </header>
    <FlashMessage :message="error" kind="error" /><FlashMessage :message="message" />
    <div v-if="summary" class="stats stats-five">
      <div><strong>{{ summary.applications }}</strong><span>applications</span></div>
      <div><strong>{{ summary.running }}</strong><span>desired running</span></div>
      <div><strong>{{ summary.releases }}</strong><span>releases</span></div>
      <div><strong>{{ summary.domains }}</strong><span>domains</span></div>
      <div><strong class="agent-state">{{ runtimeAgent.status }}</strong><span>runtime agent</span></div>
    </div>
    <p v-if="runtimeAgent.error" class="agent-error">{{ runtimeAgent.error }}</p>
    <p v-else-if="runtimeAgent.registries?.length" class="agent-note">registry authentication · {{ runtimeAgent.registries.join(', ') }}<template v-if="runtimeAgent.last_cleanup_at"> · last cleanup {{ new Date(runtimeAgent.last_cleanup_at).toLocaleString() }}</template></p>
    <div v-if="applications.length" class="application-list">
      <a v-for="app in applications" :key="app.id" :href="`/applications/${app.id}`" class="application-row" @click="routeClick($event, `/applications/${app.id}`)">
        <div><span class="status-dot" :class="app.desired_state"></span><strong>{{ app.name }}</strong><small>{{ app.primary_domain }}</small></div>
        <div class="row-meta"><span>{{ app.runtime_type }}</span><span>{{ app.active_release_id ? 'release selected' : 'no active release' }}</span><span>{{ app.desired_state }}</span></div>
      </a>
    </div>
    <div v-else class="empty-state"><p>No applications registered.</p><button @click="navigate('/applications/new')">create the first application</button></div>
  </section>
</template>
