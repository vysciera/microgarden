<script setup>
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate } from '../state/router.js'
import FlashMessage from '../components/FlashMessage.vue'

const props = defineProps({ id: { type: String, required: true } })
const app = ref(null)
const domains = ref([])
const releases = ref([])
const configuration = ref([])
const runtime = ref({ state: 'unknown' })
const logs = ref('')
const error = ref('')
const message = ref('')
const editing = ref(false)
const staticFile = ref(null)
const configForm = reactive({ name: '', kind: 'variable', value: '' })
let timer = null

const form = reactive({ name: '', slug: '', description: '', runtime_type: 'static', visibility: 'public', primary_domain: '', persistent_path: '/data' })
const domainForm = reactive({ hostname: '', primary: false })
const releaseForm = reactive({ version: '', image_ref: '', digest: '', notes: '' })
const staticForm = reactive({ version: '', notes: '' })
const activeRelease = computed(() => releases.value.find((release) => release.active))
const runtimeState = computed(() => runtime.value?.state || 'unknown')

function populate() {
  if (!app.value) return
  Object.assign(form, {
    name: app.value.name,
    slug: app.value.slug,
    description: app.value.description || '',
    runtime_type: app.value.runtime_type,
    visibility: app.value.visibility,
    primary_domain: app.value.primary_domain || '',
    persistent_path: app.value.persistent_path || '/data',
  })
}

function showRuntimeError(data) {
  if (data?.runtime_error) message.value = `saved; runtime reconcile: ${data.runtime_error}`
}

async function load() {
  error.value = ''
  try {
    const data = await api(`/api/applications/${props.id}`)
    app.value = data.application
    domains.value = data.domains
    releases.value = data.releases
    configuration.value = data.configuration || []
    runtime.value = data.runtime || { state: 'unknown' }
    populate()
  } catch (caught) {
    error.value = caught.message
  }
}

async function refreshRuntime() {
  try {
    const data = await api(`/api/applications/${props.id}/runtime`)
    runtime.value = data.runtime || { state: 'unknown' }
  } catch (caught) {
    runtime.value = { state: 'unknown', error: caught.message }
  }
}

async function save() {
  try {
    const data = await api(`/api/applications/${props.id}`, { method: 'PUT', body: JSON.stringify(form) })
    app.value = data.application
    editing.value = false
    message.value = 'application updated'
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function setState(state) {
  try {
    const data = await api(`/api/applications/${props.id}/state`, { method: 'POST', body: JSON.stringify({ state }) })
    app.value = data.application
    message.value = `desired state set to ${state}`
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function restart() {
  try {
    const data = await api(`/api/applications/${props.id}/restart`, { method: 'POST' })
    runtime.value = data.runtime
    message.value = 'runtime restarted'
  } catch (caught) { error.value = caught.message }
}

async function loadLogs() {
  try {
    const data = await api(`/api/applications/${props.id}/logs?tail=300`)
    logs.value = data.logs || '(no output)'
  } catch (caught) { error.value = caught.message }
}

async function addDomain() {
  try {
    const data = await api(`/api/applications/${props.id}/domains`, { method: 'POST', body: JSON.stringify(domainForm) })
    domainForm.hostname = ''
    domainForm.primary = false
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function makePrimary(id) {
  try {
    const data = await api(`/api/applications/${props.id}/domains/${id}/primary`, { method: 'PUT' })
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function removeDomain(id) {
  if (!confirm('Remove this domain alias?')) return
  try {
    const data = await api(`/api/applications/${props.id}/domains/${id}`, { method: 'DELETE' })
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function saveConfiguration() {
  try {
    const data = await api(`/api/applications/${props.id}/configuration`, { method: 'POST', body: JSON.stringify(configForm) })
    Object.assign(configForm, { name: '', kind: 'variable', value: '' })
    message.value = 'runtime configuration updated'
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function replaceConfiguration(item) {
  const value = prompt(item.kind !== 'variable' ? `Replace secret ${item.name}` : `New value for ${item.name}`, item.kind !== 'variable' ? '' : item.value)
  if (value === null) return
  try {
    const data = await api(`/api/applications/${props.id}/configuration`, { method: 'POST', body: JSON.stringify({ name: item.name, kind: item.kind, value }) })
    message.value = `${item.name} updated`
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function removeConfiguration(id) {
  if (!confirm('Remove this runtime configuration value?')) return
  try {
    const data = await api(`/api/applications/${props.id}/configuration/${id}`, { method: 'DELETE' })
    message.value = 'runtime configuration removed'
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function addContainerRelease() {
  try {
    await api(`/api/applications/${props.id}/releases`, { method: 'POST', body: JSON.stringify(releaseForm) })
    Object.assign(releaseForm, { version: '', image_ref: '', digest: '', notes: '' })
    await load()
  } catch (caught) { error.value = caught.message }
}

function chooseStaticFile(event) {
  staticFile.value = event.target.files?.[0] || null
}

async function uploadStaticRelease() {
  if (!staticFile.value) {
    error.value = 'choose a ZIP release first'
    return
  }
  try {
    const body = new FormData()
    body.append('version', staticForm.version)
    body.append('notes', staticForm.notes)
    body.append('file', staticFile.value)
    await api(`/api/applications/${props.id}/releases/static`, { method: 'POST', body })
    staticForm.version = ''
    staticForm.notes = ''
    staticFile.value = null
    message.value = 'static release uploaded'
    await load()
  } catch (caught) { error.value = caught.message }
}

async function activateRelease(id) {
  try {
    const data = await api(`/api/applications/${props.id}/releases/${id}/activate`, { method: 'PUT' })
    message.value = 'active release updated'
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function removeRelease(id) {
  if (!confirm('Delete this release? Static release files are also removed.')) return
  try {
    await api(`/api/applications/${props.id}/releases/${id}`, { method: 'DELETE' })
    await load()
  } catch (caught) { error.value = caught.message }
}

async function removeApplication() {
  if (!confirm(`Delete ${app.value?.name}? The runtime container and network will be removed on reconciliation. Persistent application data is retained.`)) return
  try {
    await api(`/api/applications/${props.id}`, { method: 'DELETE' })
    navigate('/dashboard')
  } catch (caught) { error.value = caught.message }
}

function bytes(value) {
  if (!value) return '—'
  const mb = value / (1024 * 1024)
  return mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb.toFixed(1)} MB`
}

function uptime(startedAt) {
  if (!startedAt) return '—'
  const seconds = Math.max(0, Math.floor((Date.now() - new Date(startedAt).getTime()) / 1000))
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  return days ? `${days}d ${hours}h` : hours ? `${hours}h ${minutes}m` : `${minutes}m`
}

onMounted(async () => {
  await load()
  timer = window.setInterval(refreshRuntime, 10000)
})
onUnmounted(() => { if (timer) window.clearInterval(timer) })
</script>

<template>
  <section v-if="app" class="page">
    <header class="page-header application-title">
      <div>
        <p class="eyebrow">application · {{ app.id }}</p>
        <h1>{{ app.name }}</h1>
        <a v-if="app.primary_domain" class="domain-link" :href="`https://${app.primary_domain}`" target="_blank" rel="noopener">{{ app.primary_domain }} ↗</a>
      </div>
      <div class="header-actions">
        <button class="secondary" @click="editing = !editing">{{ editing ? 'close edit' : 'edit' }}</button>
        <button v-if="app.desired_state === 'running'" class="secondary" :disabled="runtimeState !== 'running'" @click="restart">restart</button>
        <button v-if="app.desired_state === 'stopped'" @click="setState('running')">start</button>
        <button v-else class="danger" @click="setState('stopped')">stop</button>
      </div>
    </header>

    <FlashMessage :message="error" kind="error" />
    <FlashMessage :message="message" />

    <div class="runtime-banner">
      <div><span class="status-dot" :class="app.desired_state"></span><strong>desired {{ app.desired_state }}</strong></div>
      <div><span>observed runtime</span><strong>{{ runtimeState }}</strong></div>
      <div><span>health</span><strong>{{ runtime.health || 'unknown' }}</strong></div>
      <p v-if="runtime.error">{{ runtime.error }}</p>
      <p v-else>release {{ runtime.release_id || '—' }} · container {{ runtime.container_id || '—' }}</p>
    </div>

    <section class="panel runtime-metrics">
      <div><span>uptime</span><strong>{{ uptime(runtime.started_at) }}</strong></div>
      <div><span>memory</span><strong>{{ bytes(runtime.memory_bytes) }}</strong></div>
      <div><span>cpu</span><strong>{{ runtime.cpu_percent == null ? '—' : `${runtime.cpu_percent.toFixed(2)}%` }}</strong></div>
      <div><span>restarts</span><strong>{{ runtime.restart_count ?? '—' }}</strong></div>
      <div class="runtime-metrics-action"><button class="secondary" @click="refreshRuntime">refresh</button></div>
    </section>

    <form v-if="editing" class="panel form-grid" @submit.prevent="save">
      <h2 class="full">application settings</h2>
      <label>name<input v-model="form.name" required></label>
      <label>slug<input v-model="form.slug" required></label>
      <label class="full">primary domain<input v-model="form.primary_domain" required></label>
      <label>runtime<select v-model="form.runtime_type"><option value="static">static</option><option value="container">container</option></select></label>
      <label v-if="form.runtime_type === 'container'">persistent path<input v-model="form.persistent_path" placeholder="/data" required><small>Container path backed by Microgarden-managed host storage. Use the path your image actually writes to, e.g. /app/data.</small></label>
      <label>visibility<select v-model="form.visibility"><option value="public">public</option><option value="unlisted">unlisted</option><option value="private">private</option></select></label>
      <label class="full">description<textarea v-model="form.description" rows="5"></textarea></label>
      <div class="form-actions full"><button>save changes</button></div>
    </form>

    <div class="detail-grid">
      <section class="panel">
        <div class="section-heading">
          <div><p class="eyebrow">releases</p><h2>{{ activeRelease?.version || 'no active release' }}</h2></div>
          <span>{{ app.runtime_type }}</span>
        </div>

        <form v-if="app.runtime_type === 'container'" class="stack-form" @submit.prevent="addContainerRelease">
          <label>version<input v-model="releaseForm.version" placeholder="v0.4.0" required></label>
          <label>container image<input v-model="releaseForm.image_ref" placeholder="ghcr.io/example/project:v0.4.0" required><small>Private ghcr.io images use the runtime agent credential when configured.</small></label>
          <label>digest<input v-model="releaseForm.digest" placeholder="sha256:… (recommended)"></label>
          <label>notes<textarea v-model="releaseForm.notes" rows="3"></textarea></label>
          <button>add container release</button>
        </form>

        <form v-else class="stack-form" @submit.prevent="uploadStaticRelease">
          <label>version<input v-model="staticForm.version" placeholder="v0.4.0" required></label>
          <label>site ZIP<input type="file" accept=".zip,application/zip" required @change="chooseStaticFile"><small>index.html must be at the root of the ZIP.</small></label>
          <label>notes<textarea v-model="staticForm.notes" rows="3"></textarea></label>
          <button>upload static release</button>
        </form>

        <div class="record-list">
          <article v-for="release in releases" :key="release.id" class="record">
            <div>
              <strong>{{ release.version }}</strong>
              <small>{{ release.image_ref || release.kind }}</small>
              <small>{{ new Date(release.created_at).toLocaleString() }}</small>
            </div>
            <div>
              <span v-if="release.active" class="tag">active</span>
              <button v-else class="text-button" @click="activateRelease(release.id)">activate</button>
              <button v-if="!release.active" class="text-button danger-text" @click="removeRelease(release.id)">delete</button>
            </div>
          </article>
        </div>
      </section>

      <section class="panel">
        <div class="section-heading">
          <div><p class="eyebrow">domains</p><h2>{{ app.primary_domain }}</h2></div>
          <span>{{ domains.length }}</span>
        </div>
        <form class="stack-form" @submit.prevent="addDomain">
          <label>hostname<input v-model="domainForm.hostname" placeholder="alias.neworigami.com" required></label>
          <label class="check"><input v-model="domainForm.primary" type="checkbox"> make primary</label>
          <button>add domain</button>
        </form>
        <div class="record-list">
          <article v-for="domain in domains" :key="domain.id" class="record">
            <div><strong>{{ domain.hostname }}</strong><small>{{ domain.primary ? 'primary' : 'alias' }} · {{ domain.enabled ? 'enabled' : 'disabled' }}</small></div>
            <div>
              <span v-if="domain.primary" class="tag">primary</span>
              <button v-else class="text-button" @click="makePrimary(domain.id)">make primary</button>
              <button v-if="!domain.primary" class="text-button danger-text" @click="removeDomain(domain.id)">remove</button>
            </div>
          </article>
        </div>
      </section>
    </div>

    <section v-if="app.runtime_type === 'container'" class="panel storage-panel">
      <div class="section-heading">
        <div><p class="eyebrow">storage</p><h2>persistent data</h2></div>
        <span>managed</span>
      </div>
      <div class="storage-summary">
        <div><span>container path</span><strong>{{ app.persistent_path || '/data' }}</strong></div>
        <div><span>host identity</span><strong>applications/{{ app.id }}/data</strong></div>
      </div>
      <p class="muted config-note">Microgarden binds the same host-side directory to this path every time the container is replaced. If an image declares a Docker VOLUME at a different path, the runtime will refuse to start rather than silently create an anonymous state volume.</p>
      <div v-if="runtime.warnings?.length" class="storage-warnings">
        <p v-for="warning in runtime.warnings" :key="warning">{{ warning }}</p>
      </div>
    </section>

    <section v-if="app.runtime_type === 'container'" class="panel configuration-panel">
      <div class="section-heading">
        <div><p class="eyebrow">configuration</p><h2>environment</h2></div>
        <span>{{ configuration.length }}</span>
      </div>
      <form class="config-form" @submit.prevent="saveConfiguration">
        <label>name<input v-model="configForm.name" placeholder="APP_ENV" required></label>
        <label>kind<select v-model="configForm.kind"><option value="variable">variable</option><option value="secret">secret env</option><option value="secret_file">secret file</option></select></label>
        <label class="config-value">value<input v-model="configForm.value" :type="configForm.kind === 'variable' ? 'text' : 'password'" required autocomplete="off"></label>
        <button>save</button>
      </form>
      <p class="muted config-note">Configuration belongs to the application, not a release. Changing it replaces a running container while preserving the active release and the configured persistent storage directory. Secret values are never returned to the browser after they are saved.</p>
      <div class="record-list">
        <article v-for="item in configuration" :key="item.id" class="record">
          <div>
            <strong>{{ item.name }}</strong>
            <small>{{ item.kind === 'variable' ? `${item.value} · variable` : item.kind === 'secret_file' ? '•••••••• · secret file' : '•••••••• · secret env' }}</small>
          </div>
          <div>
            <button class="text-button" @click="replaceConfiguration(item)">{{ item.kind === 'variable' ? 'edit' : 'replace' }}</button>
            <button class="text-button danger-text" @click="removeConfiguration(item.id)">remove</button>
          </div>
        </article>
      </div>
    </section>

    <section class="panel logs-panel">
      <div class="section-heading"><div><p class="eyebrow">runtime</p><h2>container logs</h2></div><button class="secondary" @click="loadLogs">load latest</button></div>
      <pre>{{ logs || 'Logs are loaded on demand.' }}</pre>
    </section>

    <section class="panel danger-zone">
      <div><p class="eyebrow">destructive</p><h2>delete application</h2><p class="muted">Removes Microgarden metadata, routes, runtime container, and application network. Persistent application data is deliberately retained on disk.</p></div>
      <button class="danger" @click="removeApplication">delete application</button>
    </section>
  </section>
  <section v-else class="page"><FlashMessage :message="error || 'loading…'" :kind="error ? 'error' : 'info'" /></section>
</template>
