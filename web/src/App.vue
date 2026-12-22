<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import {
  AUTH_EXPIRED_EVENT,
  PASSWORD_CHANGE_REQUIRED_EVENT,
  getSession,
  logout,
} from '@/api/client'
import type { SessionResponse } from '@/api/types'
import ChangePasswordModal from '@/components/ChangePasswordModal.vue'
import ErrorBoundary from '@/components/ErrorBoundary.vue'
import LoginView from '@/views/LoginView.vue'
import MermaidView from '@/views/MermaidView.vue'
import { useTheme } from '@/composables/useTheme'

useTheme()

const checkingSession = ref(true)
const session = ref<SessionResponse>({ authenticated: false })
const startupError = ref('')

function handleAuthenticated(value: SessionResponse): void {
  session.value = value
  startupError.value = ''
}

function handlePasswordChanged(value: SessionResponse): void {
  session.value = value
  startupError.value = ''
}

function handleSignedOut(): void {
  session.value = { authenticated: false }
}

async function handleForcedLogout(): Promise<void> {
  try {
    await logout()
  } catch {
    // Clear client state regardless of server error
  }
  handleSignedOut()
}

function handleExpired(): void {
  if (session.value.authenticated) {
    startupError.value = '会话已过期，请重新登录'
    handleSignedOut()
  }
}

function handlePasswordChangeRequired(): void {
  if (session.value.authenticated) {
    session.value = { ...session.value, mustChangePassword: true }
  }
}

onMounted(async () => {
  window.addEventListener(AUTH_EXPIRED_EVENT, handleExpired)
  window.addEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, handlePasswordChangeRequired)
  try {
    session.value = await getSession()
  } catch (error) {
    startupError.value = error instanceof Error ? error.message : '无法连接服务器'
  } finally {
    checkingSession.value = false
  }
})

onBeforeUnmount(() => {
  window.removeEventListener(AUTH_EXPIRED_EVENT, handleExpired)
  window.removeEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, handlePasswordChangeRequired)
})
</script>

<template>
  <div v-if="checkingSession" class="app-loading" role="status" aria-live="polite">
    <div class="brand-mark">M</div>
    <span class="loading-ring" aria-hidden="true"></span>
    <p>正在初始化工作区…</p>
  </div>
  <ErrorBoundary v-else :reset-key="session.username">
    <main v-if="session.authenticated && session.mustChangePassword" class="force-password-screen">
      <ChangePasswordModal
        :open="true"
        :forced="true"
        @changed="handlePasswordChanged"
        @logout="handleForcedLogout"
      />
    </main>
    <MermaidView
      v-else-if="session.authenticated"
      :username="session.username || '用户'"
      :version="session.version"
      @signed-out="handleSignedOut"
    />
    <LoginView v-else :initial-error="startupError" @authenticated="handleAuthenticated" />
  </ErrorBoundary>
</template>

<style scoped>
.app-loading,
.force-password-screen {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  width: 100vw;
  height: 100vh;
  gap: 16px;
  background: var(--bg);
  color: var(--text-muted);
  font-size: 13px;
}

.brand-mark {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  border-radius: var(--radius-md);
  background: var(--accent);
  color: #ffffff;
  font-size: 20px;
  font-weight: 700;
  box-shadow: 0 4px 12px color-mix(in srgb, var(--accent) 30%, transparent);
}

.loading-ring {
  width: 24px;
  height: 24px;
  border: 2px solid var(--border);
  border-top-color: var(--accent);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
