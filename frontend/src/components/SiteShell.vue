<script setup>
import { session, setUser } from '../state/session.js'
import { navigate, routeClick } from '../state/router.js'
import { api } from '../lib/api.js'
async function logout() { await api('/api/logout', { method: 'POST' }); setUser(null); navigate('/login') }
</script>
<template>
  <div class="shell">
    <header class="topbar">
      <a href="/dashboard" class="brand" @click="routeClick($event, '/dashboard')">microgarden</a>
      <nav v-if="session.authenticated">
        <a href="/dashboard" @click="routeClick($event, '/dashboard')">dashboard</a>
        <a href="/applications" @click="routeClick($event, '/applications')">applications</a>
        <a href="/applications/new" @click="routeClick($event, '/applications/new')">new</a>
        <button class="text-button" @click="logout">logout</button>
      </nav>
    </header>
    <main><slot /></main>
    <footer><span>microgarden v1.0</span><span>control plane · isolated runtime agent</span></footer>
  </div>
</template>
