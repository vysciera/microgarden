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
        <a href="/infrastructure" @click="routeClick($event, '/infrastructure')">infrastructure</a>
        <a href="/applications/new" @click="routeClick($event, '/applications/new')">new</a>
        <button class="text-button" @click="logout">logout</button>
      </nav>
    </header>
    <main><slot /></main>
    <footer><span>microgarden v1.1</span><span>control plane · microflower host runtime</span></footer>
  </div>
</template>
