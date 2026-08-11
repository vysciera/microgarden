<script setup>
import { computed, onMounted, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate, routeClick } from '../state/router.js'
import FlashMessage from '../components/FlashMessage.vue'
import FileDropInput from '../components/FileDropInput.vue'

const microflower = ref({ status: 'unknown' })
const stacks = ref([])
const appsRoot = ref('')
const caddyRoot = ref('')
const caddyFiles = ref([])
const selectedCaddyID = ref('main')
const caddyDraft = ref('')
const caddyUploadName = ref('')
const newCaddyName = ref('')
const newStackID = ref('')
const newStackCompose = ref('')
const newStackUploadName = ref('')
const error = ref('')
const message = ref('')

const selectedCaddy = computed(() => caddyFiles.value.find((item) => item.id === selectedCaddyID.value) || null)

async function load() {
  error.value = ''
  try {
    const [health, stackData, caddyData] = await Promise.all([
      api('/api/microflower'),
      api('/api/infrastructure/stacks'),
      api('/api/infrastructure/caddy'),
    ])
    microflower.value = health.microflower || { status: 'unknown' }
    stacks.value = stackData.stacks || []
    appsRoot.value = stackData.apps_root || ''
    caddyFiles.value = caddyData.files || []
    caddyRoot.value = caddyData.root || ''
    if (!caddyFiles.value.some((item) => item.id === selectedCaddyID.value)) selectedCaddyID.value = caddyFiles.value[0]?.id || 'main'
    syncCaddyDraft()
  } catch (caught) { error.value = caught.message }
}

function syncCaddyDraft() {
  const item = caddyFiles.value.find((entry) => entry.id === selectedCaddyID.value)
  caddyDraft.value = item?.content || ''
  caddyUploadName.value = ''
}

async function chooseStackFile(file) {
  if (!file) return
  if (file.size > 2 * 1024 * 1024) { error.value = 'configuration file is too large'; return }
  newStackCompose.value = await file.text()
  newStackUploadName.value = file.name
}
async function chooseCaddyFile(file) {
  if (!file) return
  if (file.size > 1024 * 1024) { error.value = 'Caddy configuration file is too large'; return }
  caddyDraft.value = await file.text()
  caddyUploadName.value = file.name
}

async function createStack() {
  if (!newStackID.value.trim() || !newStackCompose.value.trim()) { error.value = 'stack id and compose YAML are required'; return }
  try {
    const data = await api('/api/infrastructure/stacks', { method: 'POST', body: JSON.stringify({ id: newStackID.value.trim(), content: newStackCompose.value }) })
    message.value = `stack ${data.stack.id} created and validated`
    const id = data.stack.id
    newStackID.value = ''; newStackCompose.value = ''; newStackUploadName.value = ''
    await load()
    navigate(`/infrastructure/stacks/${encodeURIComponent(id)}`)
  } catch (caught) { error.value = caught.message }
}

async function createCaddyFragment() {
  const raw = newCaddyName.value.trim()
  const name = raw.endsWith('.caddy') ? raw : `${raw}.caddy`
  if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,126}\.caddy$/.test(name)) { error.value = 'enter a valid .caddy filename'; return }
  try {
    const data = await api('/api/infrastructure/caddy', { method: 'PUT', body: JSON.stringify({ id: `site/${name}`, content: '# site configuration\n' }) })
    message.value = `${name} created and validated`
    newCaddyName.value = ''
    await load()
    selectedCaddyID.value = data.file.id
    syncCaddyDraft()
  } catch (caught) { error.value = caught.message }
}

async function saveCaddy() {
  const item = selectedCaddy.value
  if (!item || item.read_only) return
  try {
    await api('/api/infrastructure/caddy', { method: 'PUT', body: JSON.stringify({ id: item.id, content: caddyDraft.value }) })
    message.value = `${item.id} validated and saved; running Caddy is unchanged until reload`
    await load()
  } catch (caught) { error.value = caught.message }
}

async function reloadCaddy() {
  if (!confirm('Reload the shared Caddy configuration now?')) return
  try {
    await api('/api/infrastructure/caddy/reload', { method: 'POST' })
    message.value = 'shared Caddy configuration reloaded'
    await load()
  } catch (caught) { error.value = caught.message }
}

onMounted(load)
</script>

<template>
  <section class="page infrastructure-page">
    <header class="page-header">
      <div>
        <p class="eyebrow">host control</p>
        <h1>infrastructure</h1>
        <p class="muted">Microflower owns privileged host operations. Compose and Caddy changes are validated before they replace managed files.</p>
      </div>
      <button class="secondary" @click="load">refresh</button>
    </header>

    <FlashMessage :message="error" kind="error" />
    <FlashMessage :message="message" />

    <div class="stats stats-four">
      <div><strong>{{ microflower.status || 'unknown' }}</strong><span>microflower</span></div>
      <div><strong>{{ stacks.length }}</strong><span>compose stacks</span></div>
      <div><strong>{{ microflower.applications ?? 0 }}</strong><span>managed applications</span></div>
      <div><strong>{{ microflower.docker_version || '—' }}</strong><span>docker</span></div>
    </div>
    <p v-if="microflower.error" class="agent-error">{{ microflower.error }}</p>

    <div class="detail-grid infrastructure-grid">
      <div>
        <section class="panel">
          <div class="section-heading"><div><h2>compose stacks</h2><small>{{ appsRoot }}</small></div><span>{{ stacks.length }} registered</span></div>
          <div v-if="stacks.length" class="stack-list">
            <a v-for="stack in stacks" :key="stack.id" :href="`/infrastructure/stacks/${encodeURIComponent(stack.id)}`" class="stack-row" @click="routeClick($event, `/infrastructure/stacks/${encodeURIComponent(stack.id)}`)">
              <div><strong>{{ stack.id }}</strong><small>{{ stack.path }}</small></div>
              <div class="row-meta"><span v-if="stack.protected" class="tag">protected</span><span>{{ stack.running }}/{{ stack.total }} running</span><span v-if="stack.error" class="danger-text">degraded</span></div>
            </a>
          </div>
          <p v-else class="muted">No Compose stacks are present beneath the application root.</p>
        </section>

        <section class="panel">
          <div class="section-heading"><h2>create stack</h2><span>top-level app</span></div>
          <div class="stack-form">
            <label>stack id<input v-model="newStackID" placeholder="flowerpress"></label>
            <FileDropInput label="compose yaml" hint="compose.yaml / compose.yml / .yaml" accept=".yaml,.yml,text/yaml,application/yaml" :selected-name="newStackUploadName" @select="chooseStackFile" />
            <label>compose.yaml<textarea v-model="newStackCompose" rows="18" spellcheck="false" placeholder="services:\n  app:\n    image: ..."></textarea></label>
            <div class="form-actions"><button @click="createStack">validate + create</button></div>
          </div>
        </section>
      </div>

      <div>
        <section class="panel caddy-panel">
          <div class="section-heading"><div><h2>shared Caddy</h2><small>{{ caddyRoot }}</small></div><button class="secondary compact-button" @click="reloadCaddy">reload</button></div>
          <div class="inline-create">
            <input v-model="newCaddyName" placeholder="example.caddy" @keyup.enter="createCaddyFragment" />
            <button class="secondary" @click="createCaddyFragment">new site file</button>
          </div>
          <label>configuration file
            <select v-model="selectedCaddyID" @change="syncCaddyDraft">
              <option v-for="item in caddyFiles" :key="item.id" :value="item.id">{{ item.id }}{{ item.read_only ? ' · generated' : '' }}</option>
            </select>
          </label>
          <div v-if="selectedCaddy" class="caddy-editor">
            <FileDropInput v-if="!selectedCaddy.read_only" label="replace from file" hint="uploaded text replaces the editor draft only" accept=".caddy,.txt,text/plain" :selected-name="caddyUploadName" @select="chooseCaddyFile" />
            <label>contents<textarea v-model="caddyDraft" rows="24" spellcheck="false" :readonly="selectedCaddy.read_only"></textarea></label>
            <p v-if="selectedCaddy.read_only" class="muted">This fragment is generated from Microgarden application routes and cannot be edited directly.</p>
            <div v-else class="form-actions"><button @click="saveCaddy">validate + save</button></div>
          </div>
        </section>
      </div>
    </div>
  </section>
</template>
