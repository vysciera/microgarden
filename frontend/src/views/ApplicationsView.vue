<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate, routeClick } from '../state/router.js'
import FlashMessage from '../components/FlashMessage.vue'

const applications = ref([])
const summary = ref(null)
const microflower = ref({ status: 'unknown' })
const jobs = ref([])
const selectedJobID = ref('')
const jobEvents = ref([])
const error = ref('')
const message = ref('')
let timer = null
const selectedJob = computed(() => jobs.value.find((job) => job.id === selectedJobID.value) || null)

async function load() {
  try {
    const [apps, stats, jobData] = await Promise.all([api('/api/applications'), api('/api/summary'), api('/api/jobs?limit=50').catch(() => null)])
    applications.value = apps.applications
    summary.value = stats.summary
    microflower.value = stats.microflower || stats.runtime_agent || { status: 'unknown' }
    if (jobData?.jobs) jobs.value = jobData.jobs
  } catch (caught) { error.value = caught.message }
}

async function refreshAgent() {
  try {
    const [data, jobData] = await Promise.all([api('/api/microflower'), api('/api/jobs?limit=50').catch(() => null)])
    microflower.value = data.microflower || { status: 'unknown' }
    if (jobData?.jobs) jobs.value = jobData.jobs
    if (selectedJobID.value) await loadJobEvents(selectedJobID.value, true)
  } catch (caught) {
    microflower.value = { status: 'disconnected', error: caught.message }
  }
}

function acceptJob(job, text = 'job queued') {
  if (!job) return
  const index = jobs.value.findIndex((item) => item.id === job.id)
  if (index >= 0) jobs.value[index] = job
  else jobs.value.unshift(job)
  selectedJobID.value = job.id
  jobEvents.value = []
  message.value = `${text} · ${job.id}`
  window.setTimeout(() => loadJobEvents(job.id), 100)
}

async function loadJobEvents(jobID, quiet = false) {
  if (!jobID) return
  try {
    const after = quiet && jobEvents.value.length ? jobEvents.value[jobEvents.value.length - 1].id : 0
    const data = await api(`/api/jobs/${jobID}/events?after=${after}&limit=500`)
    const incoming = data.events || []
    if (after) {
      const seen = new Set(jobEvents.value.map((event) => event.id))
      jobEvents.value = [...jobEvents.value, ...incoming.filter((event) => !seen.has(event.id))].slice(-5000)
    } else {
      jobEvents.value = incoming
    }
  } catch (caught) { if (!quiet) error.value = caught.message }
}

async function viewJob(job) {
  selectedJobID.value = job.id
  await loadJobEvents(job.id)
}

async function cancelJob(job) {
  if (!confirm(`Cancel ${job.kind} job ${job.id}?`)) return
  try {
    const data = await api(`/api/jobs/${job.id}/cancel`, { method: 'POST' })
    acceptJob(data.job, 'cancellation requested')
    await refreshAgent()
  } catch (caught) { error.value = caught.message }
}

async function cleanupRuntime() {
  try {
    const data = await api('/api/microflower/cleanup', { method: 'POST' })
    acceptJob(data.job, 'cleanup queued')
    await refreshAgent()
  } catch (caught) { error.value = caught.message }
}
onMounted(async () => {
  await load()
  timer = window.setInterval(refreshAgent, 2500)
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
      <div><strong class="agent-state">{{ microflower.status }}</strong><span>microflower</span></div>
    </div>
    <p v-if="microflower.error" class="agent-error">{{ microflower.error }}</p>
    <p v-else class="agent-note"><template v-if="microflower.active_jobs || microflower.queued_jobs">jobs · {{ microflower.active_jobs || 0 }} running · {{ microflower.queued_jobs || 0 }} queued</template><template v-if="microflower.registries?.length"><template v-if="microflower.active_jobs || microflower.queued_jobs"> · </template>registry authentication · {{ microflower.registries.join(', ') }}</template><template v-if="microflower.last_cleanup_at"> · last cleanup {{ new Date(microflower.last_cleanup_at).toLocaleString() }}</template></p>
    <div v-if="applications.length" class="application-list">
      <a v-for="app in applications" :key="app.id" :href="`/applications/${app.id}`" class="application-row" @click="routeClick($event, `/applications/${app.id}`)">
        <div><span class="status-dot" :class="app.desired_state"></span><strong>{{ app.name }}</strong><small>{{ app.primary_domain }}</small></div>
        <div class="row-meta"><span>{{ app.runtime_type }}</span><span>{{ app.active_release_id ? 'release selected' : 'no active release' }}</span><span>{{ app.desired_state }}</span></div>
      </a>
    </div>
    <div v-else class="empty-state"><p>No applications registered.</p><button @click="navigate('/applications/new')">create the first application</button></div>
    <details class="panel collapsible-panel jobs-panel" open>
      <summary class="section-heading collapsible-heading"><div><p class="eyebrow">microflower</p><h2>control-plane jobs</h2></div><div class="collapsible-meta"><span>{{ jobs.length }} retained</span><span class="collapse-mark" aria-hidden="true">⌄</span></div></summary>
      <div class="collapsible-content">
        <p v-if="!jobs.length" class="muted job-empty">No Microflower jobs have been retained yet.</p>
        <div v-else class="record-list job-list">
          <article v-for="job in jobs" :key="job.id" class="record job-record" :class="`job-${job.status}`">
            <div><strong>{{ job.kind }} · {{ job.status }}</strong><small>{{ job.application_id || 'global' }} · {{ job.stage || '—' }} · {{ new Date(job.created_at).toLocaleString() }}</small><small v-if="job.message">{{ job.message }}</small><small v-if="job.error" class="danger-text">{{ job.error }}</small></div>
            <div><button class="text-button" @click="viewJob(job)">{{ selectedJobID === job.id ? 'refresh output' : 'view output' }}</button><button v-if="['queued','running'].includes(job.status)" class="text-button danger-text" @click="cancelJob(job)">cancel</button></div>
          </article>
        </div>
        <div v-if="selectedJob" class="job-output">
          <div class="job-output-head"><span>{{ selectedJob.id }} · {{ selectedJob.stage || selectedJob.status }}</span><button class="text-button" @click="loadJobEvents(selectedJob.id)">refresh</button></div>
          <pre>{{ jobEvents.length ? jobEvents.map((event) => `[${new Date(event.created_at).toLocaleTimeString()}] ${event.stage || event.level}  ${event.message}`).join('\n') : 'No retained output yet.' }}</pre>
        </div>
      </div>
    </details>
  </section>
</template>
