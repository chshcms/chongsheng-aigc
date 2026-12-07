<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { clientAgentApi, type ClientAgent } from '@cs/api-sdk'
import { t } from '../utils/i18n'

const router = useRouter()
const agents = ref<ClientAgent[]>([])
const loading = ref(false)

function open(agent: ClientAgent) {
  router.push(`/agents/${agent.id}`)
}

onMounted(async () => {
  loading.value = true
  try {
    agents.value = await clientAgentApi.list()
  } catch {
    agents.value = []
  } finally {
    loading.value = false
  }
})
</script>

<template>
  <div>
    <section class="head">
      <div>
        <h2 class="page-title">{{ t('agents.title') }}</h2>
        <p class="page-sub">{{ t('agents.subtitle') }}</p>
      </div>
      <el-tag effect="plain">{{ t('agents.count').replace('{n}', String(agents.length)) }}</el-tag>
    </section>

    <section v-loading="loading" class="grid">
      <article v-for="agent in agents" :key="agent.id" class="card agent-card">
        <div class="agent-icon">{{ agent.name.slice(0, 1) }}</div>
        <div class="agent-body">
          <h3>{{ agent.name }}</h3>
          <p>{{ agent.description || t('agents.noIntro') }}</p>
          <div class="agent-foot">
            <el-tag size="small" effect="plain">{{ agent.kind === 'workflow' ? t('agents.kindWorkflow') : t('agents.kindChat') }}</el-tag>
            <el-button type="primary" link @click="open(agent)">{{ t('agents.startChat') }}</el-button>
          </div>
        </div>
      </article>
      <p v-if="!loading && !agents.length" class="empty">{{ t('agents.empty') }}</p>
    </section>
  </div>
</template>

<style scoped>
.head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 16px;
}

.grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
  min-height: 180px;
}

.agent-card {
  display: flex;
  gap: 14px;
  padding: 18px;
}

.agent-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 46px;
  height: 46px;
  border-radius: 12px;
  background: linear-gradient(135deg, #eef3ff, #e3ecff);
  color: var(--site-brand);
  font-size: 18px;
  font-weight: 700;
  flex-shrink: 0;
}

.agent-body {
  flex: 1;
  min-width: 0;
}

.agent-body h3 {
  margin: 0 0 6px;
  font-size: 15px;
}

.agent-body p {
  margin: 0 0 12px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--site-muted);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.agent-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.empty {
  grid-column: 1 / -1;
  text-align: center;
  color: var(--site-muted);
  font-size: 12.5px;
  padding: 60px 0;
}

@media (max-width: 900px) {
  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
