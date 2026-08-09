<script setup>
import { reactive, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate } from '../state/router.js'
import FlashMessage from '../components/FlashMessage.vue'

const form = reactive({
  name: '',
  slug: '',
  description: '',
  runtime_type: 'static',
  visibility: 'public',
  primary_domain: '',
  persistent_path: '/data',
  health_path: '/',
  health_timeout_seconds: 30,
})
const error = ref('')
const loading = ref(false)

function slugify() {
  if (!form.slug) {
    form.slug = form.name.toLowerCase().trim().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
  }
}

async function submit() {
  error.value = ''
  loading.value = true
  try {
    const data = await api('/api/applications', { method: 'POST', body: JSON.stringify(form) })
    navigate(`/applications/${data.application.id}`)
  } catch (caught) {
    error.value = caught.message
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <section class="page narrow">
    <header class="page-header">
      <div><p class="eyebrow">new application</p><h1>register application</h1></div>
    </header>
    <FlashMessage :message="error" kind="error" />
    <form class="panel form-grid" @submit.prevent="submit">
      <label>name<input v-model="form.name" required @blur="slugify"></label>
      <label>slug<input v-model="form.slug" required pattern="[a-z0-9]+(?:-[a-z0-9]+)*"></label>
      <label class="full">primary domain<input v-model="form.primary_domain" placeholder="project.neworigami.com" required><small>Explicit hostname. It is not derived from apps.survanity.com.</small></label>
      <label>runtime<select v-model="form.runtime_type"><option value="static">static</option><option value="container">container</option></select></label>
      <label>visibility<select v-model="form.visibility"><option value="public">public</option><option value="unlisted">unlisted</option><option value="private">private</option></select></label>
      <label v-if="form.runtime_type === 'container'" class="full">persistent path<input v-model="form.persistent_path" placeholder="/data" required><small>Path inside the container that should survive replacement. Match an image-declared VOLUME when one exists.</small></label>
      <label>health path<input v-model="form.health_path" placeholder="/healthz"><small>2xx/3xx passes; leave empty to disable HTTP health gating.</small></label>
      <label>health timeout<input v-model.number="form.health_timeout_seconds" type="number" min="2" max="120"></label>
      <label class="full">description<textarea v-model="form.description" rows="5"></textarea></label>
      <div class="form-actions full"><button type="button" class="secondary" @click="navigate('/dashboard')">cancel</button><button :disabled="loading">{{ loading ? 'creating…' : 'create application' }}</button></div>
    </form>
  </section>
</template>
